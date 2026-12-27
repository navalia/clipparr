package connectors

import (
	"context"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	// SongPage is the most songs Spotify gives in one search, and SongLimit how far a
	// search can be read.
	SongPage  = 10
	SongLimit = 1000

	songsKept  = time.Hour
	songsCache = 500
)

// remaster is what Spotify adds to the title of a reissued song.
var remaster = regexp.MustCompile(`(?i)\s*(-\s*|\()(\d{4}\s+)?(digital(ly)?\s+)?remaster(ed)?(\s+version)?(\s+\d{4})?\)?\s*$`)

// PlainTitle drops from a title what says which edition of the song it is.
func PlainTitle(title string) string {
	return remaster.ReplaceAllString(title, "")
}

// Search reads one page of what the catalogue has for some words: artists by name, and
// songs. total counts all the songs there are to read.
func (s *Spotify) Search(ctx context.Context, text string, offset int) (artists []string, tracks []Track, total int, err error) {
	var page struct {
		Artists struct {
			Items []*struct {
				Name string `json:"name"`
			} `json:"items"`
		} `json:"artists"`
		Tracks struct {
			Total int `json:"total"`
			Items []*struct {
				Name    string `json:"name"`
				Artists []struct {
					Name string `json:"name"`
				} `json:"artists"`
			} `json:"items"`
		} `json:"tracks"`
	}
	query := url.Values{"type": {"artist,track"}, "q": {text}}
	if err := s.get(ctx, "/search", query, SongPage, offset, &page); err != nil {
		return nil, nil, 0, err
	}
	for _, item := range page.Artists.Items {
		if item != nil && item.Name != "" {
			artists = append(artists, item.Name)
		}
	}
	for _, item := range page.Tracks.Items {
		if item == nil || item.Name == "" {
			continue
		}
		track := Track{Title: item.Name}
		for _, performer := range item.Artists {
			track.Artists = append(track.Artists, performer.Name)
		}
		tracks = append(tracks, track)
	}
	return artists, tracks, min(page.Tracks.Total, SongLimit), nil
}

// Song is a track found by a search.
type Song struct {
	Title   string
	Artists []string
	// Year is 0 when unknown.
	Year int
}

type songs struct {
	found   []Song
	total   int
	expires time.Time
}

// Songs reads one page of the songs found for an artist, starting at offset. total counts
// all there are to read. Pages are remembered for a while, as each one is a request.
func (s *Spotify) Songs(ctx context.Context, artist string, offset int) (found []Song, total int, err error) {
	connected, err := s.Connected()
	if err != nil {
		return nil, 0, err
	}
	if !connected {
		return nil, 0, ErrSpotifyDisconnected
	}
	key := artist + "\x00" + strconv.Itoa(offset)
	s.mu.Lock()
	known, ok := s.songs[key]
	s.mu.Unlock()
	if ok && time.Now().Before(known.expires) {
		return known.found, known.total, nil
	}

	var page struct {
		Tracks struct {
			Total int `json:"total"`
			Items []*struct {
				Name  string `json:"name"`
				Album struct {
					Released string `json:"release_date"`
				} `json:"album"`
				Artists []struct {
					Name string `json:"name"`
				} `json:"artists"`
			} `json:"items"`
		} `json:"tracks"`
	}
	// Quoted, so that the name is not read as search syntax.
	query := url.Values{"type": {"track"}, "q": {`artist:"` + strings.ReplaceAll(artist, `"`, " ") + `"`}}
	if err := s.get(ctx, "/search", query, SongPage, offset, &page); err != nil {
		return nil, 0, err
	}
	for _, item := range page.Tracks.Items {
		if item == nil || item.Name == "" {
			continue
		}
		song := Song{Title: item.Name}
		if len(item.Album.Released) >= 4 {
			song.Year, _ = strconv.Atoi(item.Album.Released[:4]) // Anything else stays unknown.
		}
		for _, performer := range item.Artists {
			song.Artists = append(song.Artists, performer.Name)
		}
		found = append(found, song)
	}
	total = min(page.Tracks.Total, SongLimit)

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.songs == nil || len(s.songs) >= songsCache {
		s.songs = map[string]songs{}
	}
	s.songs[key] = songs{found, total, time.Now().Add(songsKept)}
	return found, total, nil
}
