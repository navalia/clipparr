// Package discover finds artists and their official videos in public databases.
package discover

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"clipparr/internal/library"
)

const (
	musicBrainzURL = "https://musicbrainz.org/ws/2/"
	// userAgent names the app only: MusicBrainz asks who calls, and nothing personal is sent.
	userAgent = "Clipparr/1.0 (self-hosted)"

	pageSize = 100
	// The service often sheds load whoever is asking, and says to come back in a second.
	attempts  = 8
	cacheTTL  = time.Hour
	cacheSize = 200
	bodyLimit = 8 << 20
)

var errBusy = fmt.Errorf("MusicBrainz is busy: %d attempts failed; try again in a moment", attempts)

// Artist is one match of a search.
type Artist struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Disambiguation string `json:"disambiguation"`
	Type           string `json:"type"`
	Country        string `json:"country"`
}

// Entry is a music video or a concert release.
type Entry struct {
	Title string
	// Year is 0 when unknown.
	Year int
}

// Listing is what was read of a list so far.
type Listing struct {
	Entries []Entry
	// Read and Total count the results of MusicBrainz, before filtering and merging.
	Read, Total int
	// Pages is how many pages of results Entries comes from.
	Pages int
}

// MusicBrainz reads the public database, one request at a time.
type MusicBrainz struct {
	base     string
	client   *http.Client
	interval time.Duration

	// turn spaces requests, as the service asks.
	turn sync.Mutex
	last time.Time

	// guard is separate from turn, so that a cached answer never waits for a request.
	guard sync.Mutex
	cache map[string]answer
}

type answer struct {
	body    []byte
	expires time.Time
}

// NewMusicBrainz returns a client of musicbrainz.org.
func NewMusicBrainz() *MusicBrainz {
	return &MusicBrainz{base: musicBrainzURL, client: &http.Client{Timeout: 20 * time.Second}, interval: 1100 * time.Millisecond}
}

// Artists searches by name, best matches first.
func (m *MusicBrainz) Artists(ctx context.Context, name string) ([]Artist, error) {
	var found struct {
		Artists []Artist `json:"artists"`
	}
	// A quoted phrase keeps the name from being read as search syntax.
	query := `artist:"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(name) + `"`
	err := m.get(ctx, "artist", url.Values{"query": {query}, "limit": {"25"}}, &found)
	return found.Artists, err
}

// extras are videos that are not a music video: concert excerpts, lyrics, still images.
var extras = regexp.MustCompile(`(?i)\b(live|lyrics?|visuali[sz]er|audio|behind the scenes)\b`)

// Videos lists the recordings of an artist that are marked as video, one per title,
// from the first pages of results. On error it returns what was read before it.
func (m *MusicBrainz) Videos(ctx context.Context, artist string, pages int) (Listing, error) {
	type recording struct {
		Title          string `json:"title"`
		Disambiguation string `json:"disambiguation"`
		Released       string `json:"first-release-date"`
	}
	var entries entrySet
	// Leaving live recordings out of the search makes each page hold more music videos.
	query := "arid:" + artist + " AND video:true AND NOT comment:live"
	listing, err := m.read(ctx, "recording", query, pages, func(body []byte) (int, int, error) {
		var page struct {
			Count      int         `json:"count"`
			Recordings []recording `json:"recordings"`
		}
		err := json.Unmarshal(body, &page)
		for _, r := range page.Recordings {
			if !extras.MatchString(r.Disambiguation) && !strings.Contains(strings.ToLower(r.Title), "(live") && !strings.Contains(strings.ToLower(r.Title), "visualizer") {
				entries.add(plain(r.Title), plain(r.Title), year(r.Released))
			}
		}
		return len(page.Recordings), page.Count, err
	})
	listing.Entries = entries.sorted()
	return listing, err
}

// Concerts lists the official live releases of an artist that exist on a video disc or
// tape, one per release group, from the first pages of results. On error it returns what
// was read before it.
func (m *MusicBrainz) Concerts(ctx context.Context, artist string, pages int) (Listing, error) {
	type release struct {
		Date  string `json:"date"`
		Media []struct {
			Format string `json:"format"`
		} `json:"media"`
		Group struct {
			ID    string `json:"id"`
			Title string `json:"title"`
		} `json:"release-group"`
	}
	var entries entrySet
	query := "arid:" + artist + " AND secondarytype:live AND status:official"
	listing, err := m.read(ctx, "release", query, pages, func(body []byte) (int, int, error) {
		var page struct {
			Count    int       `json:"count"`
			Releases []release `json:"releases"`
		}
		err := json.Unmarshal(body, &page)
		for _, r := range page.Releases {
			for _, medium := range r.Media {
				if isVideo(medium.Format) {
					entries.add(r.Group.ID, plain(r.Group.Title), year(r.Date))
					break
				}
			}
		}
		return len(page.Releases), page.Count, err
	})
	listing.Entries = entries.sorted()
	return listing, err
}

