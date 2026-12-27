package add

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"clipparr/internal/download"
	"clipparr/internal/library"
	"clipparr/internal/settings"
	"clipparr/internal/web"
)

func TestParseLink(t *testing.T) {
	const id = "kXYiU_JCYtU"
	for _, link := range []string{
		"https://www.youtube.com/watch?v=" + id,
		"https://www.youtube.com/watch?v=" + id + "&list=PL123&t=4",
		"youtube.com/watch?v=" + id,
		"https://youtu.be/" + id + "?si=abc",
		"https://www.youtube.com/shorts/" + id,
		"https://www.youtube.com/live/" + id,
		"https://www.youtube.com/embed/" + id,
		"https://music.youtube.com/watch?v=" + id,
		"https://m.youtube.com/watch?v=" + id,
	} {
		if got, err := parseLink(link); err != nil || got != id {
			t.Errorf("parseLink(%q) = %q, %v", link, got, err)
		}
	}
	rejected := map[string]error{
		"linkin park numb": ErrNotLink,
		"numb":             ErrNotLink,
		"https://www.youtube.com/playlist?list=PL123": ErrPlaylistOnly,
		"https://vimeo.com/1":                         ErrNotYouTube,
		"https://youtube.com.evil.test/watch?v=" + id: ErrNotYouTube,
		"file:///etc/passwd":                          ErrNotYouTube,
		"https://www.youtube.com/watch?v=--exec":      ErrNotYouTube,
	}
	for link, want := range rejected {
		if _, err := parseLink(link); !errors.Is(err, want) {
			t.Errorf("parseLink(%q): %v, want %v", link, err, want)
		}
	}
}

func TestSuggest(t *testing.T) {
	cases := []struct{ title, channel, artist, want string }{
		{"Numb (Official Music Video) [4K UPGRADE] – Linkin Park", "Linkin Park", "Linkin Park", "Numb"},
		{"Linkin Park - Numb / Encore", "any", "Linkin Park", "Numb / Encore"},
		{"Lenora - Paper Boats (Official Video)", "Lenora", "Lenora", "Paper Boats"},
		{"Papercut (Official HD Music Video) - Linkin Park", "Linkin Park", "Linkin Park", "Papercut"},
		{"Sharp Edges (One More Light Live) - Linkin Park", "Linkin Park", "Linkin Park", "Sharp Edges (One More Light Live)"},
		{"In The End [Official HD Music Video] - Linkin Park", "Linkin Park", "Linkin Park", "In The End"},
		{"Linkin Park | Live In Texas (Full) [HD UPGRADE] - Linkin Park", "Linkin Park", "Linkin Park", "Live In Texas (Full)"},
		{"linkin park - Faint Official Video", "x", "Linkin Park", "Faint"},
		{"Jay-Z - The Music", "x", "Jay-Z", "The Music"},
		{"Numb (2019 Remaster)", "LinkinParkVEVO", "LinkinPark", "Numb"},
		{"Featherweight", "Lenora - Topic", "Lenora", "Featherweight"},
	}
	for _, tc := range cases {
		got := suggest(details{Title: tc.title, Channel: tc.channel, Duration: 200}, []string{"Linkin Park"})
		if got.Artist != tc.artist || got.Title != tc.want || got.Kind != library.Video {
			t.Errorf("%q: got %q - %q (%s), want %q - %q", tc.title, got.Artist, got.Title, got.Kind, tc.artist, tc.want)
		}
	}
	named := suggest(details{Title: "whatever", Artists: []string{"A", "B"}, Track: "T", Duration: 1201}, nil)
	if named != (suggestion{library.Concert, "A", "T"}) {
		t.Errorf("yt-dlp fields: got %+v", named)
	}
}

func TestDetailsFailures(t *testing.T) {
	youtube := NewYouTube("testdata/fake-yt-dlp.sh")
	youtube.Timeout = 500 * time.Millisecond
	for id, want := range map[string]string{
		"botcheck000": "not a bot",
		"livestream0": "not finished",
		"stuck000000": "did not answer",
	} {
		started := time.Now()
		_, err := youtube.details(context.Background(), id)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: error %v, want %q", id, err, want)
		}
		if time.Since(started) > 5*time.Second {
			t.Errorf("%s: the process was not stopped in time", id)
		}
	}
	if _, err := NewYouTube("testdata/missing").details(context.Background(), "botcheck000"); err == nil ||
		!strings.Contains(err.Error(), "YTDLP_PATH") {
		t.Errorf("missing binary: %v", err)
	}
}

