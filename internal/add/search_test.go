package add

import (
	"slices"
	"testing"
	"time"

	"clipparr/internal/library"
)

func TestRank(t *testing.T) {
	cases := []struct {
		name  string
		kind  library.Kind
		query string
		// In YouTube's order.
		results []result
		want    []string
	}{
		{"artist channel and official video first", library.Video, "linkin park numb", []result{
			{ID: "lyrics", Title: "Linkin Park - Numb (Lyrics)", Channel: "7clouds", Verified: true},
			{ID: "upload", Title: "Linkin Park - Numb", Channel: "LatinHype"},
			{ID: "live", Title: "Numb (Live)", Channel: "Linkin Park", Verified: true},
			{ID: "official", Title: "Numb (Official Music Video)", Channel: "Linkin Park", Verified: true},
		}, []string{"official", "live", "upload", "lyrics"}},
		{"vevo channel", library.Video, "numb", []result{
			{ID: "plain", Title: "Numb"},
			{ID: "vevo", Title: "Numb", Channel: "LinkinParkVEVO"},
		}, []string{"vevo", "plain"}},
		{"a wanted word is not penalised", library.Video, "numb karaoke", []result{
			{ID: "karaoke", Title: "Numb (Karaoke)", Verified: true},
			{ID: "other", Title: "Numb"},
		}, []string{"karaoke", "other"}},
		{"long and full concerts first", library.Concert, "linkin park", []result{
			{ID: "video", Title: "Numb (Official Music Video)", Duration: 187},
			{ID: "song", Title: "Numb live at Texas", Duration: 200},
			{ID: "long", Title: "Linkin Park Mix", Duration: 3600},
			{ID: "concert", Title: "Linkin Park - Full Concert", Duration: 3600},
		}, []string{"concert", "long", "song", "video"}},
	}
	for _, tc := range cases {
		var got []string
		for _, found := range rank(tc.results, tc.kind, tc.query) {
			got = append(got, found.ID)
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestSearchCacheExpires(t *testing.T) {
	var cache searches
	now := time.Now()
	cache.put("numb", []result{{ID: "a"}}, now)
	if _, known := cache.get("numb", now.Add(searchTTL-time.Second)); !known {
		t.Error("a recent search was forgotten")
	}
	if _, known := cache.get("numb", now.Add(searchTTL+time.Second)); known {
		t.Error("an old search was kept")
	}
}

func TestFormatViews(t *testing.T) {
	for count, want := range map[int64]string{0: "", 950: "950", 1000: "1K", 8508401: "8.5M", 45_000_000: "45M", 2860936259: "2.9B"} {
		if got := formatViews(count); got != want {
			t.Errorf("formatViews(%d) = %q, want %q", count, got, want)
		}
	}
}
