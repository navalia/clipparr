package add

import (
	"regexp"
	"slices"
	"strings"
	"time"

	"clipparr/internal/library"
)

// concertLength is the duration above which a video is suggested as a concert.
const concertLength = 20 * time.Minute

// suggestion is only a starting point; the user has the last word.
type suggestion struct {
	Kind   library.Kind
	Artist string
	Title  string
}

var (
	// A hyphen needs spaces around it, so that names like "Jay-Z" stay whole.
	splitter      = regexp.MustCompile(`\s+-\s+|\s*[–—|]\s*`)
	brackets      = regexp.MustCompile(`\s*[(\[【]([^()\[\]【】]*)[)\]】]`)
	channelSuffix = regexp.MustCompile(`(?i)(\s*-\s*topic|\s*vevo|\s+official)$`)
	year          = regexp.MustCompile(`^(19|20)\d\d$`)
)

var (
	noise = []string{"official", "music", "video", "hd", "hq", "4k", "uhd", "1080p", "720p",
		"remaster", "remastered", "upgrade", "upgraded", "lyric", "lyrics", "visualizer",
		"audio", "videoclip", "clip", "ufficiale"}
	// Outside brackets, trailing noise is removed only when one of these is part of it.
	strongNoise = []string{"official", "ufficiale", "hd", "hq", "4k", "remastered", "visualizer"}
)

func suggest(video details, artists []string) suggestion {
	kind := library.Video
	if time.Duration(video.Duration*float64(time.Second)) > concertLength {
		kind = library.Concert
	}
	artist, title := split(video, artists)
	for _, known := range artists {
		if library.Fold(known) == library.Fold(artist) {
			artist = known
			break
		}
	}
	return suggestion{kind, artist, title}
}

// split prefers yt-dlp's own fields, then the title, then the channel.
func split(video details, artists []string) (artist, title string) {
	channel := video.Channel
	if channel == "" {
		channel = video.Uploader
	}
	channel = strings.TrimSpace(channelSuffix.ReplaceAllString(channel, ""))

	named := video.Artist
	if len(video.Artists) > 0 {
		named = video.Artists[0]
	}
	if named != "" && video.Track != "" {
		return named, clean(video.Track)
	}

	whole := clean(video.Title)
	found := splitter.FindStringIndex(whole)
	if found == nil {
		return channel, whole
	}
	artist, title = whole[:found[0]], whole[found[1]:]
	isArtist := func(text string) bool {
		folded := library.Fold(text)
		return folded == library.Fold(channel) || slices.ContainsFunc(artists, func(known string) bool {
			return library.Fold(known) == folded
		})
	}
	// "Title - Artist" is common.
	if isArtist(title) && !isArtist(artist) {
		artist, title = title, artist
	}
	// Some titles name the artist at both ends.
	if parts := splitter.FindAllStringIndex(title, -1); parts != nil {
		last := parts[len(parts)-1]
		if library.Fold(title[last[1]:]) == library.Fold(artist) {
			title = title[:last[0]]
		}
	}
	return artist, title
}

// clean removes marketing noise and keeps meaningful text such as "(Acoustic)".
func clean(text string) string {
	text = brackets.ReplaceAllStringFunc(text, func(group string) string {
		if onlyNoise(strings.Fields(brackets.FindStringSubmatch(group)[1])) {
			return ""
		}
		return group
	})
	words := strings.Fields(text)
	start, strong := len(words), false
	for start > 0 && slices.Contains(noise, strings.ToLower(words[start-1])) {
		start--
		strong = strong || slices.Contains(strongNoise, strings.ToLower(words[start]))
	}
	if strong && start > 0 {
		words = words[:start]
	}
	return strings.Trim(strings.Join(words, " "), " -–—|")
}

// onlyNoise also accepts a year next to "remaster", as in "(2019 Remaster)".
func onlyNoise(words []string) bool {
	remaster := slices.ContainsFunc(words, func(word string) bool {
		return strings.HasPrefix(strings.ToLower(word), "remaster")
	})
	for _, word := range words {
		if !slices.Contains(noise, strings.ToLower(word)) && !(remaster && year.MatchString(word)) {
			return false
		}
	}
	return true
}
