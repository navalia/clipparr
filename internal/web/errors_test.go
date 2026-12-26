package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestFailuresStayInTheApp(t *testing.T) {
	shell, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	handler := shell.Mount(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("boom") }))
	for site, want := range map[string]struct {
		status int
		text   string
	}{
		"same-origin": {http.StatusInternalServerError, "Something went wrong"},
		"cross-site":  {http.StatusForbidden, "another site"},
	} {
		request := httptest.NewRequest(http.MethodPost, "/", nil)
		request.Header.Set("Sec-Fetch-Site", site)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		body := response.Body.String()
		if response.Code != want.status || !strings.Contains(body, want.text) || !strings.Contains(body, "app.css") || strings.Contains(body, "boom") {
			t.Errorf("%s: %d %s", site, response.Code, body)
		}
	}
}
