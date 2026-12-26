package web

import (
	"bytes"
	"log/slog"
	"net/http"
	"runtime/debug"
)

var errorTitles = map[int]string{
	http.StatusNotFound:            "Page not found",
	http.StatusForbidden:           "Request refused",
	http.StatusInternalServerError: "Something went wrong",
}

// Fail answers with a page inside the app that says what happened and what to do.
func (s *Shell) Fail(w http.ResponseWriter, status int, message string) {
	title := errorTitles[status]
	if title == "" {
		title = http.StatusText(status)
	}
	var body bytes.Buffer
	shown := view{Base: s.base, Version: s.version, Nav: navigation, Page: Page{Title: title, Bare: status == http.StatusForbidden}, Data: message}
	if err := s.failure.ExecuteTemplate(&body, "layout.html", shown); err != nil {
		slog.Error("render the error page", "error", err)
		http.Error(w, message, status)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if _, err := body.WriteTo(w); err != nil {
		slog.Warn("write the error page", "error", err)
	}
}

// recovered turns a panic into the error page, and keeps its trace in the log.
func (s *Shell) recovered(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			switch cause := recover(); cause {
			case nil:
			case http.ErrAbortHandler:
				panic(cause)
			default:
				slog.Error("handle a request", "path", r.URL.Path, "error", cause, "stack", string(debug.Stack()))
				s.Fail(w, http.StatusInternalServerError, "Clipparr could not complete the request. Try again; if it persists, see System → Logs.")
			}
		}()
		next.ServeHTTP(w, r)
	})
}
