package library

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"time"

	"clipparr/internal/settings"
)

// Library keeps the latest Snapshot and rescans the root folders on request.
type Library struct {
	folders map[Kind]string
	cache   string

	requests chan struct{}

	// renaming lets one rename run at a time.
	renaming sync.Mutex

	mutex    sync.RWMutex
	snapshot Snapshot
	// gone are deletions a running scan may not know of.
	gone map[removal]bool

	// media and busy are set once, before Run and before requests are served.
	media func() settings.Media
	busy  func(kind Kind, dir string) bool
}

// New returns a Library over the two root folders, caching images in cache.
//
// Nothing is read until Run is called.
func New(videos, concerts, cache string) *Library {
	return &Library{
		folders:  map[Kind]string{Video: videos, Concert: concerts},
		cache:    cache,
		media:    settings.DefaultMedia,
		requests: make(chan struct{}, 1),
	}
}

// Configure sets where the Media Management settings are read from.
func (l *Library) Configure(media func() settings.Media) {
	l.media = media
}

// Run scans once, then again after each Rescan and as often as the settings say, until
// ctx ends. It also empties the recycling bin of old files.
func (l *Library) Run(ctx context.Context) {
	l.Rescan()
	cleanup := time.NewTicker(time.Hour)
	defer cleanup.Stop()
	l.cleanRecycleBin(time.Now())
	scanned := time.Now()
	for {
		var due <-chan time.Time
		if every := l.media().Every(); every > 0 {
			due = time.After(time.Until(scanned.Add(every)))
		}
		select {
		case <-ctx.Done():
			return
		case <-l.requests:
		case <-due:
		case now := <-cleanup.C:
			l.cleanRecycleBin(now)
			continue
		}
		l.scan(ctx)
		scanned = time.Now()
	}
}

// Rescan asks for a new scan without waiting for it.
func (l *Library) Rescan() {
	l.mutex.Lock()
	l.snapshot.Scanning = true
	l.mutex.Unlock()
	select {
	case l.requests <- struct{}{}:
	default: // A scan is already waiting to start.
	}
}

// Snapshot returns the library as last read.
func (l *Library) Snapshot() Snapshot {
	l.mutex.RLock()
	defer l.mutex.RUnlock()
	return l.snapshot
}

// scan publishes the file list first, then adds media details and images one item at a time.
func (l *Library) scan(ctx context.Context) {
	previous := l.Snapshot()
	items, folders, problems := l.listAll(previous)
	l.publish(Snapshot{Items: items, Folders: folders, Problems: problems, Scanning: true})

	framed := map[string]bool{}
	analyse := l.media().AnalyseFiles
	for index := range items {
		if !analyse {
			break
		}
		if ctx.Err() != nil {
			return
		}
		item := items[index]
		folder := l.folders[item.Kind]
		if item.Media == (Media{}) {
			media, err := Probe(ctx, folder, item.Path)
			if err != nil {
				slog.Warn("read media details", "error", err)
				continue
			}
			item.Media = media
			items = slices.Clone(items)
			items[index] = item
			l.publish(Snapshot{Items: items, Folders: folders, Problems: problems, Scanning: true})
		}
		// One image per artist and kind: the card shows the first file.
		if key := string(item.Kind) + "/" + item.Artist; !framed[key] {
			if err := extractFrame(ctx, folder, l.cache, item); err != nil {
				slog.Warn("extract poster frame", "error", err)
				continue
			}
			framed[key] = true
		}
	}
	l.publish(Snapshot{Items: items, Folders: folders, Problems: maps.Clone(problems)})
}

// listAll lists both roots. A root that fails or turns up empty keeps its previous items.
func (l *Library) listAll(previous Snapshot) ([]Item, []ArtistFolder, map[Kind]string) {
	known := map[Kind]map[string]Item{Video: {}, Concert: {}}
	for _, item := range previous.Items {
		known[item.Kind][item.Path] = item
	}
	var items []Item
	var folders []ArtistFolder
	problems := map[Kind]string{}
	for _, kind := range kinds {
		folder := l.folders[kind]
		found, listed, err := list(kind, folder)
		switch {
		case err != nil:
			slog.Error("scan library", "kind", kind, "error", err)
			problems[kind] = fmt.Sprintf("Cannot read %s: %v. Check that the folder exists and is readable, then rescan.", folder, err)
		case len(found) == 0:
			problems[kind] = fmt.Sprintf("No videos found in %s. Files belong in one folder per artist.", folder)
		}
		if len(found) == 0 && len(known[kind]) > 0 {
			problems[kind] += " Showing the previous list."
			items = append(items, previous.ItemsOf(kind)...)
			for _, old := range previous.Folders {
				if old.Kind == kind {
					folders = append(folders, old)
				}
			}
			continue
		}
		folders = append(folders, listed...)
		for _, item := range found {
			if old, ok := known[kind][item.Path]; ok && old.Size == item.Size && old.ModTime.Equal(item.ModTime) {
				item.Media = old.Media
			}
			items = append(items, item)
		}
	}
	return items, folders, problems
}

func (l *Library) publish(snapshot Snapshot) {
	l.mutex.Lock()
	defer l.mutex.Unlock()
	l.snapshot = l.withoutGone(snapshot)
}
