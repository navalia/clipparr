// Package add turns a pasted link or a search result into a download the user can review.
package add

import (
	"errors"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

var (
	// ErrNotLink reports text that is not a web address at all.
	ErrNotLink = errors.New("not a link")
	// ErrNotYouTube reports an address outside YouTube.
	ErrNotYouTube = errors.New("only YouTube video links are supported")
	// ErrPlaylistOnly reports a playlist link with no video in it.
	ErrPlaylistOnly = errors.New("this link holds only a playlist; paste the link of one video (playlists are not supported yet)")
)

var videoID = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)

var youtubeHosts = []string{"youtube.com", "www.youtube.com", "m.youtube.com", "music.youtube.com", "youtu.be"}

// parseLink extracts the video ID from a YouTube link, with or without "https://".
func parseLink(text string) (string, error) {
	text = strings.TrimSpace(text)
	if strings.ContainsAny(text, " \t\n") {
		return "", ErrNotLink
	}
	if !strings.Contains(text, "://") {
		host, _, _ := strings.Cut(text, "/")
		if !slices.Contains(youtubeHosts, strings.ToLower(host)) {
			return "", ErrNotLink
		}
		text = "https://" + text
	}
	link, err := url.Parse(text)
	if err != nil || (link.Scheme != "http" && link.Scheme != "https") {
		return "", ErrNotYouTube
	}
	host := strings.ToLower(link.Hostname())
	if !slices.Contains(youtubeHosts, host) {
		return "", ErrNotYouTube
	}
	path := strings.Split(strings.Trim(link.Path, "/"), "/")
	id := ""
	switch {
	case host == "youtu.be":
		id = path[0]
	case path[0] == "watch":
		id = link.Query().Get("v")
	case len(path) == 2 && slices.Contains([]string{"shorts", "live", "embed"}, path[0]):
		id = path[1]
	}
	if videoID.MatchString(id) {
		return id, nil
	}
	if link.Query().Has("list") {
		return "", ErrPlaylistOnly
	}
	return "", ErrNotYouTube
}

func canonicalURL(id string) string {
	return "https://www.youtube.com/watch?v=" + id
}
