package main

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"clipparr/internal/add"
	"clipparr/internal/auth"
	"clipparr/internal/connectors"
	"clipparr/internal/download"
	"clipparr/internal/library"
	"clipparr/internal/settings"
	"clipparr/internal/system"
)

func testHandler(t *testing.T, base string) (http.Handler, error) {
	t.Helper()
	videos := library.New(t.TempDir(), t.TempDir(), t.TempDir())
	queue, err := download.Open(download.Options{ConfigDir: t.TempDir(), Folder: videos.Folder})
	if err != nil {
		t.Fatal(err)
	}
	store, err := settings.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	login, err := auth.Open(store)
	if err != nil {
		t.Fatal(err)
	}
	handler, err := newHandler(base, videos, queue, add.NewYouTube(""), store, login, system.Options{
		YtDlp: system.PrepareYtDlp(context.Background(), "true", t.TempDir()), Log: system.NewLog(slog.DiscardHandler, 1),
		Folders: []system.Folder{{Label: "Config", Path: t.TempDir()}},
	}, connectors.Options{Cookies: filepath.Join(t.TempDir(), "cookies.txt"), YtDlp: "true", Spotify: connectors.NewSpotify(filepath.Join(t.TempDir(), "spotify.json"))})
	if err != nil {
		return nil, err
	}
	return signedIn(t, handler, base), nil
}

// signedIn creates the account and sends its cookie with every request.
func signedIn(t *testing.T, handler http.Handler, base string) http.Handler {
	t.Helper()
	if base = strings.Trim(base, "/"); base != "" {
		base = "/" + base
	}
	form := url.Values{"user": {"me"}, "password": {"secret"}, "repeated": {"secret"}}
	request := httptest.NewRequest(http.MethodPost, base+"/setup", strings.NewReader(form.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	cookies := response.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("setup gave %d cookies: %s", len(cookies), response.Body)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.AddCookie(cookies[0])
		handler.ServeHTTP(w, r)
	})
}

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
		{"queue", "", "GET", "/activity/queue", http.StatusOK, "The queue is empty."},
		{"history", "", "GET", "/activity/history?page=9", http.StatusOK, "No history yet."},
		{"settings redirect", "", "GET", "/settings", http.StatusSeeOther, ""},
		{"media management", "", "GET", "/settings/media", http.StatusOK, "Example: Linkin Park/Linkin Park ~ Numb.mp4"},
		{"status", "", "GET", "/system/status", http.StatusOK, "Disk Space"},
		{"yt-dlp block", "", "GET", "/system/ytdlp", http.StatusOK, "Version"},
		{"logs", "", "GET", "/system/logs?level=error", http.StatusOK, "Nothing to show."},
		{"profiles", "", "GET", "/settings/profiles", http.StatusOK, "Default Profile"},
		{"discover", "", "GET", "/add/discover", http.StatusOK, "Find an artist"},
		{"discover artist", "", "GET", "/add/discover/artist/f59c5520-5f46-4d2c-b2c4-822eabf53419?name=Linkin+Park", http.StatusOK, "Music Videos"},
		{"spotify search", "", "GET", "/add/spotify?q=muse", http.StatusOK, "No Spotify account is connected"},
		{"spotify results", "", "GET", "/add/spotify/found?q=muse", http.StatusOK, "No Spotify account is connected"},
		{"playlists", "", "GET", "/add/playlists", http.StatusOK, "No Spotify account is connected"},
		{"playlist", "", "GET", "/add/playlists/abc?name=Road", http.StatusOK, "Road"},
		{"playlist songs without account", "", "GET", "/add/playlists/abc/songs", http.StatusOK, "No Spotify account is connected"},
		{"discover bad artist", "", "GET", "/add/discover/artist/x?name=a", http.StatusNotFound, "Search for the artist again"},
		{"connectors", "", "GET", "/settings/connectors", http.StatusOK, "secondary account"},
		{"general", "", "GET", "/settings/general", http.StatusOK, "Authentication Required"},
		{"unknown page", "", "GET", "/nope", http.StatusNotFound, "Page not found"},
		{"unknown artist", "", "GET", "/library/videos/artist/nobody", http.StatusNotFound, "not in the library"},
		{"unknown poster", "", "GET", "/library/videos/poster/..%2F..%2Fetc", http.StatusNotFound, ""},
		{"page under base", "/absproxy/7979/", "GET", "/absproxy/7979/add", http.StatusOK, `href="/absproxy/7979/static/app.css?v=`},
		{"base without slashes", "absproxy/7979", "GET", "/absproxy/7979/health", http.StatusOK, `"status":"ok"`},
		{"outside base", "/absproxy/7979", "GET", "/health", http.StatusNotFound, ""},
		{"rescan redirects", "/b", "POST", "/b/library/scan", http.StatusSeeOther, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			handler, err := testHandler(t, tc.base)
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
	handler, err := testHandler(t, "")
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
