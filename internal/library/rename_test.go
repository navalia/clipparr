package library

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"clipparr/internal/web"
)

func TestRename(t *testing.T) {
	videos := t.TempDir()
	for _, name := range []string{
		"A/A - One.mp4", "A/A - One.nfo", "A/A - One-thumb.jpg", "A/A - One - Live.mp4", "A/A - One - Live.nfo",
		"A/Loose - Song.mkv", "A/A ~ Done.mp4", "A/poster.jpg", "B/B - Taken.mp4", "B/B ~ Taken.mp4",
	} {
		write(t, filepath.Join(videos, filepath.FromSlash(name)), []byte(name))
	}
	library := New(videos, t.TempDir(), t.TempDir())
	library.scan(context.Background())

	plan, err := library.RenamePlan(Video)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Rename{}
	confirmed := map[string]string{}
	for _, rename := range plan {
		got[rename.Moves[0].From] = rename
		confirmed[rename.Moves[0].From] = rename.Moves[0].To
	}
	if len(plan) != 4 || len(got["A/A - One.mp4"].Moves) != 3 || len(got["A/A - One - Live.mp4"].Moves) != 2 ||
		got["A/Loose - Song.mkv"].Moves[0].To != "A/A ~ Loose - Song.mkv" || got["B/B - Taken.mp4"].Problem == "" {
		t.Fatalf("plan: %+v", plan)
	}

	shell, err := web.New("")
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	if err := library.Register(mux, shell); err != nil {
		t.Fatal(err)
	}
	preview := httptest.NewRecorder()
	mux.ServeHTTP(preview, httptest.NewRequest(http.MethodGet, "/library/videos/rename", nil))
	for _, want := range []string{"<h3>A</h3>", "<h3>B</h3>", "A ~ One.nfo", `name="to:A/A - One.mp4" value="A/A ~ One.mp4"`, "Skipped.", ">Rename</button>"} {
		if !strings.Contains(preview.Body.String(), want) {
			t.Errorf("preview lacks %q:\n%s", want, preview.Body)
		}
	}

	form := url.Values{}
	for from, to := range confirmed {
		form.Add("file", from)
		form.Set("to:"+from, to)
	}
	request := httptest.NewRequest(http.MethodPost, "/library/videos/rename", strings.NewReader(form.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, request)
	if body := response.Body.String(); !strings.Contains(body, "Renamed 3.") || !strings.Contains(body, "B/B - Taken.mp4") {
		t.Fatalf("result: %d %s", response.Code, body)
	}
	for _, name := range []string{"A ~ One.mp4", "A ~ One.nfo", "A ~ One-thumb.jpg", "A ~ One - Live.mp4", "A ~ One - Live.nfo", "A ~ Loose - Song.mkv", "poster.jpg"} {
		if !exists(videos, "A", name) {
			t.Errorf("missing %s", name)
		}
	}
	if exists(videos, "A", "A - One.mp4") || !exists(videos, "B", "B - Taken.mp4") {
		t.Error("the old name stayed, or a skipped file was touched")
	}
	library.scan(context.Background())
	if plan, _ := library.RenamePlan(Video); len(plan) != 1 {
		t.Errorf("after renaming: %+v", plan)
	}
}
