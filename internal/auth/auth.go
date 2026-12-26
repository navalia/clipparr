// Package auth asks for a user name and password before anything else is reachable.
package auth

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"clipparr/internal/settings"
)

var (
	errCredentials = errors.New("wrong user name or password")
	errTooMany     = errors.New("too many attempts; wait five minutes and try again")
	errConfigured  = errors.New("an account already exists; sign in instead")
	errIncomplete  = errors.New("type a user name and a password")
	errMismatch    = errors.New("the two passwords are not the same")
	errCurrent     = errors.New("the current password is wrong")
)

// Auth guards the app and owns settings.json.
type Auth struct {
	store *settings.Store
	// base is the address the app is served under, set by Register.
	base    string
	limiter limiter

	mutex   sync.Mutex
	current account
}

// Open reads the account from the settings.
//
// It returns an error when the login section cannot be read.
func Open(store *settings.Store) (*Auth, error) {
	found := &Auth{store: store, base: "/"}
	if err := store.Read(section, &found.current); err != nil {
		return nil, err
	}
	return found, nil
}

func (a *Auth) account() account {
	a.mutex.Lock()
	defer a.mutex.Unlock()
	return a.current
}

// change edits the account and saves it; nothing changes when saving fails.
func (a *Auth) change(edit func(*account) error) (account, error) {
	a.mutex.Lock()
	defer a.mutex.Unlock()
	next := a.current
	if err := edit(&next); err != nil {
		return account{}, err
	}
	if err := a.store.Write(section, next); err != nil {
		return account{}, fmt.Errorf("save the account: %w", err)
	}
	a.current = next
	return next, nil
}

func (a account) configured() bool {
	return a.User != ""
}

// Protect lets a request reach next only when it may.
//
// The health check and static files are always open.
func (a *Auth) Protect(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		if path == "/health" || strings.HasPrefix(path, "/static/") {
			next.ServeHTTP(w, r)
			return
		}
		current := a.account()
		switch {
		case !current.configured():
			if path != "/setup" {
				a.send(w, r, "setup")
				return
			}
		case path == "/setup":
			a.send(w, r, "")
			return
		case path != "/login" && !a.allowed(r, current):
			a.send(w, r, "login")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (a *Auth) allowed(r *http.Request, current account) bool {
	if current.LocalBypass && isLocal(clientAddress(r)) {
		return true
	}
	found, err := r.Cookie(cookieName)
	if err != nil {
		return false
	}
	_, valid := verify(current.Key, found.Value, time.Now())
	return valid
}

// send moves the browser to another page, also when htmx made the request.
func (a *Auth) send(w http.ResponseWriter, r *http.Request, page string) {
	if r.Header.Get("HX-Request") == "true" {
		w.Header().Set("HX-Redirect", a.base+page)
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	http.Redirect(w, r, a.base+page, http.StatusSeeOther)
}

// create sets up the first account.
func (a *Auth) create(user, secret, repeated string) (account, error) {
	user = strings.TrimSpace(user)
	if user == "" || secret == "" {
		return account{}, errIncomplete
	}
	if secret != repeated {
		return account{}, errMismatch
	}
	hashed, err := hashPassword(secret)
	if err != nil {
		return account{}, err
	}
	return a.change(func(next *account) error {
		if next.configured() {
			return errConfigured
		}
		*next = account{User: user, Password: hashed, Key: random(32)}
		return nil
	})
}

// check reports whether the name and password are right, within the attempt limit.
func (a *Auth) check(r *http.Request, user, secret string) (account, error) {
	client := clientAddress(r)
	if !a.limiter.allow(client, time.Now()) {
		return account{}, errTooMany
	}
	current := a.account()
	// The password is checked even for a wrong name, so both take the same time.
	matches := current.Password.matches(secret)
	if !matches || !strings.EqualFold(strings.TrimSpace(user), current.User) {
		slog.Warn("failed sign in", "client", client)
		return account{}, errCredentials
	}
	a.limiter.reset(client)
	return current, nil
}

type update struct {
	User        string
	Current     string
	Password    string
	Repeated    string
	LocalBypass bool
}

// apply changes the account; the current password is required when anything changes.
func (a *Auth) apply(r *http.Request, wanted update) (account, error) {
	wanted.User = strings.TrimSpace(wanted.User)
	if wanted.User == "" {
		return account{}, errors.New("the user name cannot be empty")
	}
	if wanted.Password != wanted.Repeated {
		return account{}, errMismatch
	}
	current := a.account()
	if wanted.User == current.User && wanted.Password == "" && wanted.LocalBypass == current.LocalBypass {
		return current, nil
	}
	if _, err := a.check(r, current.User, wanted.Current); errors.Is(err, errCredentials) {
		return account{}, errCurrent
	} else if err != nil {
		return account{}, err
	}
	var hashed password
	if wanted.Password != "" {
		var err error
		if hashed, err = hashPassword(wanted.Password); err != nil {
			return account{}, err
		}
	}
	return a.change(func(next *account) error {
		// A new name or password signs out every other browser.
		if wanted.Password != "" || wanted.User != next.User {
			next.Key = random(32)
		}
		if wanted.Password != "" {
			next.Password = hashed
		}
		next.User, next.LocalBypass = wanted.User, wanted.LocalBypass
		return nil
	})
}
