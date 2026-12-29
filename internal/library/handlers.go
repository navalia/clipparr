package library

import (
	"embed"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path"
	"slices"
	"strings"

	"clipparr/internal/web"
)

//go:embed templates
var templates embed.FS

// section is the library page of one kind.
type section struct {
	Kind  Kind
	Slug  string
	Title string
	Noun  string
}

var sections = []section{
	{Video, "videos", "Music Videos", "video"},
	{Concert, "concerts", "Concerts", "concert"},
}

type option struct {
	Label  string
	Link   string
	Active bool
}

type listing struct {
	Section  section
	Query    query
	Artists  []artist
	Views    []option
	Sorts    []option
	Problem  string
	Scanning bool
}

type detail struct {
	Section  section
	Name     string
	Items    []Item
	Scanning bool
}

type infoDialog struct {
	Section section
	Path    string
	Title   string
	Groups  []InfoGroup
	Error   string
	// Recycled says deletion can be undone by hand.
	Recycled bool
}

type artistDialog struct {
	Section  section
	Name     string
	Entries  []string
	Error    string
	Recycled bool
}

type renameDialog struct {
	Section section
	Format  string
	Artists []renameGroup
	// Ready says there is at least one file that can be renamed.
	Ready bool
	Error string
}

type renameGroup struct {
	Name    string
	Renames []Rename
}

// editDialog is the form changing the artist and title of one video.
type editDialog struct {
	Section section
	Path    string
	Artist  string
	Title   string
	Error   string
}

// editPreview is what saving an edit would move, or why it cannot.
type editPreview struct {
	Moves []Move
	// Folder is the library folder the new paths are in.
	Folder string
	// Note tells what else saving does.
	Note  string
	Kept  []string
	Error string
}

type renameResult struct {
	Section  section
	Done     int
	Failures []string
}

// Register adds the library's pages, images and rescan action to mux.
//
// It returns an error when a template does not parse.
func (l *Library) Register(mux *http.ServeMux, shell *web.Shell) error {
	functions := map[string]any{
		"size":     FormatSize,
		"duration": FormatDuration,
		"segment":  url.PathEscape,
		"base":     path.Base,
		"plural": func(count int, noun string) string {
			if count == 1 {
				return fmt.Sprintf("%d %s", count, noun)
			}
			return fmt.Sprintf("%d %ss", count, noun)
		},
	}
	artists, err := shell.Template(functions, templates, "templates/artists.html", "templates/rename.html")
	if err != nil {
		return err
	}
	files, err := shell.Template(functions, templates, "templates/artist.html", "templates/dialogs.html")
	if err != nil {
		return err
	}

	for _, current := range sections {
		base := "/library/" + current.Slug
		page := web.Page{Title: current.Title, Section: "library", Path: "library/" + current.Slug}
		mux.HandleFunc("GET "+base, func(w http.ResponseWriter, r *http.Request) {
			artists.Render(w, page, l.listing(current, parseQuery(r.URL.Query())))
		})
		mux.HandleFunc("GET "+base+"/artist/{artist}", func(w http.ResponseWriter, r *http.Request) {
			snapshot := l.Snapshot()
			name := r.PathValue("artist")
			items := itemsBy(snapshot.ItemsOf(current.Kind), name)
			if len(items) == 0 && len(l.artistDirs(current.Kind, name)) == 0 {
				shell.Fail(w, http.StatusNotFound, "This artist is not in the library. Go back to the list and rescan.")
				return
			}
			files.Render(w, page, detail{current, name, items, snapshot.Scanning})
		})
		l.registerDialogs(mux, shell, files, current)
		l.registerPlay(mux, files, current)
		l.registerRename(mux, shell, artists, current)
		l.registerEdit(mux, shell, files, current)
		mux.HandleFunc("GET "+base+"/poster/{artist}", func(w http.ResponseWriter, r *http.Request) {
			l.servePoster(w, r, current.Kind)
		})
	}
	mux.HandleFunc("POST /library/scan", func(w http.ResponseWriter, r *http.Request) {
		l.Rescan()
		back := "videos"
		if r.FormValue("from") == "concerts" {
			back = "concerts"
		}
		http.Redirect(w, r, shell.Base()+"library/"+back, http.StatusSeeOther)
	})
	return nil
}

