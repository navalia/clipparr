package system

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"syscall"
	"time"

	"clipparr/internal/web"
)

//go:embed templates
var templates embed.FS

// Folder is one the app writes to.
type Folder struct {
	Label string
	Path  string
}

// Options are what the pages report on.
type Options struct {
	YtDlp   *YtDlp
	Log     Log
	Folders []Folder
	// Problems lists what is wrong with the folders.
	Problems func() []string
	// Hold stops new downloads from starting until release is called. It fails while one runs.
	Hold func() (release func(), ok bool)
}

type disk struct {
	Folder
	Free        uint64
	Total       uint64
	Used        int // Percent.
	Permissions string
}

type row struct {
	Name  string
	Value string
}

type ytdlpView struct {
	Version   string
	Updatable bool
	Last      UpdateResult
	Message   string
}

type statusView struct {
	Health []string
	Disks  []disk
	About  []row
}

type logsView struct {
	Level   string
	Entries []Entry
}

// Register adds the Status and Logs pages and the yt-dlp update to mux.
//
// It returns an error when a template does not parse.
func Register(mux *http.ServeMux, shell *web.Shell, options Options) error {
	functions := map[string]any{
		"gib": func(bytes uint64) string { return fmt.Sprintf("%.1f GiB", float64(bytes)/(1<<30)) },
	}
	status, err := shell.Template(functions, templates, "templates/status.html")
	if err != nil {
		return err
	}
	logs, err := shell.Template(nil, templates, "templates/logs.html")
	if err != nil {
		return err
	}
	started := time.Now()
	// Asking the tools takes a while and the answer does not change.
	tools := sync.OnceValue(func() []row {
		return []row{{"ffmpeg", toolVersion("ffmpeg", "-version")}, {"Deno", toolVersion("deno", "--version")}}
	})
	ytdlp := func(message string) ytdlpView {
		current, _, last := options.YtDlp.Status()
		return ytdlpView{Version: current, Updatable: options.YtDlp.Updatable(), Last: last, Message: message}
	}

	mux.HandleFunc("GET /system", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, shell.Base()+"system/status", http.StatusSeeOther)
	})
	mux.HandleFunc("GET /system/status", func(w http.ResponseWriter, _ *http.Request) {
		view := statusView{}
		if options.Problems != nil {
			view.Health = options.Problems()
		}
		if _, problem, _ := options.YtDlp.Status(); problem != "" {
			view.Health = append(view.Health, problem)
		}
		for _, folder := range options.Folders {
			view.Disks = append(view.Disks, describe(folder))
		}
		view.About = append(view.About, row{"Version", revision()})
		view.About = append(view.About, tools()...)
		view.About = append(view.About, row{"Go", strings.TrimPrefix(runtime.Version(), "go")},
			row{"Uptime", time.Since(started).Round(time.Second).String()})
		status.Render(w, web.Page{Title: "Status", Section: "system", Path: "system/status"}, view)
	})
	mux.HandleFunc("GET /system/ytdlp", func(w http.ResponseWriter, _ *http.Request) {
		status.Fragment(w, "ytdlp", ytdlp(""))
	})
	mux.HandleFunc("POST /system/ytdlp/update", func(w http.ResponseWriter, r *http.Request) {
		release, ok := func() {}, true
		if options.Hold != nil {
			release, ok = options.Hold()
		}
		if !ok {
			status.Fragment(w, "ytdlp", ytdlp("A download or another update is running. Try again when it ends."))
			return
		}
		defer release()
		// Leaving the page must not cut an update in half.
		options.YtDlp.Update(context.WithoutCancel(r.Context()))
		status.Fragment(w, "ytdlp", ytdlp(""))
	})
	mux.HandleFunc("GET /system/logs", func(w http.ResponseWriter, r *http.Request) {
		view, least := logsView{Level: r.URL.Query().Get("level")}, slog.LevelDebug
		switch view.Level {
		case "warn":
			least = slog.LevelWarn
		case "error":
			least = slog.LevelError
		default:
			view.Level = "all"
		}
		view.Entries = options.Log.Entries(least)
		logs.Render(w, web.Page{Title: "Logs", Section: "system", Path: "system/logs"}, view)
	})
	return nil
}

func describe(folder Folder) disk {
	found := disk{Folder: folder, Permissions: "Not available"}
	if info, err := os.Stat(folder.Path); err == nil {
		found.Permissions = info.Mode().Perm().String()
		if owner, ok := info.Sys().(*syscall.Stat_t); ok {
			found.Permissions = fmt.Sprintf("%s %d:%d", info.Mode()&(fs.ModeDir|fs.ModePerm), owner.Uid, owner.Gid)
		}
	}
	var space syscall.Statfs_t
	if err := syscall.Statfs(folder.Path, &space); err == nil && space.Blocks > 0 {
		found.Free = space.Bavail * uint64(space.Bsize)
		found.Total = space.Blocks * uint64(space.Bsize)
		found.Used = int(100 - 100*found.Free/found.Total)
	}
	return found
}

// toolVersion returns the version a tool reports on its first line.
func toolVersion(name, argument string) string {
	output, err := run(context.Background(), versionTimeout, name, argument)
	if err != nil {
		slog.Warn("read a tool version", "tool", name, "error", err)
		return "Not found"
	}
	first, _, _ := strings.Cut(output, "\n")
	fields := strings.Fields(first)
	// "ffmpeg version 6.1 …" and "deno 2.9.10 (…)".
	for _, field := range fields {
		if field != "" && field[0] >= '0' && field[0] <= '9' {
			return field
		}
	}
	return first
}

// revision is the commit the binary was built from, when the build knew it.
func revision() string {
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, setting := range info.Settings {
			if setting.Key == "vcs.revision" && len(setting.Value) >= 7 {
				return setting.Value[:7]
			}
		}
	}
	return "Unknown"
}
