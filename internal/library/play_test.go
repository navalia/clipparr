package library

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func TestServeVideo(t *testing.T) {
	videos := t.TempDir()
	write(t, filepath.Join(videos, "A", "A - One.mp4"), []byte("0123456789"))
	write(t, filepath.Join(videos, "A", "poster.jpg"), []byte("x"))
	library := New(videos, t.TempDir(), t.TempDir())
	library.scan(context.Background())

	for path, want := range map[string]struct {
		status int
		body   string
	}{
		"A%2FA+-+One.mp4": {http.StatusPartialContent, "234"},
		"A%2Fposter.jpg":  {http.StatusNotFound, ""},
		"..%2Fx":          {http.StatusNotFound, ""},
	} {
		request := httptest.NewRequest(http.MethodGet, "/?path="+path, nil)
		request.Header.Set("Range", "bytes=2-4")
		response := httptest.NewRecorder()
		library.serveVideo(response, request, Video)
		if response.Code != want.status || (want.body != "" && response.Body.String() != want.body) {
			t.Errorf("%s: %d %q", path, response.Code, response.Body)
		}
	}
}