func (l *Library) listing(current section, q query) listing {
	snapshot := l.Snapshot()
	choices := func(key, selected string, pairs ...string) []option {
		var options []option
		for index := 0; index < len(pairs); index += 2 {
			options = append(options, option{pairs[index+1], q.link(key, pairs[index]), pairs[index] == selected})
		}
		return options
	}
	return listing{
		Section:  current,
		Query:    q,
		Artists:  artistsOf(snapshot.ItemsOf(current.Kind), foldersOf(snapshot.Folders, current.Kind), q),
		Views:    choices("view", q.View, "grid", "Posters", "table", "Table"),
		Sorts:    choices("sort", q.Sort, "name", "Name", "date", "Date", "size", "Size"),
		Problem:  snapshot.Problems[current.Kind],
		Scanning: snapshot.Scanning,
	}
}

func itemsBy(items []Item, name string) []Item {
	found := slices.DeleteFunc(items, func(item Item) bool { return item.Artist != name })
	slices.SortFunc(found, func(a, b Item) int { return strings.Compare(Fold(a.Title), Fold(b.Title)) })
	return found
}

// registerDialogs adds the media details and the two deletions of a section.
func (l *Library) registerDialogs(mux *http.ServeMux, shell *web.Shell, view *web.Template, current section) {
	base := "/library/" + current.Slug
	// The browser is sent on once something is gone: the page behind is out of date.
	leave := func(w http.ResponseWriter, path string) {
		w.Header().Set("HX-Redirect", shell.Base()+"library/"+current.Slug+path)
		w.WriteHeader(http.StatusNoContent)
	}
	mux.HandleFunc("GET "+base+"/info", func(w http.ResponseWriter, r *http.Request) {
		view.Fragment(w, "info", l.info(r, current))
	})
	mux.HandleFunc("GET "+base+"/info/confirm", func(w http.ResponseWriter, r *http.Request) {
		view.Fragment(w, "confirm-file", l.info(r, current))
	})
	// The row's own button needs the confirmation only: the file is not read.
	mux.HandleFunc("GET "+base+"/delete", func(w http.ResponseWriter, r *http.Request) {
		found := infoDialog{Section: current, Title: "Delete file", Path: r.URL.Query().Get("path"), Recycled: l.media().RecycleBin != ""}
		if _, known := l.item(current.Kind, found.Path); !known {
			found.Path, found.Error = "", web.Sentence(ErrUnknown)
		}
		view.Fragment(w, "file-delete", found)
	})
	mux.HandleFunc("POST "+base+"/delete", func(w http.ResponseWriter, r *http.Request) {
		item, _ := l.item(current.Kind, r.PostFormValue("path"))
		if err := l.DeleteFile(current.Kind, r.PostFormValue("path")); err != nil {
			slog.Warn("delete a file", "error", err)
			view.Fragment(w, "delete-error", web.Sentence(err))
			return
		}
		leave(w, "/artist/"+url.PathEscape(item.Artist))
	})
	mux.HandleFunc("GET "+base+"/artist/{artist}/delete", func(w http.ResponseWriter, r *http.Request) {
		view.Fragment(w, "artist-delete", l.artistDialog(current, r.PathValue("artist")))
	})
	mux.HandleFunc("POST "+base+"/artist/{artist}/delete", func(w http.ResponseWriter, r *http.Request) {
		if err := l.DeleteArtist(current.Kind, r.PathValue("artist")); err != nil {
			slog.Warn("delete an artist", "error", err)
			view.Fragment(w, "delete-error", web.Sentence(err))
			return
		}
		leave(w, "")
	})
}

// registerRename adds the preview of the new file names and the renaming itself.
func (l *Library) registerRename(mux *http.ServeMux, shell *web.Shell, view *web.Template, current section) {
	base := "/library/" + current.Slug
	mux.HandleFunc("GET "+base+"/rename", func(w http.ResponseWriter, _ *http.Request) {
		view.Fragment(w, "rename", l.renameDialog(current))
	})
	mux.HandleFunc("POST "+base+"/rename", func(w http.ResponseWriter, r *http.Request) {
		result := renameResult{Section: current}
		if err := r.ParseForm(); err != nil {
			slog.Warn("read the files to rename", "error", err)
			result.Failures = []string{"The list of files could not be read. Open the preview again."}
			view.Fragment(w, "rename-result", result)
			return
		}
		confirmed := map[string]string{}
		for _, from := range r.PostForm["file"] {
			confirmed[from] = r.PostForm.Get("to:" + from)
		}
		done, err := l.RenameFiles(current.Kind, confirmed)
		if err != nil {
			slog.Warn("rename files", "error", err)
			result.Done, result.Failures = done, strings.Split(err.Error(), "\n")
			view.Fragment(w, "rename-result", result)
			return
		}
		w.Header().Set("HX-Redirect", shell.Base()+"library/"+current.Slug)
		w.WriteHeader(http.StatusNoContent)
	})
}

