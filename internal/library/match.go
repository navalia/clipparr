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
