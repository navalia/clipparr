package discover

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

// nameLimit is far above any artist's name.
const nameLimit = 100

// pagesLimit bounds the requests one address can start.
const pagesLimit = 100

var artistID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

type searchPage struct {
	Query string
	// Kind is the tab an artist of the results opens on.
	Kind library.Kind
}

type artists struct {
	Kind    library.Kind
	Artists []Artist
	Error   string
}

type artistPage struct {
	ID   string
	Name string
	Kind library.Kind
}

type entries struct {
	ID string
	// Name is the artist as the address has it; Artist is as files spell it.
	Name   string
	Artist string
	Kind   library.Kind
	Rows   []row
	// Listing says how far the list was read.
	Listing Listing
	// Next is the number of pages to ask for, 0 when there is nothing left.
	Next  int
	Error string
}

type row struct {
	Entry
	// Query is what to search YouTube for, already encoded.
	Query     template.URL
	InLibrary bool
}

// Register adds the Discover pages to mux.
//
// It returns an error when a template does not parse.
func Register(mux *http.ServeMux, shell *web.Shell, source *MusicBrainz, spotify *connectors.Spotify, videos *library.Library) error {
	search, err := shell.Template(nil, templates, "templates/search.html")
	if err != nil {
		return err
	}
	artist, err := shell.Template(nil, templates, "templates/artist.html")
	if err != nil {
		return err
	}
	about := web.Page{Title: "Discover", Section: "add", Path: "add/discover"}

	loading := &tracker{}

	mux.Handle("GET /add/discover/progress", loading)
	mux.HandleFunc("GET /add/discover", func(w http.ResponseWriter, r *http.Request) {
		search.Render(w, about, searchPage{strings.TrimSpace(r.URL.Query().Get("q")), kindOf(r)})
	})
	mux.HandleFunc("GET /add/discover/artists", func(w http.ResponseWriter, r *http.Request) {
		ctx, done := loading.watch(r.Context(), "artists/"+r.URL.Query().Get("q"))
		defer done()
		search.Fragment(w, "artists", findArtists(r.WithContext(ctx), source))
	})
	mux.HandleFunc("GET /add/discover/artist/{id}", func(w http.ResponseWriter, r *http.Request) {
		shown := artistPage{ID: r.PathValue("id"), Name: r.URL.Query().Get("name"), Kind: kindOf(r)}
		if !artistID.MatchString(shown.ID) || shown.Name == "" || len(shown.Name) > nameLimit {
			shell.Fail(w, http.StatusNotFound, "This artist address is not complete. Search for the artist again.")
			return
		}
		artist.Render(w, about, shown)
	})
	mux.HandleFunc("GET /add/discover/artist/{id}/entries", func(w http.ResponseWriter, r *http.Request) {
		ctx, done := loading.watch(r.Context(), string(kindOf(r))+"/"+r.PathValue("id"))
		defer done()
		artist.Fragment(w, "entries", findEntries(r.WithContext(ctx), source, spotify, videos))
	})
	return nil
}

func kindOf(r *http.Request) library.Kind {
	switch kind := library.Kind(r.URL.Query().Get("kind")); kind {
	case library.Concert, songTab:
		return kind
	}
	return library.Video
}

func findArtists(r *http.Request, source *MusicBrainz) artists {
	name := strings.TrimSpace(r.URL.Query().Get("q"))
	if name == "" || len(name) > nameLimit {
		return artists{Error: "Type the name of an artist to search."}
	}
	found, err := source.Artists(r.Context(), name)
	if err != nil {
		slog.Warn("search artists", "name", name, "error", err)
		return artists{Error: web.Sentence(err)}
	}
	return artists{Kind: kindOf(r), Artists: found}
}

func findEntries(r *http.Request, source *MusicBrainz, spotify *connectors.Spotify, videos *library.Library) entries {
	id, name := r.PathValue("id"), r.URL.Query().Get("name")
	found := entries{ID: id, Name: name, Artist: plain(name), Kind: kindOf(r)}
	if !artistID.MatchString(id) || name == "" || len(name) > nameLimit {
		found.Error = "This artist address is not complete. Search for the artist again."
		return found
	}
	pages, err := strconv.Atoi(r.URL.Query().Get("pages"))
	if err != nil || pages < 1 {
		pages = 1
	}
	pages = min(pages, pagesLimit)
	// What is picked from the songs is a music video.
	target := found.Kind
	switch found.Kind {
	case songTab:
		target = library.Video
		found.Listing, err = songs(r.Context(), spotify, found.Artist, pages)
	case library.Concert:
		found.Listing, err = source.Concerts(r.Context(), id, pages)
	default:
		found.Listing, err = source.Videos(r.Context(), id, pages)
	}
	if err != nil {
		slog.Warn("list an artist", "artist", id, "error", err)
		found.Error = web.Sentence(err)
		if found.Listing.Pages == 0 {
			return found
		}
	}
	// After an error, the next page is the one that failed.
	if found.Listing.Read < found.Listing.Total && found.Listing.Pages < pagesLimit {
		found.Next = found.Listing.Pages + 1
	}
	snapshot := videos.Snapshot()
	found.Artist = snapshot.Spelling(found.Artist)
	items := snapshot.ItemsOf(target)
	for _, entry := range found.Listing.Entries {
		found.Rows = append(found.Rows, row{
			Entry:     entry,
			Query:     add.Query(target, found.Artist, entry.Title),
			InLibrary: len(library.LikelyDuplicates(items, found.Artist, entry.Title)) > 0,
		})
	}
	return found
}
