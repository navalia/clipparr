// Package playlists browses the playlists of a connected account, to search their songs.
package playlists

import (
	"embed"
	"html/template"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"clipparr/internal/add"
	"clipparr/internal/connectors"
	"clipparr/internal/library"
	"clipparr/internal/web"
)

//go:embed templates
var templates embed.FS

// nameLimit cuts the name a page address gives to its heading.
const nameLimit = 200

var playlistID = regexp.MustCompile(`^[0-9a-zA-Z]{1,64}$`)

type listsPage struct {
	Connected bool
	Error     string
}

type lists struct {
	Lists []connectors.Playlist
	// Next is where the following ones start, 0 when there are none.
	Next, Offset int
	Error        string
}

type listPage struct {
	ID, Name string
}

type songs struct {
	ID           string
	Rows         []row
	Next, Offset int
	Error        string
}

type row struct {
	Title, Artists string
	// Query is what to search YouTube for, already encoded.
	Query     template.URL
	InLibrary bool
}

// Register adds the Playlists pages to mux.
//
// It returns an error when a template does not parse.
func Register(mux *http.ServeMux, shell *web.Shell, spotify *connectors.Spotify, videos *library.Library) error {
	index, err := shell.Template(nil, templates, "templates/index.html")
	if err != nil {
		return err
	}
	single, err := shell.Template(nil, templates, "templates/playlist.html")
	if err != nil {
		return err
	}
	about := web.Page{Title: "Playlists", Section: "add", Path: "add/playlists"}

	mux.HandleFunc("GET /add/playlists", func(w http.ResponseWriter, _ *http.Request) {
		connected, err := spotify.Connected()
		shown := listsPage{Connected: connected}
		if err != nil {
			slog.Warn("read the account", "error", err)
			shown.Error = web.Sentence(err)
		}
		index.Render(w, about, shown)
	})
	mux.HandleFunc("GET /add/playlists/list", func(w http.ResponseWriter, r *http.Request) {
		found := lists{Offset: offsetOf(r)}
		var err error
		if found.Lists, found.Next, err = spotify.Playlists(r.Context(), found.Offset); err != nil {
			slog.Warn("list the playlists", "error", err)
			found.Error = web.Sentence(err)
		}
		index.Fragment(w, "lists", found)
	})
	mux.HandleFunc("GET /add/playlists/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, name := r.PathValue("id"), r.URL.Query().Get("name")
		if !playlistID.MatchString(id) || len(name) > nameLimit {
			shell.Fail(w, http.StatusNotFound, "This playlist address is not complete. Open Playlists again.")
			return
		}
		single.Render(w, about, listPage{id, name})
	})
	mux.HandleFunc("GET /add/playlists/{id}/songs", func(w http.ResponseWriter, r *http.Request) {
		single.Fragment(w, "songs", findSongs(r, spotify, videos))
	})
	return nil
}

func offsetOf(r *http.Request) int {
	offset, err := strconv.Atoi(r.URL.Query().Get("offset"))
	if err != nil || offset < 0 {
		return 0
	}
	return offset
}

func findSongs(r *http.Request, spotify *connectors.Spotify, videos *library.Library) songs {
	found := songs{ID: r.PathValue("id"), Offset: offsetOf(r)}
	if !playlistID.MatchString(found.ID) {
		found.Error = "This playlist address is not complete. Open Playlists again."
		return found
	}
	tracks, next, err := spotify.Tracks(r.Context(), found.ID, found.Offset)
	if err != nil {
		slog.Warn("list a playlist", "playlist", found.ID, "error", err)
		found.Error = web.Sentence(err)
		return found
	}
	found.Next = next
	snapshot := videos.Snapshot()
	items := snapshot.ItemsOf(library.Video)
	for _, track := range tracks {
		shown := row{Title: track.Title, Artists: strings.Join(track.Artists, ", ")}
		// The first artist names the folder.
		var artist string
		if len(track.Artists) > 0 {
			artist = snapshot.Spelling(track.Artists[0])
		}
		shown.Query = add.Query(library.Video, artist, track.Title)
		shown.InLibrary = len(library.LikelyDuplicates(items, artist, track.Title)) > 0
		found.Rows = append(found.Rows, shown)
	}
	return found
}
