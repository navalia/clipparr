package discover

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"clipparr/internal/connectors"
	"clipparr/internal/library"
	"clipparr/internal/web"
)

func TestPages(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "artist") {
			w.Write([]byte(`{"artists":[{"id":"f59c5520-5f46-4d2c-b2c4-822eabf53419","name":"Simon & Garfunkel","disambiguation":"duo"}]}`))
			return
		}
		w.Write([]byte(`{"count":1,"recordings":[{"title":"The Boxer #1","first-release-date":"1969"}]}`))
	}))
	defer server.Close()
	shell, err := web.New("/base")
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	source := &MusicBrainz{base: server.URL + "/", client: server.Client()}
	if err := Register(mux, shell, source, connectors.NewSpotify(filepath.Join(t.TempDir(), "spotify.json")), library.New(t.TempDir(), t.TempDir(), t.TempDir())); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{
		"/add/discover/artists?q=simon": `href="/base/add/discover/artist/f59c5520-5f46-4d2c-b2c4-822eabf53419?name=Simon%20%26%20Garfunkel&kind=video"`,
		"/add/discover/artist/f59c5520-5f46-4d2c-b2c4-822eabf53419/entries?name=Simon+%26+Garfunkel": `href="/base/add?kind=video&amp;q=Simon&#43;%26&#43;Garfunkel&#43;The&#43;Boxer&#43;%231"`,
		"/add/discover/artist/f59c5520-5f46-4d2c-b2c4-822eabf53419/entries?name=Muse&kind=song":      "No Spotify account is connected",
	} {
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
		if !strings.Contains(response.Body.String(), want) {
			t.Errorf("GET %s lacks %s:\n%s", path, want, response.Body)
		}
	}
}