func (l *Library) renameDialog(current section) renameDialog {
	found := renameDialog{Section: current, Format: NamingOf(l.media().Naming, current.Kind).Format}
	plan, err := l.RenamePlan(current.Kind)
	if err != nil {
		slog.Warn("plan the renaming", "error", err)
		found.Error = "The library folder cannot be read. Check that it exists and is mounted."
	}
	for _, rename := range plan {
		if last := len(found.Artists) - 1; last < 0 || found.Artists[last].Name != rename.Artist {
			found.Artists = append(found.Artists, renameGroup{Name: rename.Artist})
		}
		group := &found.Artists[len(found.Artists)-1]
		group.Renames = append(group.Renames, rename)
		found.Ready = found.Ready || rename.Problem == ""
	}
	return found
}

func (l *Library) info(r *http.Request, current section) infoDialog {
	found := infoDialog{Section: current, Path: r.URL.Query().Get("path"), Recycled: l.media().RecycleBin != ""}
	item, known := l.item(current.Kind, found.Path)
	if !known {
		found.Title, found.Path, found.Error = "Media info", "", web.Sentence(ErrUnknown)
		return found
	}
	found.Title = item.Artist + " - " + item.Title
	found.Groups = []InfoGroup{l.fileInfo(item)}
	media, err := l.mediaInfo(r.Context(), item)
	if err != nil {
		slog.Warn("read media details", "error", err)
		found.Error = "The media details cannot be read; the file may be damaged."
	}
	found.Groups = append(found.Groups, media...)
	return found
}

func (l *Library) artistDialog(current section, name string) artistDialog {
	found := artistDialog{Section: current, Name: name, Recycled: l.media().RecycleBin != ""}
	dirs := l.artistDirs(current.Kind, name)
	if len(dirs) == 0 {
		found.Error = web.Sentence(ErrUnknown)
	}
	for _, dir := range dirs {
		entries, err := l.entries(current.Kind, dir)
		if err != nil {
			slog.Warn("list an artist folder", "error", err)
			// Nothing is removed that could not be shown first.
			found.Error, found.Entries = web.Sentence(err), nil
			break
		}
		found.Entries = append(found.Entries, entries...)
	}
	return found
}

func foldersOf(folders []ArtistFolder, kind Kind) []ArtistFolder {
	return slices.DeleteFunc(slices.Clone(folders), func(folder ArtistFolder) bool { return folder.Kind != kind })
}

// servePoster sends the artist folder's image, else the cached frame, else 404.
//
// The folder name comes from the scan, never from the request.
func (l *Library) servePoster(w http.ResponseWriter, r *http.Request, kind Kind) {
	name := r.PathValue("artist")
	dirs := l.artistDirs(kind, name)
	if len(dirs) == 0 {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-cache")
	root, err := os.OpenRoot(l.folders[kind])
	if err != nil {
		slog.Warn("serve poster", "error", err)
	} else {
		defer root.Close()
		for _, image := range []string{"poster.jpg", "folder.jpg"} {
			if serveImage(w, r, root, dirs[0]+"/"+image) {
				return
			}
		}
	}
	for _, item := range itemsBy(l.Snapshot().ItemsOf(kind), name) {
		if frame, err := os.Open(framePath(l.cache, item)); err == nil {
			defer frame.Close()
			http.ServeContent(w, r, "frame.jpg", item.ModTime, frame)
			return
		}
	}
	http.NotFound(w, r)
}

func serveImage(w http.ResponseWriter, r *http.Request, root *os.Root, name string) bool {
	file, err := root.Open(name)
	if err != nil {
		return false
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	http.ServeContent(w, r, name, info.ModTime(), file)
	return true
}
