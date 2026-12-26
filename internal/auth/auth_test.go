package auth

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"clipparr/internal/settings"
	"clipparr/internal/web"
)

const internet = "203.0.113.5:1000"

// browser sends requests to the guarded app and keeps its cookie.
type browser struct {
	handler http.Handler
	remote  string
	cookie  *http.Cookie
}

func (b *browser) do(method, path string, form url.Values, headers ...string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, strings.NewReader(form.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.RemoteAddr = b.remote
	for i := 0; i+1 < len(headers); i += 2 {
		request.Header.Set(headers[i], headers[i+1])
	}
	if b.cookie != nil {
		request.AddCookie(b.cookie)
	}
	response := httptest.NewRecorder()
	b.handler.ServeHTTP(response, request)
	if cookies := response.Result().Cookies(); len(cookies) == 1 {
		b.cookie = cookies[0]
		if cookies[0].MaxAge < 0 {
			b.cookie = nil
		}
	}
	return response
}

func open(t *testing.T, folder string) http.Handler {
	t.Helper()
	store, err := settings.Open(folder)
	if err != nil {
		t.Fatal(err)
	}
	feature, err := Open(store)
	if err != nil {
		t.Fatal(err)
	}
	shell, err := web.New("")
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	if err := feature.Register(mux, shell); err != nil {
		t.Fatal(err)
	}
	mux.HandleFunc("GET /private", func(w http.ResponseWriter, _ *http.Request) {})
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {})
	return feature.Protect(mux)
}

func TestLogin(t *testing.T) {
	folder := t.TempDir()
	app := &browser{handler: open(t, folder), remote: internet}
	status := func(response *httptest.ResponseRecorder, want int, location string) {
		t.Helper()
		if response.Code != want || response.Header().Get("Location") != location {
			t.Fatalf("status %d to %q, want %d to %q: %s", response.Code, response.Header().Get("Location"), want, location, response.Body)
		}
	}
	says := func(response *httptest.ResponseRecorder, text string) {
		t.Helper()
		if !strings.Contains(response.Body.String(), text) {
			t.Fatalf("missing %q in: %s", text, response.Body)
		}
	}
	signIn := func(secret, remember string) *httptest.ResponseRecorder {
		return app.do("POST", "/login", url.Values{"user": {"Me"}, "password": {secret}, "remember": {remember}})
	}

	status(app.do("GET", "/private", nil), http.StatusSeeOther, "/setup")
	status(app.do("GET", "/health", nil), http.StatusOK, "")
	says(app.do("POST", "/setup", url.Values{"user": {"me"}, "password": {"a"}, "repeated": {"b"}}), "not the same")
	status(app.do("POST", "/setup", url.Values{"user": {"me"}, "password": {"secret"}, "repeated": {"secret"}}), http.StatusSeeOther, "/")
	status(app.do("GET", "/private", nil), http.StatusOK, "")
	status(app.do("GET", "/setup", nil), http.StatusSeeOther, "/")

	content, err := os.ReadFile(filepath.Join(folder, "settings.json"))
	if err != nil || strings.Contains(string(content), "secret\"") {
		t.Fatalf("settings: %v %s", err, content)
	}
	if info, err := os.Stat(filepath.Join(folder, "settings.json")); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("mode: %v %v", info.Mode(), err)
	}

	status(app.do("POST", "/logout", nil), http.StatusSeeOther, "/login")
	status(app.do("GET", "/private", nil), http.StatusSeeOther, "/login")
	htmx := app.do("GET", "/private", nil, "HX-Request", "true")
	if htmx.Code != http.StatusUnauthorized || htmx.Header().Get("HX-Redirect") != "/login" {
		t.Errorf("htmx: %d %v", htmx.Code, htmx.Header())
	}
	says(signIn("wrong", ""), "Wrong user name or password")
	status(signIn("secret", "on"), http.StatusSeeOther, "/")
	if app.cookie.MaxAge <= 0 || !app.cookie.HttpOnly {
		t.Errorf("remembered cookie: %+v", app.cookie)
	}

	// A change needs the current password, and signs out other browsers.
	other := *app
	change := url.Values{"user": {"me"}, "password": {"new"}, "repeated": {"new"}, "current": {"wrong"}, "required": {"remote"}}
	says(app.do("POST", "/settings/general", change), "current password is wrong")
	change.Set("current", "secret")
	status(app.do("POST", "/settings/general", change), http.StatusSeeOther, "/settings/general?saved")
	if app.cookie.MaxAge <= 0 {
		t.Error("Remember me was lost")
	}
	status(app.do("GET", "/private", nil), http.StatusOK, "")
	status(other.do("GET", "/private", nil), http.StatusSeeOther, "/login")

	// The account survives a restart, and local addresses are now let in.
	app.handler = open(t, folder)
	status(app.do("GET", "/private", nil), http.StatusOK, "")
	local := &browser{handler: app.handler, remote: "172.18.0.2:1"}
	status(local.do("GET", "/private", nil), http.StatusOK, "")
	status(local.do("GET", "/private", nil, "X-Forwarded-For", "192.168.1.9, 203.0.113.5"), http.StatusSeeOther, "/login")

	app.cookie = nil
	for range attemptLimit {
		signIn("wrong", "")
	}
	says(signIn("new", ""), "Too many attempts")
}

func TestLocalAddresses(t *testing.T) {
	for address, want := range map[string]bool{
		"127.0.0.1": true, "::1": true, "10.0.0.1": true, "192.168.1.2": true, "fd00::1": true, "fe80::1": true,
		"100.64.0.1": false, "8.8.8.8": false,
	} {
		if got := isLocal(netip.MustParseAddr(address)); got != want {
			t.Errorf("%s: local %v, want %v", address, got, want)
		}
	}
}

func TestSessionExpiresAndCannotBeForged(t *testing.T) {
	key, now := random(32), time.Now()
	value := token(key, true, now.Add(time.Hour))
	if found, valid := verify(key, value, now); !valid || !found.Remember {
		t.Fatal("a fresh session was refused")
	}
	for name, ok := range map[string]bool{
		"expired":   second(verify(key, value, now.Add(2*time.Hour))),
		"other key": second(verify(random(32), value, now)),
		"edited":    second(verify(key, "9"+value, now)),
		"no key":    second(verify(nil, value, now)),
	} {
		if ok {
			t.Errorf("%s: accepted", name)
		}
	}
}

func second(_ session, valid bool) bool { return valid }

func TestDamagedSettingsStopTheStart(t *testing.T) {
	folder := t.TempDir()
	if err := os.WriteFile(filepath.Join(folder, "settings.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := settings.Open(folder); err == nil {
		t.Error("a damaged file was accepted")
	}
}
