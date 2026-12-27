package main

import (
	"fmt"
	"net/http"

	"clipparr/internal/add"
	"clipparr/internal/auth"
	"clipparr/internal/connectors"
	"clipparr/internal/discover"
	"clipparr/internal/download"
	"clipparr/internal/library"
	"clipparr/internal/playlists"
	"clipparr/internal/settings"
	"clipparr/internal/system"
	"clipparr/internal/web"
)

// newHandler joins every feature's routes under basePath.
func newHandler(basePath string, videos *library.Library, queue *download.Queue, youtube add.YouTube, store *settings.Store, login *auth.Auth, status system.Options, accounts connectors.Options) (http.Handler, error) {
	shell, err := web.New(basePath)
	if err != nil {
		return nil, err
	}
	shell.Warn(status.Problems)
	status.Hold = queue.Hold
	accounts.Store, accounts.Hold = store, queue.Hold
	videos.Guard(queue.Busy)
	videos.Configure(store.Media)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", system.Health)
	shell.Register(mux)
	if err := videos.Register(mux, shell); err != nil {
		return nil, fmt.Errorf("register library: %w", err)
	}
	if err := add.New(youtube, videos, queue, store).Register(mux, shell); err != nil {
		return nil, fmt.Errorf("register add: %w", err)
	}
	if err := discover.Register(mux, shell, discover.NewMusicBrainz(), accounts.Spotify, videos); err != nil {
		return nil, fmt.Errorf("register discover: %w", err)
	}
	if err := queue.Register(mux, shell); err != nil {
		return nil, fmt.Errorf("register download: %w", err)
	}
	if err := store.Register(mux, shell, settingsOptions(videos)); err != nil {
		return nil, fmt.Errorf("register settings: %w", err)
	}
	if err := playlists.Register(mux, shell, accounts.Spotify, videos); err != nil {
		return nil, fmt.Errorf("register playlists: %w", err)
	}
	if err := connectors.Register(mux, shell, accounts); err != nil {
		return nil, fmt.Errorf("register connectors: %w", err)
	}
	if err := login.Register(mux, shell); err != nil {
		return nil, fmt.Errorf("register auth: %w", err)
	}
	if err := system.Register(mux, shell, status); err != nil {
		return nil, fmt.Errorf("register system: %w", err)
	}
	return shell.Mount(login.Protect(mux)), nil
}

// settingsOptions gives the settings pages what only other features know.
func settingsOptions(videos *library.Library) settings.Options {
	options := settings.Options{
		Folders: []settings.Folder{
			{Label: "Music Videos", Path: videos.Folder(library.Video)},
			{Label: "Concerts", Path: videos.Folder(library.Concert)},
		},
		Check: videos.CheckRecycleBin,
		Example: func(naming settings.Naming) string {
			example, err := library.RelativePath(naming, "Linkin Park", "Numb", 2007, download.Extension)
			if err != nil {
				return ""
			}
			return example
		},
		Saved: videos.Rescan,
	}
	for _, profile := range download.Profiles {
		options.Profiles = append(options.Profiles, settings.Choice{ID: profile.ID, Label: profile.Label})
	}
	return options
}
