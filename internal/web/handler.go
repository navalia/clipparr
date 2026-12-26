// Package web holds the app shell: layout, static files and routing.
package web

import (
	"bytes"
	"embed"
	"fmt"
	"html/template"
	"log/slog"
	"net/http"
	"strings"

	"clipparr/internal/system"
)

//go:embed templates static
var files embed.FS

type view struct {
	Base    string
	Nav     []navItem
	Current page
}

// NewHandler returns the application's routes, served under basePath.
//
// An empty basePath means "/". It returns an error when a template does not parse.
func NewHandler(basePath string) (http.Handler, error) {
	layout, err := template.ParseFS(files, "templates/*.html")
	if err != nil {
		return nil, fmt.Errorf("parse templates: %w", err)
	}
	base := normaliseBase(basePath)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", system.Health)
	mux.Handle("GET /static/", http.FileServerFS(files))
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, base+pages[0].Path, http.StatusFound)
	})
	for _, current := range pages {
		mux.Handle("GET /"+current.Path, render(layout, view{Base: base, Nav: navigation, Current: current}))
	}

	if base == "/" {
		return mux, nil
	}
	prefix := strings.TrimSuffix(base, "/")
	root := http.NewServeMux()
	root.Handle(base, http.StripPrefix(prefix, mux))
	return root, nil
}

func normaliseBase(path string) string {
	trimmed := strings.Trim(path, "/")
	if trimmed == "" {
		return "/"
	}
	return "/" + trimmed + "/"
}

// render buffers the page so that a template failure never sends half of it.
func render(layout *template.Template, data view) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		var body bytes.Buffer
		if err := layout.ExecuteTemplate(&body, "layout.html", data); err != nil {
			slog.Error("render page", "page", data.Current.Path, "error", err)
			http.Error(w, "Could not render "+data.Current.Title+"; see the server log.", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if _, err := body.WriteTo(w); err != nil {
			slog.Warn("write page", "page", data.Current.Path, "error", err)
		}
	}
}