func isVideo(format string) bool {
	for _, kind := range []string{"DVD-Audio", "DualDisc"} {
		if format == kind {
			return false
		}
	}
	for _, kind := range []string{"DVD", "Blu-ray", "HD-DVD", "VHS", "LaserDisc", "VCD", "SVCD"} {
		if strings.HasPrefix(format, kind) {
			return true
		}
	}
	return false
}

// plain swaps the typographic marks MusicBrainz uses for the ones file names usually have.
func plain(text string) string {
	return strings.NewReplacer("’", "'", "‘", "'", "“", `"`, "”", `"`, "‐", "-", "‑", "-", "…", "...").Replace(text)
}

func year(date string) int {
	if len(date) < 4 {
		return 0
	}
	value, err := strconv.Atoi(date[:4])
	if err != nil {
		return 0
	}
	return value
}

// entrySet keeps one entry per key, with its earliest known year.
type entrySet map[string]Entry

func (s *entrySet) add(key, title string, released int) {
	if *s == nil {
		*s = entrySet{}
	}
	key = library.Fold(key)
	known, ok := (*s)[key]
	if !ok {
		known = Entry{Title: title}
	}
	if released > 0 && (known.Year == 0 || released < known.Year) {
		known.Year = released
	}
	(*s)[key] = known
}

// sorted returns the newest first, unknown years last.
func (s entrySet) sorted() []Entry {
	var found []Entry
	for _, entry := range s {
		found = append(found, entry)
	}
	slices.SortFunc(found, func(a, b Entry) int {
		return cmp.Or(cmp.Compare(b.Year, a.Year), strings.Compare(library.Fold(a.Title), library.Fold(b.Title)))
	})
	return found
}

// read goes through the first pages of a search, fewer when it ends before. take returns
// how many results a page held and how many there are in all.
func (m *MusicBrainz) read(ctx context.Context, resource, query string, pages int, take func([]byte) (int, int, error)) (Listing, error) {
	var listing Listing
	for listing.Pages < pages {
		var body json.RawMessage
		values := url.Values{"query": {query}, "limit": {strconv.Itoa(pageSize)}, "offset": {strconv.Itoa(listing.Read)}}
		if err := m.get(context.WithValue(ctx, pageKey{}, listing.Pages+1), resource, values, &body); err != nil {
			return listing, err
		}
		held, total, err := take(body)
		if err != nil {
			return listing, fmt.Errorf("read the answer of MusicBrainz: %w", err)
		}
		listing.Pages++
		listing.Read += held
		listing.Total = total
		if held == 0 {
			listing.Total = listing.Read
		}
		if listing.Read >= listing.Total {
			break
		}
	}
	return listing, nil
}

func (m *MusicBrainz) get(ctx context.Context, resource string, values url.Values, into any) error {
	values.Set("fmt", "json")
	address := m.base + resource + "?" + values.Encode()
	body, ok := m.cached(address)
	if !ok {
		var err error
		if body, err = m.request(ctx, address); err != nil {
			return err
		}
	}
	if err := json.Unmarshal(body, into); err != nil {
		return fmt.Errorf("read the answer of MusicBrainz: %w", err)
	}
	return nil
}

func (m *MusicBrainz) cached(address string) ([]byte, bool) {
	m.guard.Lock()
	defer m.guard.Unlock()
	known, ok := m.cache[address]
	return known.body, ok && time.Now().Before(known.expires)
}

// request waits for its turn, then asks and remembers the answer.
func (m *MusicBrainz) request(ctx context.Context, address string) ([]byte, error) {
	tell(ctx, 0)
	m.turn.Lock()
	defer m.turn.Unlock()
	// Another caller may have asked the same while this one was waiting.
	if body, ok := m.cached(address); ok {
		return body, nil
	}
	body, err := m.fetch(ctx, address)
	if err != nil {
		return nil, err
	}
	m.guard.Lock()
	defer m.guard.Unlock()
	if m.cache == nil || len(m.cache) >= cacheSize {
		m.cache = map[string]answer{}
	}
	m.cache[address] = answer{body, time.Now().Add(cacheTTL)}
	return body, nil
}

// fetch is called with turn held. A busy service is asked again a few times.
func (m *MusicBrainz) fetch(ctx context.Context, address string) ([]byte, error) {
	for attempt := range attempts {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(time.Until(m.last.Add(m.interval))):
		}
		tell(ctx, attempt+1)
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
		if err != nil {
			return nil, err
		}
		request.Header.Set("User-Agent", userAgent)
		response, err := m.client.Do(request)
		m.last = time.Now()
		if err != nil {
			return nil, fmt.Errorf("MusicBrainz cannot be reached; check the network: %w", err)
		}
		body, err := io.ReadAll(io.LimitReader(response.Body, bodyLimit))
		response.Body.Close()
		switch {
		case response.StatusCode == http.StatusServiceUnavailable || response.StatusCode == http.StatusTooManyRequests:
			continue
		case response.StatusCode != http.StatusOK:
			return nil, fmt.Errorf("MusicBrainz answered with status %d; try again later", response.StatusCode)
		case err != nil:
			return nil, fmt.Errorf("read the answer of MusicBrainz: %w", err)
		}
		return body, nil
	}
	return nil, errBusy
}
