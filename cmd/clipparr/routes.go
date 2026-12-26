package main

import (
	"fmt"
	"net/http"

	"clipparr/internal/add"
	"clipparr/internal/download"
	"clipparr/internal/library"
	"clipparr/internal/system"
	"clipparr/internal/web"
)

// newHandler joins every feature's routes under basePath.
func newHandler(basePath string, videos *library.Library, queue *download.Queue, youtube add.YouTube) (http.Handler, error) {
	shell, err := web.New(basePath)
	if err != nil {
		return nil, err
	}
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
	return shell.Mount(mux), nil
}
