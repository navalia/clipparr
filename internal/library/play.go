package library

import (
	"log/slog"
	"net/http"
	"os"

	"clipparr/internal/web"
)

type playDialog struct {
	Section section
	Path    string
	Title   string
	Error   string
}

// registerPlay adds the player of a section and the file it reads.
func (l *Library) registerPlay(mux *http.ServeMux, view *web.Template, current section) {
	base := "/library/" + current.Slug
	mux.HandleFunc("GET "+base+"/play", func(w http.ResponseWriter, r *http.Request) {
		found := playDialog{Section: current, Title: "Play", Path: r.URL.Query().Get("path")}
		if item, known := l.item(current.Kind, found.Path); known {
			found.Title = item.Artist + " - " + item.Title
		} else {
			found.Path, found.Error = "", web.Sentence(ErrUnknown)
		}
		view.Fragment(w, "play", found)
	})
	mux.HandleFunc("GET "+base+"/file", func(w http.ResponseWriter, r *http.Request) {
		l.serveVideo(w, r, current.Kind)
	})
}

// serveVideo sends a scanned video as it is on disk, in the ranges the player asks for.
func (l *Library) serveVideo(w http.ResponseWriter, r *http.Request, kind Kind) {
	item, known := l.item(kind, r.URL.Query().Get("path"))
	if !known {
		http.NotFound(w, r)
		return
	}
	root, err := os.OpenRoot(l.folders[kind])
	if err != nil {
		slog.Warn("play a video", "error", err)
		http.NotFound(w, r)
		return
	}
	defer root.Close()
	file, err := root.Open(item.Path)
	if err != nil {
		slog.Warn("play a video", "path", item.Path, "error", err)
		http.NotFound(w, r)
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeContent(w, r, item.Path, info.ModTime(), file)
}
