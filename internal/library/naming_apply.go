package library

import (
	"fmt"
	"path"
	"regexp"
	"strconv"
	"strings"

	"clipparr/internal/settings"
)

// emptyBrackets is what is left of "({Year})" when the year is unknown.
var emptyBrackets = regexp.MustCompile(`\(\s*\)|\[\s*\]|\{\s*\}`)

// RelativePath returns "{Artist}/{file}.{ext}" as naming says, each part within 255 bytes.
//
// year is 0 when unknown. A long title is cut to fit. It returns an error when the artist
// or title is unusable, or when they leave no room for a title.
func RelativePath(naming settings.Naming, artist, title string, year int, extension string) (string, error) {
	safeArtist, err := sanitise(artist, naming)
	if err != nil {
		return "", fmt.Errorf("artist: %w", err)
	}
	safeTitle, err := sanitise(title, naming)
	if err != nil {
		return "", fmt.Errorf("title: %w", err)
	}
	released := ""
	if year > 0 {
		released = strconv.Itoa(year)
	}
	name := func(title string) string {
		filled := strings.NewReplacer("{Artist}", safeArtist, "{Title}", title, "{Year}", released).Replace(naming.Format)
		if released == "" && strings.Contains(naming.Format, "{Year}") {
			filled = emptyBrackets.ReplaceAllString(filled, "")
		}
		return strings.Trim(strings.Join(strings.Fields(filled), " "), " -")
	}
	suffix := "." + extension
	// The title may appear more than once in the format.
	times := max(1, strings.Count(naming.Format, "{Title}"))
	room := (maxNameBytes - len(suffix) - len(name("x")) + times) / times
	safeTitle = strings.TrimSpace(truncate(safeTitle, room))
	file := name(safeTitle)
	if safeTitle == "" || len(file)+len(suffix) > maxNameBytes || strings.HasPrefix(file, ".") {
		return "", fmt.Errorf("artist %q and title leave no usable file name; shorten them or change the format", artist)
	}
	return safeArtist + "/" + file + suffix, nil
}

// NamingOf returns the naming of one kind of library.
func NamingOf(naming settings.Naming, kind Kind) settings.Naming {
	if kind == Concert {
		return naming.ForConcerts()
	}
	return naming
}

// WithExtension replaces the extension of a relative path, keeping the name within 255 bytes.
func WithExtension(relative, extension string) string {
	stem := strings.TrimSuffix(path.Base(relative), path.Ext(relative))
	suffix := "." + extension
	return path.Join(path.Dir(relative), strings.TrimSpace(truncate(stem, maxNameBytes-len(suffix)))+suffix)
}
