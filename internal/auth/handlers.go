package auth

import (
	"embed"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"clipparr/internal/web"
)

//go:embed templates
var templates embed.FS

// formLimit is far above any real form here.
const formLimit = 4 << 10

type formView struct {
	User        string
	Error       string
	Saved       bool
	LocalBypass bool
}

var (
	loginPage    = web.Page{Title: "Sign in", Path: "login", Bare: true}
	setupPage    = web.Page{Title: "Create your account", Path: "setup", Bare: true}
	settingsPage = web.Page{Title: "General", Section: "settings", Path: "settings/general"}
)

// Register adds the setup, login, logout and General settings pages to mux.
//
// It returns an error when a template does not parse.
func (a *Auth) Register(mux *http.ServeMux, shell *web.Shell) error {
	a.base = shell.Base()
	login, err := shell.Template(nil, templates, "templates/login.html")
	if err != nil {
		return err
	}
	setup, err := shell.Template(nil, templates, "templates/setup.html")
	if err != nil {
		return err
	}
	settings, err := shell.Template(nil, templates, "templates/settings.html")
	if err != nil {
		return err
	}

	mux.HandleFunc("GET /setup", func(w http.ResponseWriter, _ *http.Request) {
		setup.Render(w, setupPage, formView{})
	})
	mux.HandleFunc("POST /setup", func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, formLimit)
		user := r.PostFormValue("user")
		created, err := a.create(user, r.PostFormValue("password"), r.PostFormValue("repeated"))
		if err != nil {
			setup.Render(w, setupPage, formView{User: user, Error: message(err)})
			return
		}
		signIn(w, r, a.base, created.Key, false)
		http.Redirect(w, r, a.base, http.StatusSeeOther)
	})

	mux.HandleFunc("GET /login", func(w http.ResponseWriter, r *http.Request) {
		if a.allowed(r, a.account()) {
			http.Redirect(w, r, a.base, http.StatusSeeOther)
			return
		}
		login.Render(w, loginPage, formView{})
	})
	mux.HandleFunc("POST /login", func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, formLimit)
		user := r.PostFormValue("user")
		found, err := a.check(r, user, r.PostFormValue("password"))
		if err != nil {
			login.Render(w, loginPage, formView{User: user, Error: message(err)})
			return
		}
		signIn(w, r, a.base, found.Key, r.PostFormValue("remember") != "")
		http.Redirect(w, r, a.base, http.StatusSeeOther)
	})

	mux.HandleFunc("POST /logout", func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, cookie(r, a.base, "", -1))
		http.Redirect(w, r, a.base+"login", http.StatusSeeOther)
	})

	mux.HandleFunc("GET /settings/general", func(w http.ResponseWriter, r *http.Request) {
		current := a.account()
		settings.Render(w, settingsPage, formView{User: current.User, LocalBypass: current.LocalBypass, Saved: r.URL.Query().Has("saved")})
	})
	mux.HandleFunc("POST /settings/general", func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, formLimit)
		wanted := update{
			User:        r.PostFormValue("user"),
			Current:     r.PostFormValue("current"),
			Password:    r.PostFormValue("password"),
			Repeated:    r.PostFormValue("repeated"),
			LocalBypass: r.PostFormValue("required") == "remote",
		}
		remember := false
		if found, err := r.Cookie(cookieName); err == nil {
			if before, valid := verify(a.account().Key, found.Value, time.Now()); valid {
				remember = before.Remember
			}
		}
		saved, err := a.apply(r, wanted)
		if err != nil {
			settings.Render(w, settingsPage, formView{User: wanted.User, LocalBypass: wanted.LocalBypass, Error: message(err)})
			return
		}
		signIn(w, r, a.base, saved.Key, remember)
		http.Redirect(w, r, a.base+"settings/general?saved", http.StatusSeeOther)
	})
	return nil
}

// message is what the user reads; unexpected failures are also logged.
func message(err error) string {
	for _, known := range []error{errCredentials, errTooMany, errConfigured, errIncomplete, errMismatch, errCurrent} {
		if errors.Is(err, known) {
			return web.Sentence(known)
		}
	}
	slog.Error("account", "error", err)
	return web.Sentence(err)
}
