package library

import (
	"os"
	"slices"
	"strings"
	"unicode"
)

// noiseWords say nothing about which song or show a title names.
var noiseWords = []string{"official", "music", "video", "hd", "4k", "remastered", "lyric", "lyrics"}

// matchKey reduces a title to its meaningful words, ignoring case, accents and punctuation.
func matchKey(title string) string {
	words := strings.FieldsFunc(Fold(title), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r) && r != '\'' && r != '’'
	})
	meaningful := slices.DeleteFunc(slices.Clone(words), func(word string) bool {
		return slices.Contains(noiseWords, word)
	})
	if len(meaningful) == 0 {
		meaningful = words
	}
	return strings.Join(meaningful, " ")
}

// LikelyDuplicates returns the items that seem to be the same artist and title.
func LikelyDuplicates(items []Item, artist, title string) []Item {
	// Compare the forms that would be written to disk, where "/" and others are replaced.
	safeArtist, artistErr := Sanitise(artist)
	safeTitle, titleErr := Sanitise(title)
	if artistErr != nil || titleErr != nil {
		return nil
	}
	var found []Item
	for _, item := range items {
		if Fold(item.Artist) == Fold(safeArtist) && matchKey(item.Title) == matchKey(safeTitle) {
			found = append(found, item)
		}
	}
	return found
}

// Folder returns the root folder of a kind.
func (l *Library) Folder(kind Kind) string {
	return l.folders[kind]
}

// Exists reports whether something is already at the relative path of a kind.
//
// A folder that cannot be opened counts as not holding it; scanning reports that problem.
func (l *Library) Exists(kind Kind, relative string) bool {
	root, err := os.OpenRoot(l.folders[kind])
	if err != nil {
		return false
	}
	defer root.Close()
	_, err = root.Lstat(relative)
	return err == nil
}

// Artists returns the artist folder names in use, without repeats.
func (s Snapshot) Artists() []string {
	var names []string
	for _, item := range s.Items {
		names = append(names, item.Artist)
	}
	for _, folder := range s.Folders {
		names = append(names, folder.Name)
	}
	slices.Sort(names)
	return slices.Compact(names)
}

// Spelling returns the artist as the library writes it, or name when it has none, so
// that no second folder appears for the same artist.
func (s Snapshot) Spelling(name string) string {
	for _, known := range s.Artists() {
		if Fold(known) == Fold(name) {
			return known
		}
	}
	return name
}

// Resemblance says how an artist compares with those already in the library.
type Resemblance int

const (
	// NewArtist is one the library has nothing like.
	NewArtist Resemblance = iota
	// SimilarArtist is close to one the library has: maybe the same, written another way.
	SimilarArtist
	// KnownArtist has a folder under this name.
	KnownArtist
)

// Resembles compares name with the artists of the library. like is the one it is, or
// seems to be, and empty for a new artist.
func (s Snapshot) Resembles(name string) (found Resemblance, like string) {
	safe, err := Sanitise(name)
	if err != nil {
		return NewArtist, ""
	}
	for _, known := range s.Artists() {
		if Fold(known) == Fold(safe) {
			return KnownArtist, known
		}
		if like == "" && similarNames(artistWords(known), artistWords(safe)) {
			found, like = SimilarArtist, known
		}
	}
	return found, like
}

// artistWords drops what writers of a name often disagree on: punctuation, "the", "and".
func artistWords(name string) []string {
	words := strings.FieldsFunc(Fold(name), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) })
	return slices.DeleteFunc(words, func(word string) bool { return word == "the" || word == "and" || word == "e" })
}

// similarNames reports whether two names differ by spacing, by added words such as a
// guest artist, or by a typing mistake or two.
func similarNames(a, b []string) bool {
	if len(a) == 0 || len(b) == 0 {
		return false
	}
	if len(a) > len(b) {
		a, b = b, a
	}
	short, long := []rune(strings.Join(a, "")), []rune(strings.Join(b, ""))
	// A very short name is inside too many others to mean anything.
	if len(short) < 4 {
		return string(short) == string(long)
	}
	if slices.Equal(a, b[:len(a)]) {
		return true
	}
	allowed := 1
	if len(short) >= 8 {
		allowed = 2
	}
	return distance(short, long) <= allowed
}

// distance counts the letters to add, remove or change to turn a into b.
func distance(a, b []rune) int {
	row := make([]int, len(b)+1)
	for j := range row {
		row[j] = j
	}
	for i := 1; i <= len(a); i++ {
		diagonal := row[0]
		row[0] = i
		for j := 1; j <= len(b); j++ {
			changed := diagonal
			if a[i-1] != b[j-1] {
				changed++
			}
			diagonal = row[j]
			row[j] = min(changed, row[j]+1, row[j-1]+1)
		}
	}
	return row[len(b)]
}
