package add

import (
	"cmp"
	"embed"
	"errors"
	"html/template"
	"log/slog"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"clipparr/internal/download"
	"clipparr/internal/library"
	"clipparr/internal/settings"
	"clipparr/internal/web"
)

//go:embed templates
var templates embed.FS

// Add serves the Add New page and its dialog.
type Add struct {
	youtube YouTube
	library *library.Library
	queue   *download.Queue
	store   *settings.Store

	// resolved keeps what the dialog was built from, so the browser does not send it back.
	mutex    sync.Mutex
	resolved map[string]details

	searches searches
}

// New returns the Add New feature.
func New(youtube YouTube, videos *library.Library, queue *download.Queue, store *settings.Store) *Add {
	return &Add{youtube: youtube, library: videos, queue: queue, store: store, resolved: map[string]details{}}
}

type addPage struct {
	Query   string
	Kind    library.Kind
	Resolve bool
	Search  bool
	Message string
	// Known is the artist and title Discover asked for.
	Known known
}

// known is an artist and title that need no guessing from a video's title.
type known struct {
	Artist string
	Title  string
}

// knownIn reads them from a request; both or neither.
func knownIn(query url.Values) known {
	found := known{query.Get("artist"), query.Get("title")}
	if found.Artist == "" || found.Title == "" || len(found.Artist) > queryLimit || len(found.Title) > queryLimit {
		return known{}
	}
	return found
}

// Query is what keeps them through the next request.
func (k known) Query() template.URL {
	if k == (known{}) {
		return ""
	}
	return template.URL("&" + url.Values{"artist": {k.Artist}, "title": {k.Title}}.Encode())
}

type results struct {
	Kind  library.Kind
	Rows  []row
	Error string
	Known known
}

type row struct {
	URL       string
	Title     string
	Channel   string
	Verified  bool
	Duration  string
	Views     string
	Thumbnail string
	Live      string
	InLibrary bool
	InQueue   bool
}

type preview struct {
	Path       string
	Problem    string
	Exists     bool
	Duplicates []string
	Downloaded string
}

type dialog struct {
	ID         string
	Error      string
	VideoTitle string
	Channel    string
	Duration   string
	Thumbnail  string
	Suggestion suggestion
	Artists    []string
	Qualities  []quality
	Selected   string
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
		query := r.URL.Query()
		shown := a.page(query.Get("q"), library.Kind(query.Get("kind")))
		shown.Known = knownIn(query)
		view.Render(w, page, shown)
	})
	mux.HandleFunc("GET /add/search", func(w http.ResponseWriter, r *http.Request) {
		found := a.search(r)
		found.Known = knownIn(r.URL.Query())
		view.Fragment(w, "results", found)
	})
	mux.HandleFunc("GET /add/resolve", func(w http.ResponseWriter, r *http.Request) {
		view.Fragment(w, "dialog", a.resolve(r))
	})
	mux.HandleFunc("GET /add/preview", func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		view.Fragment(w, "preview", a.preview(query.Get("id"), suggestion{
			library.Kind(query.Get("kind")), query.Get("artist"), query.Get("title"),
		}))
	})
	mux.HandleFunc("POST /queue", func(w http.ResponseWriter, r *http.Request) {
		if err := a.enqueue(r); err != nil {
			slog.Warn("add to queue", "error", err)
			view.Fragment(w, "add-error", message(err))
			return
		}
		// The dialog stays; the Activity badge follows the queue's own events.
		view.Fragment(w, "queued", nil)
	})
	return nil
}

func (a *Add) page(text string, kind library.Kind) addPage {
	found := addPage{Query: strings.TrimSpace(text), Kind: chosenKind(kind)}
	if found.Query == "" {
		return found
	}
	switch _, err := parseLink(found.Query); {
	case errors.Is(err, ErrNotLink) && len(found.Query) > queryLimit:
		found.Message = "This search is too long. Use an artist and a title."
	case errors.Is(err, ErrNotLink):
		found.Search = true
	case err != nil:
		found.Message = web.Sentence(err)
	default:
		found.Resolve = true
	}
	return found
}

// chosenKind reads the type picked next to the search box; music video is the default.
func chosenKind(kind library.Kind) library.Kind {
	if kind == library.Concert {
		return kind
	}
	return library.Video
}

func (a *Add) search(r *http.Request) results {
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	found := results{Kind: chosenKind(library.Kind(r.URL.Query().Get("kind")))}
	if query == "" || len(query) > queryLimit {
		found.Error = "Type an artist and a title to search."
		return found
	}
	videos, known := a.searches.get(query, time.Now())
	if !known {
		var err error
		if videos, err = a.youtube.search(r.Context(), query); err != nil {
			slog.Warn("search", "query", query, "error", err)
			found.Error = message(err)
			return found
		}
		a.searches.put(query, videos, time.Now())
	}
	found.Rows = a.rows(rank(videos, found.Kind, query))
	return found
}

