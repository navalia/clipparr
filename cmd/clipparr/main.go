// Command clipparr serves the Clipparr web app.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"clipparr/internal/add"
	"clipparr/internal/library"
)

const defaultPort = "7979"

func main() {
	if err := run(); err != nil {
		slog.Error("clipparr stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	port := os.Getenv("PORT")
	if port == "" {
		port = defaultPort
	}
	folders, err := requiredEnv("VIDEOS_DIR", "CONCERTS_DIR", "CONFIG_DIR")
	if err != nil {
		return err
	}
	videos := library.New(folders[0], folders[1], filepath.Join(folders[2], "cache"))
	handler, err := newHandler(os.Getenv("BASE_PATH"), videos, add.NewYouTube(os.Getenv("YTDLP_PATH")))
	if err != nil {
		return fmt.Errorf("build web handler: %w", err)
	}
	server := &http.Server{Addr: ":" + port, Handler: handler, ReadHeaderTimeout: 10 * time.Second}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go videos.Run(ctx)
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
