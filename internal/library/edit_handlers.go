package library

import (
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"path/filepath"
	"strings"

	"golang.org/x/text/unicode/norm"

	"clipparr/internal/web"
)

// registerEdit adds the dialogs that change a video's artist and title, and an artist's name.
func (l *Library) registerEdit(mux *http.ServeMux, shell *web.Shell, view *web.Template, current section) {
	base := "/library/" + current.Slug
	leave := func(w http.ResponseWriter, artist string) {
		w.Header().Set("HX-Redirect", shell.Base()+"library/"+current.Slug+"/artist/"+url.PathEscape(artist))
		w.WriteHeader(http.StatusNoContent)
	}
	mux.HandleFunc("GET "+base+"/edit", func(w http.ResponseWriter, r *http.Request) {
		view.Fragment(w, "edit", l.editDialog(current, r.URL.Query().Get("path")))
	})
	mux.HandleFunc("GET "+base+"/edit/preview", func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		plan, err := l.EditPlan(current.Kind, query.Get("path"), current.Kind, query.Get("artist"), query.Get("title"))
		view.Fragment(w, "edit-preview", l.preview(plan, err))
	})
	mux.HandleFunc("POST "+base+"/edit", func(w http.ResponseWriter, r *http.Request) {
		relative, artist := r.PostFormValue("path"), r.PostFormValue("artist")
		if err := l.EditFile(current.Kind, relative, current.Kind, artist, r.PostFormValue("title")); err != nil {
			slog.Warn("edit a video", "path", relative, "error", err)
			view.Fragment(w, "delete-error", web.Sentence(err))
			return
		}
		// The file is in the folder of its new artist, which may be spelled differently.
		safe, err := sanitise(artist, NamingOf(l.media().Naming, current.Kind))
		if err != nil {
			slog.Warn("find the artist of an edited video", "error", err)
		}
		leave(w, norm.NFC.String(l.folderFor(current.Kind, safe)))
	})

	mux.HandleFunc("GET "+base+"/artist/{artist}/edit", func(w http.ResponseWriter, r *http.Request) {
		view.Fragment(w, "artist-edit", artistDialog{Section: current, Name: r.PathValue("artist")})
	})
	mux.HandleFunc("GET "+base+"/artist/{artist}/edit/preview", func(w http.ResponseWriter, r *http.Request) {
		plan, err := l.ArtistPlan(current.Kind, r.PathValue("artist"), r.URL.Query().Get("artist"))
		preview := l.preview(plan.Relocation, err)
		if err == nil && plan.Merge {
			preview.Note = "The files are added to " + plan.Name + ", which is already in the library."
		}
		preview.Kept = plan.Kept
		view.Fragment(w, "edit-preview", preview)
	})
	mux.HandleFunc("POST "+base+"/artist/{artist}/edit", func(w http.ResponseWriter, r *http.Request) {
		name, err := l.RenameArtist(current.Kind, r.PathValue("artist"), r.PostFormValue("artist"))
		if err != nil {
			slog.Warn("rename an artist", "error", err)
			view.Fragment(w, "delete-error", web.Sentence(err))
			return
		}
		leave(w, name)
	})
}

func (l *Library) editDialog(current section, relative string) editDialog {
	found := editDialog{Section: current}
	item, known := l.item(current.Kind, relative)
	if !known {
		found.Error = web.Sentence(ErrUnknown)
		return found
	}
	name := path.Base(item.Path)
	found.Path, found.Artist = item.Path, item.Artist
	found.Title = titleAfter(strings.TrimSuffix(name, path.Ext(name)), item.Artist)
	return found
}

func (l *Library) preview(plan Relocation, err error) editPreview {
	if err != nil {
		return editPreview{Error: web.Sentence(err)}
	}
	return editPreview{Moves: plan.Moves, Folder: filepath.Clean(l.folders[plan.To])}
}