func TestDialog(t *testing.T) {
	videos := t.TempDir()
	existing := filepath.Join(videos, "Linkin Park", "Linkin Park ~ Numb.mp4")
	if err := os.MkdirAll(filepath.Dir(existing), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(existing, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	shell, err := web.New("")
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	scanned := library.New(videos, t.TempDir(), t.TempDir())
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); scanned.Run(ctx) }()
	defer func() { stop(); <-done }()
	for deadline := time.Now().Add(5 * time.Second); len(scanned.Snapshot().Items) == 0 || scanned.Snapshot().Scanning; {
		if time.Now().After(deadline) {
			t.Fatal("the library was not scanned")
		}
		time.Sleep(10 * time.Millisecond)
	}
	queue, err := download.Open(download.Options{ConfigDir: t.TempDir(), Folder: scanned.Folder})
	if err != nil {
		t.Fatal(err)
	}
	store, err := settings.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	feature := New(NewYouTube("testdata/fake-yt-dlp.sh"), scanned, queue, store)
	if err := feature.Register(mux, shell); err != nil {
		t.Fatal(err)
	}
	get := func(target string) string {
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, httptest.NewRequest(http.MethodGet, target, nil))
		if response.Code != http.StatusOK {
			t.Fatalf("GET %s: status %d", target, response.Code)
		}
		return response.Body.String()
	}
	expect := func(body string, fragments ...string) {
		t.Helper()
		for _, fragment := range fragments {
			if !strings.Contains(body, fragment) {
				t.Errorf("missing %q in:\n%s", fragment, body)
			}
		}
	}
	link := url.QueryEscape("https://youtu.be/kXYiU_JCYtU")
	expect(get("/add?q="+link), `hx-get="/add/resolve?q=`, `id="add-dialog"`, `id="add-loading"`)
	expect(get("/add?q=numb&kind=concert"), `hx-get="/add/search?q=numb&kind=concert"`)
	expect(get("/add?q="+url.QueryEscape("Simon & Garfunkel #1+2")), `q=Simon&#43;%26&#43;Garfunkel&#43;%231%2B2&kind=video`)
	expect(get("/add/search?q=numb&kind=video"), "In library", "2.9B", "3:08", "7clouds", "kind=video")
	expect(get("/add/search?q=botcheck"), "not a bot")
	expect(get("/add/resolve?q="+link+"&kind=concert"), `value="concert" checked`)
	// Names given by Discover replace the guessed ones and survive the search.
	expect(get("/add?q=numb&kind=video&artist=A+%26+B&title=C"), `value="A &amp; B"`, `&kind=video&amp;artist=A&#43;%26&#43;B&amp;title=C"`)
	expect(get("/add/resolve?q="+link+"&kind=video&artist=A+%26+B&title=C"), `value="A &amp; B"`, `value="C"`)
	expect(get("/add/resolve?q="+link), `value="Linkin Park"`, `value="r2160-av1"`, `value="r1080-h264" selected`, "youtube-nocookie.com/embed/kXYiU_JCYtU", `value="Numb"`, "already exists", "3:07")
	expect(get("/add/preview?kind=concert&artist=Linkin+Park&title=Numb"), "Probably already in the library")
	expect(get("/add/preview?kind=video&artist=..&title=x"), "other than dots")

	post := func(title string) *httptest.ResponseRecorder {
		form := url.Values{"id": {"kXYiU_JCYtU"}, "kind": {"video"}, "artist": {"Linkin Park"}, "title": {title}, "profile": {download.Profiles[0].ID}}
		request := httptest.NewRequest(http.MethodPost, "/queue", strings.NewReader(form.Encode()))
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, request)
		return response
	}
	expect(post("Numb").Body.String(), "never overwritten")
	if response := post("Numb again"); response.Header().Get("HX-Redirect") != "" || !strings.Contains(response.Body.String(), "Added to the queue.") {
		t.Errorf("not queued: %s", response.Body)
	}
	if jobs := queue.Jobs(); len(jobs) != 1 || jobs[0].Duration != 187*time.Second {
		t.Errorf("jobs: %+v", jobs)
	}
}

func TestLikelyDuplicates(t *testing.T) {
	items := []library.Item{{Artist: "Linkin Park", Title: "Numb ⧸ Encore"}}
	if found := library.LikelyDuplicates(items, "Linkin Park", "Numb"); found != nil {
		t.Errorf("Numb matched Numb / Encore: %v", found)
	}
	if found := library.LikelyDuplicates(items, "linkin park", "Numb / Encore (Official Video)"); len(found) != 1 {
		t.Errorf("the same title was not found: %v", found)
	}
}
