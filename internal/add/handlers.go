package add

import (
	"embed"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"clipparr/internal/download"
	"clipparr/internal/library"
	"clipparr/internal/web"
)

//go:embed templates
var templates embed.FS

// Add serves the Add New page and its dialog.
type Add struct {
	youtube YouTube
	library *library.Library
}

// New returns the Add New feature.
func New(youtube YouTube, videos *library.Library) *Add {
	return &Add{youtube: youtube, library: videos}
}

type addPage struct {
	Query   string
	Resolve bool
	Message string
}

type preview struct {
	Path       string
	Problem    string
	Exists     bool
	Duplicates []string
}

type dialog struct {
	Error      string
	VideoTitle string
	Channel    string
	Duration   string
	Thumbnail  string
	Suggestion suggestion
	Artists    []string
	Profiles   []download.Profile
	Preview    preview
}

var page = web.Page{Title: "Add New", Section: "add", Path: "add"}

// Register adds the page and its fragments to mux.
//
// It returns an error when a template does not parse.
func (a *Add) Register(mux *http.ServeMux, shell *web.Shell) error {
	view, err := shell.Template(nil, templates, "templates/*.html")
	if err != nil {
		return err
	}
	mux.HandleFunc("GET /add", func(w http.ResponseWriter, r *http.Request) {
		view.Render(w, page, a.page(r.URL.Query().Get("q")))
	})
	mux.HandleFunc("GET /add/resolve", func(w http.ResponseWriter, r *http.Request) {
		view.Fragment(w, "dialog", a.resolve(r))
	})
	mux.HandleFunc("GET /add/preview", func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		view.Fragment(w, "preview", a.preview(suggestion{
			library.Kind(query.Get("kind")), query.Get("artist"), query.Get("title"),
		}))
	})
	return nil
}

func (a *Add) page(text string) addPage {
	text = strings.TrimSpace(text)
	if text == "" {
		return addPage{}
	}
	switch _, err := parseLink(text); {
	case errors.Is(err, ErrNotLink):
		return addPage{Query: text, Message: "Search arrives in a later version. Paste a YouTube video link."}
	case err != nil:
		return addPage{Query: text, Message: sentence(err)}
	}
	return addPage{Query: text, Resolve: true}
}

func (a *Add) resolve(r *http.Request) dialog {
	id, err := parseLink(r.URL.Query().Get("q"))
	if err != nil {
		return dialog{Error: sentence(err)}
	}
	video, err := a.youtube.details(r.Context(), id)
	if err != nil {
		slog.Warn("resolve link", "video", id, "error", err)
		var known *failure
		if errors.As(err, &known) {
			return dialog{Error: known.Message}
		}
		return dialog{Error: sentence(err)}
	}
	artists := a.library.Snapshot().Artists()
	suggested := suggest(video, artists)
	return dialog{
		VideoTitle: video.Title,
		Channel:    video.Channel,
		Duration:   library.FormatDuration(time.Duration(video.Duration * float64(time.Second))),
		Thumbnail:  safeThumbnail(video.Thumbnail),
		Suggestion: suggested,
		Artists:    artists,
		Profiles:   download.Profiles,
		Preview:    a.preview(suggested),
	}
}

func (a *Add) preview(chosen suggestion) preview {
	if chosen.Kind != library.Video && chosen.Kind != library.Concert {
		return preview{Problem: "Choose Music video or Concert."}
	}
	relative, err := library.RelativePath(chosen.Artist, chosen.Title, download.Extension)
	if errors.Is(err, library.ErrEmptyName) {
		return preview{Problem: "Artist and title need at least one character other than dots."}
	}
	if err != nil {
		return preview{Problem: sentence(err)}
	}
	found := preview{
		Path:   filepath.Join(a.library.Folder(chosen.Kind), relative),
		Exists: a.library.Exists(chosen.Kind, relative),
	}
	for _, item := range library.LikelyDuplicates(a.library.Snapshot().Items, chosen.Artist, chosen.Title) {
		found.Duplicates = append(found.Duplicates, filepath.Join(a.library.Folder(item.Kind), item.Path))
	}
	return found
}

// safeThumbnail keeps only images from YouTube's own hosts.
func safeThumbnail(address string) string {
	link, err := url.Parse(address)
	if err != nil || link.Scheme != "https" || !strings.HasSuffix(link.Hostname(), ".ytimg.com") {
		return ""
	}
	return address
}

func sentence(err error) string {
	text := err.Error()
	return strings.ToUpper(text[:1]) + text[1:] + "."
}
