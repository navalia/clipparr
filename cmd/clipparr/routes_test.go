package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"clipparr/internal/add"
	"clipparr/internal/library"
)

func TestRoutes(t *testing.T) {
	cases := []struct {
		name     string
		base     string
		method   string
		path     string
		status   int
		contains string
	}{
		{"health", "", "GET", "/health", http.StatusOK, `"status":"ok"`},
		{"library at root", "/", "GET", "/library/videos", http.StatusOK, `href="/static/app.css?v=`},
		{"root redirects", "", "GET", "/", http.StatusFound, "/library/videos"},
		{"stylesheet", "", "GET", "/static/app.css", http.StatusOK, "--accent"},
		{"placeholder", "", "GET", "/activity/queue", http.StatusOK, "The queue is empty."},
		{"unknown page", "", "GET", "/nope", http.StatusNotFound, ""},
		{"unknown artist", "", "GET", "/library/videos/artist/nobody", http.StatusNotFound, ""},
		{"unknown poster", "", "GET", "/library/videos/poster/..%2F..%2Fetc", http.StatusNotFound, ""},
		{"page under base", "/absproxy/7979/", "GET", "/absproxy/7979/add", http.StatusOK, `href="/absproxy/7979/static/app.css?v=`},
		{"base without slashes", "absproxy/7979", "GET", "/absproxy/7979/health", http.StatusOK, `"status":"ok"`},
		{"outside base", "/absproxy/7979", "GET", "/health", http.StatusNotFound, ""},
		{"rescan redirects", "/b", "POST", "/b/library/scan", http.StatusSeeOther, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			handler, err := newHandler(tc.base, library.New(t.TempDir(), t.TempDir(), t.TempDir()), add.NewYouTube(""))
			if err != nil {
				t.Fatalf("newHandler(%q): %v", tc.base, err)
			}
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, httptest.NewRequest(tc.method, tc.path, nil))
			if response.Code != tc.status {
				t.Fatalf("%s %s: status %d, want %d", tc.method, tc.path, response.Code, tc.status)
			}
			if !strings.Contains(response.Body.String(), tc.contains) {
				t.Errorf("%s %s: body does not contain %q", tc.method, tc.path, tc.contains)
			}
		})
	}
}

func TestCrossOriginRescanIsRejected(t *testing.T) {
	handler, err := newHandler("", library.New(t.TempDir(), t.TempDir(), t.TempDir()), add.NewYouTube(""))
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/library/scan", nil)
	request.Header.Set("Sec-Fetch-Site", "cross-site")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusForbidden {
		t.Errorf("status %d, want %d", response.Code, http.StatusForbidden)
	}
}
