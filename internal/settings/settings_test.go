package settings

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"clipparr/internal/web"
)

func TestSaveAndValidate(t *testing.T) {
	folder := t.TempDir()
	store, err := Open(folder)
	if err != nil {
		t.Fatal(err)
	}
	if store.Media() != DefaultMedia() {
		t.Fatalf("defaults: %+v", store.Media())
	}
	shell, err := web.New("")
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	if err := store.Register(mux, shell, Options{Profiles: []Choice{{"a", "A"}, {"b", "B"}}}); err != nil {
		t.Fatal(err)
	}
	post := func(path string, form url.Values) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, request)
		return response
	}
	form := url.Values{"replace": {"on"}, "colon": {"smart"}, "format": {"{Artist} - {Title} ({Year})"}, "concert_format": {"{Title}"},
		"rescan": {"daily"}, "file_date": {"upload"}, "minimum_free": {"100"}, "recycle_days": {"3"},
		"folder_mode": {"775"}, "delete_empty": {"on"}}
	for key, bad := range map[string]string{"format": "{Artist}/{Title}", "concert_format": "{Artist}", "colon": "x", "minimum_free": "-1", "recycle_days": "x"} {
		good := form.Get(key)
		form.Set(key, bad)
		if response := post("/settings/media", form); response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `role="alert"`) {
			t.Errorf("%s=%q was accepted: %d", key, bad, response.Code)
		}
		form.Set(key, good)
	}
	if response := post("/settings/media", form); response.Code != http.StatusSeeOther {
		t.Fatalf("not saved: %s", response.Body)
	}
	if response := post("/settings/profiles", url.Values{"default": {"b"}}); response.Code != http.StatusSeeOther {
		t.Fatalf("profile not saved: %s", response.Body)
	}

	reopened, err := Open(folder)
	if err != nil {
		t.Fatal(err)
	}
	media := reopened.Media()
	if media.Colon != "smart" || media.ConcertFormat != "{Title}" || !media.DeleteEmptyFolders || media.AnalyseFiles || media.MinimumFreeMiB != 100 || reopened.Profile() != "b" {
		t.Errorf("after a restart: %+v %q", media, reopened.Profile())
	}
}

func TestOneFormatBecomesBoth(t *testing.T) {
	folder := t.TempDir()
	store, err := Open(folder)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Write("media", map[string]string{"file_format": "{Title}"}); err != nil {
		t.Fatal(err)
	}
	if media := store.Media(); media.Format != "{Title}" || media.ConcertFormat != "{Title}" {
		t.Errorf("formats: %q, %q", media.Format, media.ConcertFormat)
	}
}
