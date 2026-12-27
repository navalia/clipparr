// Command clipparr serves the Clipparr web app.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"clipparr/internal/add"
	"clipparr/internal/auth"
	"clipparr/internal/connectors"
	"clipparr/internal/download"
	"clipparr/internal/library"
	"clipparr/internal/settings"
	"clipparr/internal/system"
)

const defaultPort = "7979"

func main() {
	if err := run(); err != nil {
		slog.Error("clipparr stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	// Files are made 664 and folders 775, as the rest of the library.
	syscall.Umask(0o002)
	// The latest lines are kept for the Logs page.
	log := system.NewLog(slog.NewTextHandler(os.Stderr, nil), 500)
	slog.SetDefault(slog.New(log))
	port := os.Getenv("PORT")
	if port == "" {
		port = defaultPort
	}
	folders, err := requiredEnv("VIDEOS_DIR", "CONCERTS_DIR", "CONFIG_DIR")
	if err != nil {
		return err
	}
	// The app starts anyway: the pages say what to fix.
	check := system.Folders(folders[2], folders[0], folders[1])
	for _, problem := range check() {
		slog.Error("folder", "problem", problem)
	}
	store, err := settings.Open(folders[2])
	if err != nil {
		return fmt.Errorf("open the settings: %w", err)
	}
	login, err := auth.Open(store)
	if err != nil {
		return fmt.Errorf("open the account: %w", err)
	}
	videos := library.New(folders[0], folders[1], filepath.Join(folders[2], "cache"))
	tool := system.PrepareYtDlp(context.Background(), os.Getenv("YTDLP_PATH"), folders[2])
	ytdlp, cookies := tool.Path(), filepath.Join(folders[2], "cookies.txt")
	queue, err := download.Open(download.Options{
		ConfigDir: folders[2], YtDlp: ytdlp, Cookies: cookies, Folder: videos.Folder, Imported: videos.Rescan,
		Media: store.Media,
	})
	if err != nil {
		return fmt.Errorf("open the download queue: %w", err)
	}
	youtube := add.NewYouTube(ytdlp)
	youtube.Cookies = cookies
	handler, err := newHandler(os.Getenv("BASE_PATH"), videos, queue, youtube, store, login, system.Options{
		YtDlp: tool, Log: log, Problems: check,
		Folders: []system.Folder{{Label: "Config", Path: folders[2]}, {Label: "Music Videos", Path: folders[0]}, {Label: "Concerts", Path: folders[1]}},
	}, connectors.Options{Cookies: cookies, YtDlp: ytdlp, Spotify: connectors.NewSpotify(filepath.Join(folders[2], "spotify.json"))})
	if err != nil {
		return fmt.Errorf("build web handler: %w", err)
	}
	server := &http.Server{Addr: ":" + port, Handler: handler, ReadHeaderTimeout: 10 * time.Second}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go videos.Run(ctx)
	// Event streams never end on their own: tie requests to the process.
	server.BaseContext = func(net.Listener) context.Context { return ctx }
	downloads := make(chan struct{})
	go func() { defer close(downloads); queue.Run(ctx) }()
	defer func() { stop(); <-downloads }() // Do not leave yt-dlp running.
	failed := make(chan error, 1)
	go func() { failed <- server.ListenAndServe() }()
	slog.Info("listening", "port", port)

	select {
	case err := <-failed:
		return fmt.Errorf("listen on port %s (is it already in use? set PORT): %w", port, err)
	case <-ctx.Done():
	}

	shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdown); err != nil && !errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("shut down server: %w", err)
	}
	return nil
}

// requiredEnv returns the values of the named variables. There are no defaults:
// a wrong folder is worse than not starting.
func requiredEnv(names ...string) ([]string, error) {
	values := make([]string, len(names))
	for index, name := range names {
		if values[index] = os.Getenv(name); values[index] == "" {
			return nil, fmt.Errorf("environment variable %s is not set; point it at a folder", name)
		}
	}
	return values, nil
}
