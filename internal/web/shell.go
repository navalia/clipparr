// Package web holds the app shell: layout, static files and rendering.
package web

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"net/http"
	"strings"
)

//go:embed templates static
var files embed.FS

// Page places a screen in the shell.
type Page struct {
	Title   string
	Section string
	// Path is the sidebar entry to mark as current, without the base path.
	Path string
	// Bare leaves out the header and sidebar, for the pages seen before signing in.
	Bare bool
}

// Shell renders pages inside the common layout and serves them under a base path.
type Shell struct {
	base   string
	layout *template.Template
	// version changes with the script and style, so browsers never keep old copies.
	version string
	// warnings are shown on top of every page.
	warnings func() []string
	failure  *template.Template
}

// Template is one feature's "toolbar" and "content" inside the layout.
type Template struct {
	shell *Shell
	set   *template.Template
}

type view struct {
	Base     string
	Version  string
	Nav      []navItem
	Page     Page
	Warnings []string
	Data     any
}

// New returns a Shell served under basePath; empty means "/".
func New(basePath string) (*Shell, error) {
	layout, err := template.ParseFS(files, "templates/layout.html", "templates/icons.html", "templates/settings.html")
	if err != nil {
		return nil, fmt.Errorf("parse layout: %w", err)
	}
	base := "/"
	if trimmed := strings.Trim(basePath, "/"); trimmed != "" {
		base = "/" + trimmed + "/"
	}
	version, err := assetVersion("static/app.css", "static/app.js", "static/dropdown.js", "static/htmx.min.js", "static/sse.min.js")
	if err != nil {
		return nil, err
	}
	failure, err := layout.Clone()
	if err == nil {
		failure, err = failure.ParseFS(files, "templates/error.html")
	}
	if err != nil {
		return nil, fmt.Errorf("parse the error page: %w", err)
	}
	return &Shell{base: base, layout: layout, version: version, failure: failure}, nil
}

func assetVersion(names ...string) (string, error) {
	hash := sha256.New()
	for _, name := range names {
		content, err := files.ReadFile(name)
		if err != nil {
			return "", fmt.Errorf("read embedded file %s: %w", name, err)
		}
		hash.Write(content)
	}
	return fmt.Sprintf("%x", hash.Sum(nil)[:6]), nil
}

// Base returns the base path, with leading and trailing slash.
func (s *Shell) Base() string {
	return s.base
}

// Warn shows what check returns on every page, asked again each time.
func (s *Shell) Warn(check func() []string) {
	s.warnings = check
}

// Template parses a feature's templates on top of the layout.
func (s *Shell) Template(functions template.FuncMap, source fs.FS, patterns ...string) (*Template, error) {
	set, err := s.layout.Clone()
	if err != nil {
		return nil, fmt.Errorf("clone layout: %w", err)
	}
	if set, err = set.Funcs(functions).ParseFS(source, patterns...); err != nil {
		return nil, fmt.Errorf("parse templates %v: %w", patterns, err)
	}
	return &Template{shell: s, set: set}, nil
}

// Render writes the page, buffered so that a template failure never sends half of it.
func (t *Template) Render(w http.ResponseWriter, page Page, data any) {
	var body bytes.Buffer
	shown := view{Base: t.shell.base, Version: t.shell.version, Nav: navigation, Page: page, Data: data}
	if t.shell.warnings != nil {
		shown.Warnings = t.shell.warnings()
	}
	if err := t.set.ExecuteTemplate(&body, "layout.html", shown); err != nil {
		slog.Error("render page", "page", page.Path, "error", err)
		t.shell.Fail(w, http.StatusInternalServerError, "Could not show "+page.Title+". See System → Logs.")
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if _, err := body.WriteTo(w); err != nil {
		slog.Warn("write page", "page", page.Path, "error", err)
	}
}

// Fragment writes one named template without the layout, for htmx to swap in.
func (t *Template) Fragment(w http.ResponseWriter, name string, data any) {
	var body bytes.Buffer
	if err := t.set.ExecuteTemplate(&body, name, view{Base: t.shell.base, Data: data}); err != nil {
		slog.Error("render fragment", "name", name, "error", err)
		http.Error(w, "Could not render "+name+"; see the server log.", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if _, err := body.WriteTo(w); err != nil {
		slog.Warn("write fragment", "name", name, "error", err)
	}
}

// Register adds the static files, the start redirect and the page for unknown addresses.
func (s *Shell) Register(mux *http.ServeMux) {
	mux.Handle("GET /static/", http.FileServerFS(files))
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, s.base+"library/videos", http.StatusFound)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		s.Fail(w, http.StatusNotFound, "There is nothing at this address. Use the menu to go on.")
	})
}

// Mount serves routes under the base path and rejects cross-origin changes.
func (s *Shell) Mount(routes http.Handler) http.Handler {
	protection := http.NewCrossOriginProtection()
	protection.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		s.Fail(w, http.StatusForbidden, "The request came from another site. Open Clipparr at its own address and try again.")
	}))
	protected := protection.Handler(s.recovered(routes))
	if s.base == "/" {
		return protected
	}
	root := http.NewServeMux()
	root.Handle(s.base, http.StripPrefix(strings.TrimSuffix(s.base, "/"), protected))
	return root
}

// Sentence writes an error as a message for the user.
func Sentence(err error) string {
	text := err.Error()
	return strings.ToUpper(text[:1]) + text[1:] + "."
}
