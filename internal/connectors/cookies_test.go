package connectors

import (
	"errors"
	"strings"
	"testing"
)

func TestYouTubeCookies(t *testing.T) {
	line := func(domain, name string) string {
		return domain + "\tTRUE\t/\tTRUE\t0\t" + name + "\tvalue"
	}
	content := strings.Join([]string{"# Netscape HTTP Cookie File", line("#HttpOnly_.youtube.com", "LOGIN_INFO"),
		line(".google.com", "NID"), line(".bank.example", "session"), line(".notyoutube.com", "SID")}, "\r\n")
	kept, err := youtubeCookies(content)
	if err != nil || !strings.Contains(kept, "LOGIN_INFO") || !strings.Contains(kept, "NID") || strings.Contains(kept, "bank") || strings.Contains(kept, "notyoutube") {
		t.Errorf("kept %q, %v", kept, err)
	}
	for input, want := range map[string]error{"hello": errNotCookies, line(".youtube.com", "PREF"): errNotSignedIn, line(".google.com", "SID"): errNotSignedIn} {
		if _, err := youtubeCookies(input); !errors.Is(err, want) {
			t.Errorf("%q: %v, want %v", input, err, want)
		}
	}
}
