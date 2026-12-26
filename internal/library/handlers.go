package library

import (
	"embed"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"

	"clipparr/internal/web"
)

//go:embed templates
var templates embed.FS

// section is the library page of one kind.
type section struct {
	Kind  Kind
	Slug  string
	Title string
	Noun  string
}

var sections = []section{
	{Video, "videos", "Music Videos", "video"},
	{Concert, "concerts", "Concerts", "concert"},
}

type option struct {
	Label  string
	Link   string
	Active bool
}

type listing struct {
	Section  section
	Query    query
	Artists  []artist
	Views    []option
	Sorts    []option
	Problem  string
	Scanning bool
}

type detail struct {
	Section  section
	Name     string
	Items    []Item
	Scanning bool
}

// Register adds the library's pages, images and rescan action to mux.
//
// It returns an error when a template does not parse.
func (l *Library) Register(mux *http.ServeMux, shell *web.Shell) error {
	functions := map[string]any{
		"size":     formatSize,
		"duration": formatDuration,
		"segment":  url.PathEscape,
		"plural": func(count int, noun string) string {
			if count == 1 {
				return fmt.Sprintf("%d %s", count, noun)
			}
			return fmt.Sprintf("%d %ss", count, noun)
		},
	}
	artists, err := shell.Template(functions, templates, "templates/artists.html")
	if err != nil {
		return err
	}
	files, err := shell.Template(functions, templates, "templates/artist.html")
	if err != nil {
		return err
	}

	for _, current := range sections {
		base := "/library/" + current.Slug
		page := web.Page{Title: current.Title, Section: "library", Path: "library/" + current.Slug}
		mux.HandleFunc("GET "+base, func(w http.ResponseWriter, r *http.Request) {
			artists.Render(w, page, l.listing(current, parseQuery(r.URL.Query())))
		})
		mux.HandleFunc("GET "+base+"/artist/{artist}", func(w http.ResponseWriter, r *http.Request) {
			snapshot := l.Snapshot()
			items := itemsBy(snapshot.ItemsOf(current.Kind), r.PathValue("artist"))
			if len(items) == 0 {
				http.NotFound(w, r)
				return
			}
			files.Render(w, page, detail{current, items[0].Artist, items, snapshot.Scanning})
		})
		mux.HandleFunc("GET "+base+"/poster/{artist}", func(w http.ResponseWriter, r *http.Request) {
			l.servePoster(w, r, current.Kind)
		})
	}
	mux.HandleFunc("POST /library/scan", func(w http.ResponseWriter, r *http.Request) {
		l.Rescan()
		back := "videos"
		if r.FormValue("from") == "concerts" {
			back = "concerts"
		}
		http.Redirect(w, r, shell.Base()+"library/"+back, http.StatusSeeOther)
	})
	return nil
}

func (l *Library) listing(current section, q query) listing {
	snapshot := l.Snapshot()
	choices := func(key, selected string, pairs ...string) []option {
		var options []option
		for index := 0; index < len(pairs); index += 2 {
			options = append(options, option{pairs[index+1], q.link(key, pairs[index]), pairs[index] == selected})
		}
		return options
	}
	return listing{
		Section:  current,
		Query:    q,
		Artists:  artistsOf(snapshot.ItemsOf(current.Kind), q),
		Views:    choices("view", q.View, "grid", "Posters", "table", "Table"),
		Sorts:    choices("sort", q.Sort, "name", "Name", "date", "Date", "size", "Size"),
		Problem:  snapshot.Problems[current.Kind],
		Scanning: snapshot.Scanning,
	}
}

func itemsBy(items []Item, name string) []Item {
	found := slices.DeleteFunc(items, func(item Item) bool { return item.Artist != name })
	slices.SortFunc(found, func(a, b Item) int { return strings.Compare(Fold(a.Title), Fold(b.Title)) })
	return found
}

// servePoster sends the artist folder's image, else the cached frame, else 404.
//
// The folder name comes from the scanned items, never from the request.
func (l *Library) servePoster(w http.ResponseWriter, r *http.Request, kind Kind) {
	items := slices.DeleteFunc(l.Snapshot().ItemsOf(kind), func(item Item) bool {
		return item.Artist != r.PathValue("artist")
	})
	if len(items) == 0 {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-cache")
	folder, _, _ := strings.Cut(items[0].Path, "/")
	root, err := os.OpenRoot(l.folders[kind])
	if err != nil {
		slog.Warn("serve poster", "error", err)
	} else {
		defer root.Close()
		for _, name := range []string{"poster.jpg", "folder.jpg"} {
			if serveImage(w, r, root, folder+"/"+name) {
				return
			}
		}
	}
	for _, item := range items {
		if frame, err := os.Open(framePath(l.cache, item)); err == nil {
			defer frame.Close()
			http.ServeContent(w, r, "frame.jpg", item.ModTime, frame)
			return
		}
	}
	http.NotFound(w, r)
}

func serveImage(w http.ResponseWriter, r *http.Request, root *os.Root, name string) bool {
	file, err := root.Open(name)
	if err != nil {
		return false
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	http.ServeContent(w, r, name, info.ModTime(), file)
	return true
}
