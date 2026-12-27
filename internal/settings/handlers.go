package settings

import (
	"embed"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"clipparr/internal/web"
)

//go:embed templates
var templates embed.FS

// formLimit is far above any real form here.
const formLimit = 16 << 10

// Folder is a library root, shown and not edited.
type Folder struct {
	Label string
	Path  string
}

// Options are what the pages need from the rest of the app.
type Options struct {
	Profiles []Choice
	Folders  []Folder
	// Check rejects what only the library can judge, such as the recycling bin.
	Check func(Media) error
	// Example shows the file name a naming gives.
	Example func(Naming) string
	// Saved is called after Media Management changes.
	Saved func()
}

type mediaView struct {
	Media          Media
	Colons         []Choice
	Rescans        []Choice
	FileDates      []Choice
	Tokens         []string
	Folders        []Folder
	Example        string
	ConcertExample string
	Error          string
	Saved          bool
}

type profilesView struct {
	Profiles []Choice
	Default  string
	Error    string
	Saved    bool
}

// Register adds the Media Management and Profiles pages to mux.
//
// It returns an error when a template does not parse.
func (s *Store) Register(mux *http.ServeMux, shell *web.Shell, options Options) error {
	media, err := shell.Template(nil, templates, "templates/media.html")
	if err != nil {
		return err
	}
	quality, err := shell.Template(nil, templates, "templates/profiles.html")
	if err != nil {
		return err
	}
	mediaPage := web.Page{Title: "Media Management", Section: "settings", Path: "settings/media"}
	profilesPage := web.Page{Title: "Profiles", Section: "settings", Path: "settings/profiles"}
	render := func(w http.ResponseWriter, current Media, message string, saved bool) {
		shown := mediaView{Media: current, Colons: Colons, Rescans: Rescans, FileDates: FileDates,
			Tokens: Tokens, Folders: options.Folders, Error: message, Saved: saved}
		if options.Example != nil {
			shown.Example = options.Example(current.Naming)
			shown.ConcertExample = options.Example(current.ForConcerts())
		}
		media.Render(w, mediaPage, shown)
	}

	mux.HandleFunc("GET /settings", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, shell.Base()+mediaPage.Path, http.StatusSeeOther)
	})
	mux.HandleFunc("GET /settings/media", func(w http.ResponseWriter, r *http.Request) {
		render(w, s.Media(), "", r.URL.Query().Has("saved"))
	})
	mux.HandleFunc("POST /settings/media", func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, formLimit)
		wanted, err := mediaFromForm(r)
		if err == nil {
			err = wanted.Validate()
		}
		if err == nil && options.Check != nil {
			err = options.Check(wanted)
		}
		if err == nil {
			err = s.Write("media", wanted)
		}
		if err != nil {
			slog.Warn("save settings", "error", err)
			render(w, wanted, web.Sentence(err), false)
			return
		}
		if options.Saved != nil {
			options.Saved()
		}
		http.Redirect(w, r, shell.Base()+mediaPage.Path+"?saved", http.StatusSeeOther)
	})

	mux.HandleFunc("GET /settings/profiles", func(w http.ResponseWriter, r *http.Request) {
		quality.Render(w, profilesPage, profilesView{Profiles: options.Profiles, Default: s.Profile(), Saved: r.URL.Query().Has("saved")})
	})
	mux.HandleFunc("POST /settings/profiles", func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, formLimit)
		chosen := r.PostFormValue("default")
		message := "Choose a quality profile."
		if slices.ContainsFunc(options.Profiles, func(c Choice) bool { return c.ID == chosen }) {
			err := s.Write("profiles", profiles{chosen})
			if err == nil {
				http.Redirect(w, r, shell.Base()+profilesPage.Path+"?saved", http.StatusSeeOther)
				return
			}
			slog.Error("save settings", "error", err)
			message = web.Sentence(err)
		}
		quality.Render(w, profilesPage, profilesView{Profiles: options.Profiles, Default: s.Profile(), Error: message})
	})
	return nil
}

// mediaFromForm reads the page; an unchecked box sends nothing and means off.
func mediaFromForm(r *http.Request) (Media, error) {
	checked := func(name string) bool { return r.PostFormValue(name) != "" }
	value := func(name string) string { return strings.TrimSpace(r.PostFormValue(name)) }
	found := Media{
		Naming:             Naming{ReplaceIllegal: checked("replace"), Colon: value("colon"), Format: value("format"), ConcertFormat: value("concert_format")},
		DeleteEmptyFolders: checked("delete_empty"),
		SkipSpaceCheck:     checked("skip_space"),
		AnalyseFiles:       checked("analyse"),
		Rescan:             value("rescan"),
		FileDate:           value("file_date"),
		RecycleBin:         value("recycle_bin"),
		SetPermissions:     checked("set_permissions"),
		FolderMode:         value("folder_mode"),
		Group:              value("group"),
	}
	minimum, minimumErr := strconv.ParseUint(value("minimum_free"), 10, 64)
	days, daysErr := strconv.Atoi(value("recycle_days"))
	found.MinimumFreeMiB, found.RecycleDays = minimum, days
	if minimumErr != nil || daysErr != nil {
		return found, errNumber
	}
	return found, nil
}
