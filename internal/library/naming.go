package library

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

const (
	separator    = " - "
	maxNameBytes = 255
)

// forbidden mirrors yt-dlp's full-width replacements, so new names match old ones.
var forbidden = strings.NewReplacer(
	"/", "⧸", `\`, "⧹", "*", "＊", ":", "：", "?", "？",
	`"`, "＂", "<", "＜", ">", "＞", "|", "｜",
)

// ErrEmptyName reports an artist or title with nothing usable in it.
var ErrEmptyName = errors.New("name is empty or only dots")

// Sanitise turns text into a safe file name part.
//
// It returns ErrEmptyName when nothing but spaces, control characters or dots is left.
func Sanitise(text string) (string, error) {
	cleaned := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && !unicode.IsSpace(r) {
			return -1
		}
		return r
	}, text)
	cleaned = forbidden.Replace(norm.NFC.String(strings.Join(strings.Fields(cleaned), " ")))
	if strings.Trim(cleaned, ".") == "" {
		return "", fmt.Errorf("sanitise %q: %w", text, ErrEmptyName)
	}
	return cleaned, nil
}

// RelativePath returns "{Artist}/{Artist} - {Title}.{ext}", each part within 255 bytes.
//
// A long title is cut to fit. It returns an error when the artist or title is unusable,
// or when the artist leaves no room for a title.
func RelativePath(artist, title, extension string) (string, error) {
	safeArtist, err := Sanitise(artist)
	if err != nil {
		return "", fmt.Errorf("artist: %w", err)
	}
	safeTitle, err := Sanitise(title)
	if err != nil {
		return "", fmt.Errorf("title: %w", err)
	}
	suffix := "." + extension
	room := maxNameBytes - len(safeArtist) - len(separator) - len(suffix)
	safeTitle = strings.TrimSpace(truncate(safeTitle, room))
	if safeTitle == "" {
		return "", fmt.Errorf("artist %q is too long to leave room for a title; shorten it", artist)
	}
	return safeArtist + "/" + safeArtist + separator + safeTitle + suffix, nil
}

// Fold reduces text to a form that ignores case and accents, for comparisons.
func Fold(text string) string {
	chain := transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
	folded, _, err := transform.String(chain, text)
	if err != nil {
		folded = text // Comparing unfolded text only makes a match less likely.
	}
	return strings.ToLower(folded)
}

// titleFromName returns what follows the first " - " of a file name without extension.
func titleFromName(name string) string {
	if _, title, found := strings.Cut(name, separator); found {
		return title
	}
	return name
}

func truncate(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	if limit <= 0 {
		return ""
	}
	for !utf8.RuneStart(text[limit]) {
		limit--
	}
	return text[:limit]
}
