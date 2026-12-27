package connectors

import (
	"bytes"
	"errors"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"clipparr/internal/settings"
	"clipparr/internal/web"
)

func TestConnectTestAndDisconnect(t *testing.T) {
	folder := t.TempDir()
	cookies := filepath.Join(folder, "cookies.txt")
	store, err := settings.Open(folder)
	if err != nil {
		t.Fatal(err)
	}
	shell, err := web.New("")
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	busy := false
	err = Register(mux, shell, Options{Cookies: cookies, YtDlp: "true", Store: store, Spotify: NewSpotify(filepath.Join(t.TempDir(), "spotify.json")),
		Hold: func() (func(), bool) { return func() {}, !busy }})
	if err != nil {
		t.Fatal(err)
	}
	send := func(method, path, pasted string) *httptest.ResponseRecorder {
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		if err := errors.Join(form.WriteField("pasted", pasted), form.Close()); err != nil {
			t.Fatal(err)
		}
		request := httptest.NewRequest(method, path, &body)
		request.Header.Set("Content-Type", form.FormDataContentType())
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, request)
		return response
	}
	const base = "/settings/connectors"
	session := ".youtube.com\tTRUE\t/\tTRUE\t0\tSID\tvery-secret"

	busy = true
	if response := send("POST", base+"/youtube", session); !strings.Contains(response.Body.String(), "download is running") {
		t.Fatalf("saved during a download: %s", response.Body)
	}
	busy = false
	if response := send("POST", base+"/youtube", session); response.Code != http.StatusSeeOther {
		t.Fatalf("not saved: %s", response.Body)
	}
	if info, err := os.Stat(cookies); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("cookies file: %v, %v", info, err)
	}
	page := send("GET", base, "").Body.String()
	if !strings.Contains(page, "Connected.") || !strings.Contains(page, "uploaded on") || strings.Contains(page, "very-secret") {
		t.Errorf("page: %s", page)
	}
	if body := send("POST", base+"/youtube/test", "").Body.String(); !strings.Contains(body, "accepts the account") {
		t.Errorf("test: %s", body)
	}
	if response := send("POST", base+"/youtube/disconnect", ""); response.Code != http.StatusSeeOther {
		t.Fatalf("not disconnected: %s", response.Body)
	}
	if _, err := os.Stat(cookies); !os.IsNotExist(err) {
		t.Errorf("the cookies stayed: %v", err)
	}
}
