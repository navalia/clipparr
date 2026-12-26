package library

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"

	"clipparr/internal/settings"
)

const (
	maxNameBytes = 255
)

// forbidden mirrors yt-dlp's full-width replacements, so new names match old ones.
var forbidden = []string{
	"/", "⧸", `\`, "⧹", "*", "＊", "?", "？", `"`, "＂", "<", "＜", ">", "＞", "|", "｜",
}

// replacer deals with the characters a file name cannot hold, as naming says.
func replacer(naming settings.Naming) *strings.Replacer {
	pairs := slices.Clone(forbidden)
	if !naming.ReplaceIllegal {
		for index := 1; index < len(pairs); index += 2 {
			pairs[index] = ""
		}
		return strings.NewReplacer(append(pairs, ":", "")...)
	}
	switch naming.Colon {
	case "delete":
		pairs = append(pairs, ":", "")
	case "dash":
		pairs = append(pairs, ":", "-")
	case "space-dash":
		pairs = append(pairs, ":", " -")
	case "space-dash-space":
		pairs = append(pairs, ":", " - ")
	case "smart":
		pairs = append(pairs, ": ", " - ", ":", "-")
	default:
		pairs = append(pairs, ":", "：")
	}
	return strings.NewReplacer(pairs...)
}

// ErrEmptyName reports an artist or title with nothing usable in it.
var ErrEmptyName = errors.New("name is empty or only dots")

// Sanitise turns text into a safe file name part, with the default naming.
//
// It returns ErrEmptyName when nothing but spaces, control characters or dots is left.
func Sanitise(text string) (string, error) {
	return sanitise(text, settings.DefaultNaming())
}

func sanitise(text string, naming settings.Naming) (string, error) {
	cleaned := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && !unicode.IsSpace(r) {
			return -1
		}
		return r
	}, text)
	cleaned = replacer(naming).Replace(norm.NFC.String(strings.Join(strings.Fields(cleaned), " ")))
	cleaned = strings.Join(strings.Fields(cleaned), " ")
	if strings.Trim(cleaned, ".") == "" {
		return "", fmt.Errorf("sanitise %q: %w", text, ErrEmptyName)
	}
	return cleaned, nil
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

// titleFromName returns what follows the artist in a file name without extension.
//
// The artist ends at the first " ~ ", or at the first " - " in files named the older way.
func titleFromName(name string) string {
	cut := -1
	for _, separator := range []string{" ~ ", " - "} {
		if at := strings.Index(name, separator); at >= 0 && (cut < 0 || at < cut) {
			cut = at
		}
	}
	if cut < 0 {
		return name
	}
	return name[cut+len(" ~ "):]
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
