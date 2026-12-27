package discover

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func TestLists(t *testing.T) {
	busy := true
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if busy {
			busy = false
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		if r.Header.Get("User-Agent") != userAgent {
			t.Errorf("User-Agent %q", r.Header.Get("User-Agent"))
		}
		switch {
		case strings.HasSuffix(r.URL.Path, "recording"):
			w.Write([]byte(`{"count":5,"recordings":[{"title":"Numb","first-release-date":"2007"},{"title":"Numb","first-release-date":"2003-09"},
				{"title":"Faint","disambiguation":"live, 2003"},{"title":"Intro (live)"},{"title":"Don’t Stay","disambiguation":"official video"}]}`))
		default:
			w.Write([]byte(`{"count":3,"releases":[{"date":"2003-11","media":[{"format":"CD"},{"format":"DVD-Video"}],"release-group":{"id":"a","title":"Live in Texas"}},
				{"date":"2008","media":[{"format":"Blu-ray"}],"release-group":{"id":"a","title":"Live in Texas"}},
				{"date":"2017","media":[{"format":"CD"},{"format":"DVD-Audio"}],"release-group":{"id":"b","title":"Audio only"}}]}`))
		}
	}))
	defer server.Close()
	source := &MusicBrainz{base: server.URL + "/", client: server.Client()}

	videos, err := source.Videos(context.Background(), "x", 1)
	if want := []Entry{{"Numb", 2003}, {"Don't Stay", 0}}; err != nil || videos.Read != videos.Total || !slices.Equal(videos.Entries, want) {
		t.Errorf("videos: %+v, %v", videos, err)
	}
	concerts, err := source.Concerts(context.Background(), "x", 1)
	if want := []Entry{{"Live in Texas", 2003}}; err != nil || !slices.Equal(concerts.Entries, want) {
		t.Errorf("concerts: %v, %v", concerts, err)
	}
}

func TestPaging(t *testing.T) {
	var offsets []string
	failing := true
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		offset := r.URL.Query().Get("offset")
		offsets = append(offsets, offset)
		if offset == "1" && failing {
			failing = false
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		fmt.Fprintf(w, `{"count":2,"recordings":[{"title":"Song %s"}]}`, offset)
	}))
	defer server.Close()
	source := &MusicBrainz{base: server.URL + "/", client: server.Client()}

	for _, step := range []struct {
		pages, read int
		fails       bool
	}{{1, 1, false}, {2, 1, true}, {2, 2, false}, {5, 2, false}} {
		found, err := source.Videos(context.Background(), "x", step.pages)
		if (err != nil) != step.fails || found.Read != step.read || len(found.Entries) != step.read {
			t.Errorf("%d pages: %+v, %v", step.pages, found, err)
		}
	}
	// Pages already read are not asked again.
	if want := []string{"0", "1", "1"}; !slices.Equal(offsets, want) {
		t.Errorf("asked %v, want %v", offsets, want)
	}
}

func TestProgress(t *testing.T) {
	var loading tracker
	var seen []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		answer := httptest.NewRecorder()
		loading.ServeHTTP(answer, httptest.NewRequest(http.MethodGet, "/?for=video/x", nil))
		seen = append(seen, answer.Body.String())
		if len(seen) == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Write([]byte(`{"count":0}`))
	}))
	defer server.Close()
	source := &MusicBrainz{base: server.URL + "/", client: server.Client()}

	ctx, done := loading.watch(context.Background(), "video/x")
	if _, err := source.Videos(ctx, "x", 1); err != nil {
		t.Fatal(err)
	}
	done()
	want := []string{"Asking MusicBrainz… page 1, attempt 1 of 8", "Asking MusicBrainz… page 1, attempt 2 of 8"}
	if !slices.Equal(seen, want) || len(loading.running) != 0 {
		t.Errorf("progress %q, left %v", seen, loading.running)
	}
}
