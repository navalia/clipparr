package connectors

import (
	"context"
	"embed"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"clipparr/internal/settings"
	"clipparr/internal/web"
)

//go:embed templates
var templates embed.FS

// uploadLimit is far above what a browser's whole cookie jar takes.
const uploadLimit = 2 << 20

var errBusy = errors.New("a download is running; wait for it to finish, then try again")

// Options are what the page needs from the rest of the app.
type Options struct {
	// Cookies is the file yt-dlp reads and keeps up to date.
	Cookies string
	YtDlp   string
	Store   *settings.Store
	Spotify *Spotify
	// Hold keeps downloads from starting: a running one writes the cookies back when it ends.
	Hold func() (release func(), ok bool)
}

// account is the "youtube" section of settings.json. The cookies are not in it.
type account struct {
	Uploaded time.Time `json:"uploaded"`
}

type view struct {
	Connected bool
	// Uploaded is zero when the file was put there by hand.
	Uploaded time.Time
	Error    string
	Saved    bool
	Spotify  spotifyView
}

type spotifyView struct {
	Connected bool
	// Authorize is the sign-in waiting for its address to be pasted.
	Authorize, Redirect string
}

type result struct {
	Good    bool
	Message string
}

// Register adds the Connectors page to mux.
//
// It returns an error when a template does not parse.
func Register(mux *http.ServeMux, shell *web.Shell, options Options) error {
	page, err := shell.Template(nil, templates, "templates/connectors.html")
	if err != nil {
		return err
	}
	about := web.Page{Title: "Connectors", Section: "settings", Path: "settings/connectors"}
	render := func(w http.ResponseWriter, message string, saved bool) {
		shown := view{Error: message, Saved: saved}
		if _, err := os.Stat(options.Cookies); err == nil {
			shown.Connected = true
			var stored account
			if err := options.Store.Read("youtube", &stored); err != nil {
				slog.Warn("read the account", "error", err)
			}
			shown.Uploaded = stored.Uploaded
		} else if !errors.Is(err, fs.ErrNotExist) {
			slog.Warn("look for the cookies", "error", err)
			shown.Error = "The cookies file cannot be read. Check the permissions of the config folder."
		}
		shown.Spotify = spotifyView{Authorize: options.Spotify.AuthorizeURL(), Redirect: SpotifyRedirect}
		connected, err := options.Spotify.Connected()
		if err != nil {
			slog.Warn("read the Spotify account", "error", err)
			shown.Error = web.Sentence(err)
		}
		shown.Spotify.Connected = connected
		page.Render(w, about, shown)
	}
	// change runs an edit of the cookies while no download can write them back.
	change := func(w http.ResponseWriter, r *http.Request, edit func() error) {
		release, ok := options.Hold()
		if !ok {
			render(w, web.Sentence(errBusy), false)
			return
		}
		defer release()
		if err := edit(); err != nil {
			slog.Warn("change the YouTube account", "error", err)
			render(w, web.Sentence(err), false)
			return
		}
		http.Redirect(w, r, shell.Base()+about.Path+"?saved", http.StatusSeeOther)
	}

	mux.HandleFunc("GET /settings/connectors", func(w http.ResponseWriter, r *http.Request) {
		render(w, "", r.URL.Query().Has("saved"))
	})
	mux.HandleFunc("POST /settings/connectors/youtube", func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, uploadLimit)
		content, err := uploaded(r)
		if err == nil {
			content, err = youtubeCookies(content)
		}
		if err != nil {
			// The errors never quote the file: it holds the session.
			slog.Warn("read the uploaded cookies", "error", err)
			render(w, web.Sentence(err), false)
			return
		}
		change(w, r, func() error {
			if err := save(options.Cookies, content); err != nil {
				return err
			}
			return options.Store.Write("youtube", account{time.Now()})
		})
	})
	mux.HandleFunc("POST /settings/connectors/youtube/disconnect", func(w http.ResponseWriter, r *http.Request) {
		change(w, r, func() error {
			if err := os.Remove(options.Cookies); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
			return options.Store.Write("youtube", account{})
		})
	})
	mux.HandleFunc("POST /settings/connectors/youtube/test", func(w http.ResponseWriter, r *http.Request) {
		page.Fragment(w, "test-result", test(r.Context(), options))
	})
	// spotify runs an edit of that account and shows the page again.
	spotify := func(w http.ResponseWriter, r *http.Request, done string, edit func() error) {
		if err := edit(); err != nil {
			// The errors never quote the address: it holds the code of the sign-in.
			slog.Warn("change the Spotify account", "error", err)
			render(w, web.Sentence(err), false)
			return
		}
		http.Redirect(w, r, shell.Base()+about.Path+done, http.StatusSeeOther)
	}
	mux.HandleFunc("POST /settings/connectors/spotify", func(w http.ResponseWriter, r *http.Request) {
		spotify(w, r, "", func() error { return options.Spotify.Begin(r.PostFormValue("client_id")) })
	})
	mux.HandleFunc("POST /settings/connectors/spotify/authorize", func(w http.ResponseWriter, r *http.Request) {
		spotify(w, r, "?saved", func() error { return options.Spotify.Finish(r.Context(), r.PostFormValue("address")) })
	})
	mux.HandleFunc("POST /settings/connectors/spotify/disconnect", func(w http.ResponseWriter, r *http.Request) {
		spotify(w, r, "?saved", options.Spotify.Disconnect)
	})
	mux.HandleFunc("POST /settings/connectors/spotify/test", func(w http.ResponseWriter, r *http.Request) {
		outcome := result{Good: true, Message: "Spotify accepts the account."}
		if _, _, err := options.Spotify.Playlists(r.Context(), 0); err != nil {
			slog.Warn("test the Spotify account", "error", err)
			outcome = result{Message: web.Sentence(err)}
		}
		page.Fragment(w, "test-result", outcome)
	})
	return nil
}

func test(ctx context.Context, options Options) result {
	if _, err := os.Stat(options.Cookies); err != nil {
		return result{Message: "No account is connected. Upload a cookies file first."}
	}
	release, ok := options.Hold()
	if !ok {
		return result{Message: web.Sentence(errBusy)}
	}
	defer release()
	if err := testYouTube(ctx, options.YtDlp, options.Cookies); err != nil {
		slog.Warn("test the YouTube account", "error", err)
		return result{Message: web.Sentence(err)}
	}
	return result{Good: true, Message: "YouTube accepts the account."}
}

// uploaded returns the chosen file, or else the pasted text.
func uploaded(r *http.Request) (string, error) {
	tooLarge := errors.New("the upload could not be read; choose a cookies.txt file under 2 MiB")
	if err := r.ParseMultipartForm(uploadLimit); err != nil {
		return "", tooLarge
	}
	file, _, err := r.FormFile("file")
	if errors.Is(err, http.ErrMissingFile) {
		if pasted := r.PostFormValue("pasted"); strings.TrimSpace(pasted) != "" {
			return pasted, nil
		}
		return "", errors.New("choose a cookies.txt file or paste its content")
	}
	if err != nil {
		return "", tooLarge
	}
	defer file.Close()
	content, err := io.ReadAll(file)
	if err != nil {
		return "", tooLarge
	}
	return string(content), nil
}
