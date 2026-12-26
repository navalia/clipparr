package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRoutes(t *testing.T) {
	cases := []struct {
		name     string
		base     string
		path     string
		status   int
		contains string
	}{
		{"health", "", "/health", http.StatusOK, `"status":"ok"`},
		{"page at root", "/", "/library/videos", http.StatusOK, `href="/static/app.css"`},
		{"root redirects", "", "/", http.StatusFound, "/library/videos"},
		{"stylesheet", "", "/static/app.css", http.StatusOK, "--accent"},
		{"unknown page", "", "/nope", http.StatusNotFound, ""},
		{"page under base", "/absproxy/7979/", "/absproxy/7979/add", http.StatusOK, `href="/absproxy/7979/static/app.css"`},
		{"base without slashes", "absproxy/7979", "/absproxy/7979/health", http.StatusOK, `"status":"ok"`},
		{"redirect under base", "/absproxy/7979", "/absproxy/7979/", http.StatusFound, "/absproxy/7979/library/videos"},
		{"outside base", "/absproxy/7979", "/health", http.StatusNotFound, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			handler, err := NewHandler(tc.base)
			if err != nil {
				t.Fatalf("NewHandler(%q): %v", tc.base, err)
			}
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, tc.path, nil))
			if response.Code != tc.status {
				t.Fatalf("GET %s: status %d, want %d", tc.path, response.Code, tc.status)
			}
			if !strings.Contains(response.Body.String(), tc.contains) {
				t.Errorf("GET %s: body does not contain %q", tc.path, tc.contains)
			}
		})
	}
}
