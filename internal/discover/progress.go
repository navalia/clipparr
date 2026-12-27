package discover

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"sync"
)

// Progress is where a call to MusicBrainz stands.
type Progress struct {
	// Page is the page of results being asked for, 0 for a search that has one only.
	Page int
	// Attempt is 0 while waiting for other requests to end.
	Attempt int
}

func (p Progress) String() string {
	text := "Asking MusicBrainz…"
	if p.Page > 0 {
		text += fmt.Sprintf(" page %d,", p.Page)
	}
	if p.Attempt == 0 {
		return text + " waiting for another request"
	}
	return text + fmt.Sprintf(" attempt %d of %d", p.Attempt, attempts)
}

type watcherKey struct{}

type pageKey struct{}

// tell reports to whoever watches the call, if anyone does.
func tell(ctx context.Context, attempt int) {
	if watcher, ok := ctx.Value(watcherKey{}).(func(Progress)); ok {
		page, _ := ctx.Value(pageKey{}).(int)
		watcher(Progress{page, attempt})
	}
}

// tracker keeps the progress of the lists being loaded, for the pages to ask about.
type tracker struct {
	mu      sync.Mutex
	running map[string]Progress
}

// watch records the progress of the calls made with the returned context, until done.
func (t *tracker) watch(ctx context.Context, name string) (context.Context, func()) {
	watched := context.WithValue(ctx, watcherKey{}, func(progress Progress) {
		t.mu.Lock()
		defer t.mu.Unlock()
		if t.running == nil {
			t.running = map[string]Progress{}
		}
		t.running[name] = progress
	})
	return watched, func() {
		t.mu.Lock()
		defer t.mu.Unlock()
		delete(t.running, name)
	}
}

// ServeHTTP answers with a line of text, empty when nothing is being asked.
func (t *tracker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	t.mu.Lock()
	progress, ok := t.running[r.URL.Query().Get("for")]
	t.mu.Unlock()
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if ok {
		io.WriteString(w, progress.String())
	}
}
