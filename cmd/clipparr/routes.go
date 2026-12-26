package main

import (
	"fmt"
	"net/http"

	"clipparr/internal/add"
	"clipparr/internal/auth"
	"clipparr/internal/download"
	"clipparr/internal/library"
	"clipparr/internal/system"
	"clipparr/internal/web"
)

// newHandler joins every feature's routes under basePath.
func newHandler(basePath string, videos *library.Library, queue *download.Queue, youtube add.YouTube, login *auth.Auth, warnings func() []string) (http.Handler, error) {
	shell, err := web.New(basePath)
	if err != nil {
		return nil, err
	}
	shell.Warn(warnings)
	videos.Guard(queue.Busy)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", system.Health)
	if err := shell.Register(mux); err != nil {
		return nil, fmt.Errorf("register shell: %w", err)
	}
	if err := videos.Register(mux, shell); err != nil {
		return nil, fmt.Errorf("register library: %w", err)
	}
	if err := add.New(youtube, videos, queue).Register(mux, shell); err != nil {
		return nil, fmt.Errorf("register add: %w", err)
	}
	if err := queue.Register(mux, shell); err != nil {
		return nil, fmt.Errorf("register download: %w", err)
	}
	if err := login.Register(mux, shell); err != nil {
		return nil, fmt.Errorf("register auth: %w", err)
	}
	return shell.Mount(login.Protect(mux)), nil
}
