package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"
	"time"
)

const (
	cookieName = "clipparr_session"
	// remembered is how long "Remember me" lasts; otherwise the browser forgets on closing.
	remembered = 30 * 24 * time.Hour
	forgotten  = 24 * time.Hour
)

// session is what a valid cookie says.
type session struct {
	Remember bool
}

func sign(key []byte, payload string) string {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func token(key []byte, remember bool, expires time.Time) string {
	payload := fmt.Sprintf("%d.%t", expires.Unix(), remember)
	return payload + "." + sign(key, payload)
}

func verify(key []byte, value string, now time.Time) (session, bool) {
	last := strings.LastIndexByte(value, '.')
	if last < 0 || len(key) == 0 || !hmac.Equal([]byte(value[last+1:]), []byte(sign(key, value[:last]))) {
		return session{}, false
	}
	var expires int64
	var found session
	if _, err := fmt.Sscanf(value[:last], "%d.%t", &expires, &found.Remember); err != nil {
		return session{}, false
	}
	return found, now.Unix() < expires
}

// cookie carries value under the base path; a negative maxAge removes it.
func cookie(r *http.Request, base, value string, maxAge int) *http.Cookie {
	return &http.Cookie{
		Name: cookieName, Value: value, Path: base, MaxAge: maxAge,
		HttpOnly: true, SameSite: http.SameSiteLaxMode,
		// The proxy in front ends TLS and says so.
		Secure: r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https",
	}
}

func signIn(w http.ResponseWriter, r *http.Request, base string, key []byte, remember bool) {
	lifetime, maxAge := forgotten, 0
	if remember {
		lifetime, maxAge = remembered, int(remembered.Seconds())
	}
	http.SetCookie(w, cookie(r, base, token(key, remember, time.Now().Add(lifetime)), maxAge))
}
