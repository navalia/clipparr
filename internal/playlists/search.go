package playlists

import (
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"clipparr/internal/connectors"
	"clipparr/internal/library"
	"clipparr/internal/web"
)

// searchRequests is how many searches make one block of results.
const searchRequests = 3

type searchPage struct {
	Connected bool
	// Query is words to search for; Artist is one chosen among the results.
	Query, Artist string
	Error         string
}

type results struct {
	Artists []string
	songs
}

// registerSearch adds the search of the catalogue.
func registerSearch(mux *http.ServeMux, shell *web.Shell, spotify *connectors.Spotify, videos *library.Library) error {
	view, err := shell.Template(nil, templates, "templates/search.html", "templates/rows.html")
	if err != nil {
		return err
	}
	about := web.Page{Title: "Spotify", Section: "add", Path: "add/spotify"}

	mux.HandleFunc("GET /add/spotify", func(w http.ResponseWriter, r *http.Request) {
		connected, err := spotify.Connected()
		shown := searchPage{Connected: connected}
		shown.Query, shown.Artist = askedFor(r)
		if err != nil {
			slog.Warn("read the account", "error", err)
			shown.Error = web.Sentence(err)
		}
		view.Render(w, about, shown)
	})
	mux.HandleFunc("GET /add/spotify/found", func(w http.ResponseWriter, r *http.Request) {
		view.Fragment(w, "found", find(r, spotify, videos))
	})
	mux.HandleFunc("GET /add/spotify/songs", func(w http.ResponseWriter, r *http.Request) {
		view.Fragment(w, "songs", find(r, spotify, videos).songs)
	})
	return nil
}

// askedFor reads the words or the artist of an address; an artist wins.
func askedFor(r *http.Request) (query, artist string) {
	artist = strings.TrimSpace(r.URL.Query().Get("artist"))
	if artist == "" {
		query = strings.TrimSpace(r.URL.Query().Get("q"))
	}
	if len(query) > nameLimit || len(artist) > nameLimit {
		return "", ""
	}
	return query, artist
}

// find reads a block of songs, and the artists of the same name with the first one.
func find(r *http.Request, spotify *connectors.Spotify, videos *library.Library) results {
	query, artist := askedFor(r)
	start := offsetOf(r)
	var found results
	found.First = start == 0
	if query == "" && artist == "" {
		found.Error = "Type an artist or a song to search."
		return found
	}
	address := func(offset int) string {
		values := url.Values{"offset": {strconv.Itoa(offset)}}
		if artist != "" {
			values.Set("artist", artist)
		} else {
			values.Set("q", query)
		}
		return "add/spotify/songs?" + values.Encode()
	}

	var tracks []connectors.Track
	seen := map[string]bool{}
	keep := func(track connectors.Track) {
		track.Title = connectors.PlainTitle(track.Title)
		key := library.Fold(strings.Join(track.Artists, ",") + "\x00" + track.Title)
		if !seen[key] {
			seen[key] = true
			tracks = append(tracks, track)
		}
	}
	offset, total := start, start+1
	for range searchRequests {
		if offset >= total {
			break
		}
		var err error
		if artist != "" {
			var page []connectors.Song
			page, total, err = spotify.Songs(r.Context(), artist, offset)
			for _, song := range page {
				// The search is loose: it also finds other artists with a similar name.
				if slices.ContainsFunc(song.Artists, func(name string) bool { return library.Fold(name) == library.Fold(artist) }) {
					keep(connectors.Track{Title: song.Title, Artists: song.Artists})
				}
			}
		} else {
			var artists []string
			var page []connectors.Track
			artists, page, total, err = spotify.Search(r.Context(), query, offset)
			if offset == 0 {
				found.Artists = artists
			}
			for _, track := range page {
				keep(track)
			}
		}
		if err != nil {
			slog.Warn("search Spotify", "error", err)
			// What was read before stays, and the rest can be asked again.
			found.Error, found.Retry = web.Sentence(err), address(offset)
			break
		}
		offset += connectors.SongPage
	}
	found.Rows = rowsOf(tracks, videos)
	if found.Error == "" && offset < total {
		found.More = address(offset)
	}
	return found
}