// rows adds what the library and the queue know to each result.
func (a *Add) rows(videos []result) []row {
	snapshot := a.library.Snapshot()
	artists := snapshot.Artists()
	waiting := map[string]bool{}
	for _, job := range a.queue.Jobs() {
		if job.Status == download.Queued || job.Status.Active() {
			waiting[job.YouTubeID] = true
		}
	}
	rows := make([]row, 0, len(videos))
	for _, video := range videos {
		suggested := suggest(details{Title: video.Title, Channel: video.Channel, Uploader: video.Uploader, Duration: video.Duration}, artists)
		_, downloaded := a.queue.Downloaded(video.ID)
		found := row{
			URL:       canonicalURL(video.ID),
			Title:     video.Title,
			Channel:   cmp.Or(video.Channel, video.Uploader),
			Verified:  video.Verified,
			Views:     formatViews(video.Views),
			Thumbnail: video.thumbnail(),
			InLibrary: downloaded || len(library.LikelyDuplicates(snapshot.Items, suggested.Artist, suggested.Title)) > 0,
			InQueue:   waiting[video.ID],
		}
		if video.Duration > 0 {
			found.Duration = library.FormatDuration(time.Duration(video.Duration * float64(time.Second)))
		}
		switch video.LiveStatus {
		case "is_live":
			found.Live = "Live now"
		case "is_upcoming":
			found.Live = "Upcoming"
		}
		rows = append(rows, found)
	}
	return rows
}

func (a *Add) resolve(r *http.Request) dialog {
	// A type is sent only by a search result; a pasted link is judged by its duration.
	kind := library.Kind(r.URL.Query().Get("kind"))
	fromSearch := kind != ""
	id, err := parseLink(r.URL.Query().Get("q"))
	if err != nil {
		return dialog{Error: web.Sentence(err)}
	}
	video, err := a.youtube.details(r.Context(), id)
	if err != nil {
		slog.Warn("resolve link", "video", id, "error", err)
		return dialog{Error: message(err)}
	}
	a.remember(video)
	artists := a.library.Snapshot().Artists()
	suggested := suggest(video, artists)
	if fromSearch {
		suggested.Kind = chosenKind(kind)
	}
	if given := knownIn(r.URL.Query()); given != (known{}) {
		suggested.Artist, suggested.Title = given.Artist, given.Title
	}
	offered := qualities(video)
	if len(offered) == 0 {
		// Without a format list, the built-in profiles still work.
		for _, profile := range download.Profiles {
			offered = append(offered, quality{ID: profile.ID, Label: profile.Label, resolution: download.ProfileResolution(profile.ID)})
		}
	}
	return dialog{
		ID:         id,
		VideoTitle: video.Title,
		Channel:    video.Channel,
		Duration:   library.FormatDuration(time.Duration(video.Duration * float64(time.Second))),
		Thumbnail:  safeThumbnail(video.Thumbnail),
		Suggestion: suggested,
		Artists:    artists,
		Qualities:  offered,
		Selected:   preselect(offered, a.store.Profile()),
		Preview:    a.preview(id, suggested),
	}
}

// enqueue adds the chosen video, reading its details again after a restart.
func (a *Add) enqueue(r *http.Request) error {
	id := r.PostFormValue("id")
	if !videoID.MatchString(id) {
		return &download.Failure{Code: "request", Message: "The video ID is not valid."}
	}
	video, known := a.recall(id)
	if !known {
		var err error
		if video, err = a.youtube.details(r.Context(), id); err != nil {
			return err
		}
	}
	return a.queue.Add(download.Request{
		YouTubeID:   id,
		Kind:        library.Kind(r.PostFormValue("kind")),
		Artist:      r.PostFormValue("artist"),
		Title:       r.PostFormValue("title"),
		Profile:     r.PostFormValue("profile"),
		SourceTitle: video.Title,
		Channel:     video.Channel,
		Duration:    time.Duration(video.Duration * float64(time.Second)),
		Thumbnail:   safeThumbnail(video.Thumbnail),
		UploadDate:  video.UploadDate,
	})
}

func (a *Add) remember(video details) {
	a.mutex.Lock()
	defer a.mutex.Unlock()
	if len(a.resolved) >= 100 {
		clear(a.resolved) // A forgotten video is simply read again.
	}
	a.resolved[video.ID] = video
}

func (a *Add) recall(id string) (details, bool) {
	a.mutex.Lock()
	defer a.mutex.Unlock()
	video, known := a.resolved[id]
	return video, known
}

func message(err error) string {
	var known *download.Failure
	if errors.As(err, &known) {
		return known.Message
	}
	return web.Sentence(err)
}

func (a *Add) preview(id string, chosen suggestion) preview {
	if chosen.Kind != library.Video && chosen.Kind != library.Concert {
		return preview{Problem: "Choose Music video or Concert."}
	}
	video, _ := a.recall(id) // A forgotten video only lacks its year here.
	year := download.Request{UploadDate: video.UploadDate}.Year()
	relative, err := library.RelativePath(library.NamingOf(a.store.Media().Naming, chosen.Kind), chosen.Artist, chosen.Title, year, download.Extension)
	if errors.Is(err, library.ErrEmptyName) {
		return preview{Problem: "Artist and title need at least one character other than dots."}
	}
	if err != nil {
		return preview{Problem: web.Sentence(err)}
	}
	found := preview{
		Path:   filepath.Join(a.library.Folder(chosen.Kind), relative),
		Exists: a.library.Exists(chosen.Kind, relative),
	}
	found.Downloaded, _ = a.queue.Downloaded(id)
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
