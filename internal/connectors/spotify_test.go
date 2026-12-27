package connectors

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestSpotify(t *testing.T) {
	revoked := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/token":
			if revoked {
				w.WriteHeader(http.StatusBadRequest)
				w.Write([]byte(`{"error":"invalid_grant"}`))
				return
			}
			w.Write([]byte(`{"access_token":"a","refresh_token":"r","expires_in":3600}`))
		case "/me/playlists":
			w.Write([]byte(`{"next":"more","items":[{"id":"mine","name":"Mine","owner":{"display_name":"Me"},"items":{"total":2}},{"id":"other","name":"Followed"},null]}`))
		case "/playlists/mine/items":
			w.Write([]byte(`{"items":[{"item":{"type":"track","name":"Numb","artists":[{"name":"Linkin Park"}]}},{"item":{"type":"episode","name":"Talk"}},{"item":null}]}`))
		default:
			w.WriteHeader(http.StatusForbidden)
		}
	}))
	defer server.Close()
	path := filepath.Join(t.TempDir(), "spotify.json")
	spotify := NewSpotify(path)
	spotify.accounts, spotify.service = server.URL, server.URL
	ctx := context.Background()

	if _, _, err := spotify.Playlists(ctx, 0); !errors.Is(err, ErrSpotifyDisconnected) {
		t.Errorf("before connecting: %v", err)
	}
	if err := spotify.Begin("0123456789abcdef"); err != nil {
		t.Fatal(err)
	}
	asked, err := url.Parse(spotify.AuthorizeURL())
	if err != nil {
		t.Fatal(err)
	}
	if err := spotify.Finish(ctx, SpotifyRedirect+"?code=c&state=wrong"); !errors.Is(err, errStale) {
		t.Errorf("wrong state: %v", err)
	}
	if err := spotify.Finish(ctx, SpotifyRedirect+"?code=c&state="+asked.Query().Get("state")); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("account file: %v, %v", info, err)
	}

	lists, next, err := spotify.Playlists(ctx, 0)
	if want := []Playlist{{"mine", "Mine", "Me", 2}}; err != nil || next != playlistPage || !slices.Equal(lists, want) {
		t.Errorf("playlists: %v, %d, %v", lists, next, err)
	}
	tracks, next, err := spotify.Tracks(ctx, "mine", 0)
	if err != nil || next != 0 || len(tracks) != 1 || tracks[0].Title != "Numb" || !slices.Equal(tracks[0].Artists, []string{"Linkin Park"}) {
		t.Errorf("tracks: %v, %d, %v", tracks, next, err)
	}
	if _, _, err := spotify.Tracks(ctx, "other", 0); !errors.Is(err, ErrPlaylist) {
		t.Errorf("another's playlist: %v", err)
	}

	revoked, spotify.access = true, ""
	if _, _, err := spotify.Playlists(ctx, 0); !errors.Is(err, ErrSpotifyDisconnected) {
		t.Errorf("revoked: %v", err)
	}
	if connected, err := spotify.Connected(); connected || err != nil {
		t.Errorf("still connected: %v, %v", connected, err)
	}
}
