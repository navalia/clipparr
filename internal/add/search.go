package add

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"clipparr/internal/library"
)

const (
	searchResults = 25
	searchTTL     = 10 * time.Minute
	// queryLimit is far above any real search, and keeps the command line small.
	queryLimit = 200
)

// result is one row of a flat search, which knows nothing about resolutions.
type result struct {
	ID         string  `json:"id"`
	Title      string  `json:"title"`
	Channel    string  `json:"channel"`
	Uploader   string  `json:"uploader"`
	Verified   bool    `json:"channel_is_verified"`
	Duration   float64 `json:"duration"`
	Views      int64   `json:"view_count"`
	LiveStatus string  `json:"live_status"`
	Thumbnails []struct {
		URL string `json:"url"`
	} `json:"thumbnails"`
}

// thumbnail returns the smallest usable picture: yt-dlp lists them from small to large.
func (r result) thumbnail() string {
	for _, picture := range r.Thumbnails {
		if address := safeThumbnail(picture.URL); address != "" {
			return address
		}
	}
	return ""
}

func (y YouTube) search(ctx context.Context, query string) ([]result, error) {
	output, err := y.run(ctx, fmt.Sprintf("search %q", query),
		"--flat-playlist", "-J", "--", fmt.Sprintf("ytsearch%d:%s", searchResults, query))
	if err != nil {
		return nil, err
	}
	var found struct {
		Entries []result `json:"entries"`
	}
	if err := json.Unmarshal(output, &found); err != nil {
		return nil, unreadable(err)
	}
	// Without a valid ID a row could never be added.
	return slices.DeleteFunc(found.Entries, func(r result) bool { return !videoID.MatchString(r.ID) }), nil
}

// searches keeps recent answers, so going back or changing type does not ask YouTube again.
type searches struct {
	mutex   sync.Mutex
	entries map[string]cached
}

type cached struct {
	results []result
	expires time.Time
}

func (s *searches) get(query string, now time.Time) ([]result, bool) {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	entry, known := s.entries[query]
	if !known || now.After(entry.expires) {
		return nil, false
	}
	return entry.results, true
}

func (s *searches) put(query string, results []result, now time.Time) {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	if len(s.entries) >= 50 {
		clear(s.entries)
	}
	if s.entries == nil {
		s.entries = map[string]cached{}
	}
	s.entries[query] = cached{results, now.Add(searchTTL)}
}

// rank orders results by how likely they are what the user wants. It never removes one;
// equal results keep YouTube's order.
func rank(results []result, kind library.Kind, query string) []result {
	score := videoScore
	if kind == library.Concert {
		score = concertScore
	}
	ranked := slices.Clone(results)
	slices.SortStableFunc(ranked, func(a, b result) int {
		return cmp.Compare(score(b, query), score(a, query))
	})
	return ranked
}

func videoScore(r result, query string) int {
	title, asked := words(r.Title), words(query)
	score := 0
	channel := strings.TrimSpace(channelSuffix.ReplaceAllString(r.Channel, ""))
	if name := strings.Join(words(channel), ""); name != "" && strings.Contains(strings.Join(asked, ""), name) {
		score += 4
	}
	lower := strings.ToLower(r.Channel)
	if strings.HasSuffix(lower, "vevo") || strings.HasSuffix(lower, " official") {
		score += 2
	}
	if r.Verified {
		score++
	}
	if slices.Contains(title, "video") && (slices.Contains(title, "official") || slices.Contains(title, "ufficiale")) {
		score += 3
	}
	for _, unwanted := range []string{"lyric", "lyrics", "cover", "reaction", "karaoke"} {
		// Asking for one of these words means it is wanted.
		if slices.Contains(title, unwanted) && !slices.Contains(asked, unwanted) {
			score -= 6
			break
		}
	}
	return score
}

func concertScore(r result, _ string) int {
	score := 0
	if time.Duration(r.Duration*float64(time.Second)) > concertLength {
		score += 4
	}
	title := " " + strings.Join(words(r.Title), " ") + " "
	for _, phrase := range []string{"full concert", "live at", "full show"} {
		if strings.Contains(title, " "+phrase+" ") {
			score += 2
			break
		}
	}
	return score
}

func words(text string) []string {
	return strings.FieldsFunc(library.Fold(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r)
	})
}

// formatViews shortens a count the way video sites do: 950, 45K, 2.9B.
func formatViews(count int64) string {
	for _, unit := range []struct {
		size   float64
		suffix string
	}{{1e9, "B"}, {1e6, "M"}, {1e3, "K"}} {
		if value := float64(count) / unit.size; value >= 1 {
			digits := 0
			if value < 10 {
				digits = 1
			}
			return strings.TrimSuffix(strconv.FormatFloat(value, 'f', digits, 64), ".0") + unit.suffix
		}
	}
	if count <= 0 {
		return ""
	}
	return strconv.FormatInt(count, 10)
}
