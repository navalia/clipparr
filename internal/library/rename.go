package library

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"slices"
	"strings"

	"golang.org/x/text/unicode/norm"
)

// Move is one file to rename, both paths relative to the root folder.
type Move struct {
	From string
	To   string
}

// Rename is a video whose name differs from the file format, with the files named after it.
type Rename struct {
	Artist string
	// Moves holds the video first, then its sidecar files.
	Moves []Move
	// Problem says why it cannot be renamed; empty when it can.
	Problem string
}

// RenamePlan lists what renaming one kind of library to the file format would change,
// sorted by artist and name. It only reads. Artist folders are never renamed.
//
// It returns an error when the library folder cannot be opened.
func (l *Library) RenamePlan(kind Kind) ([]Rename, error) {
	root, err := os.OpenRoot(l.folders[kind])
	if err != nil {
		return nil, fmt.Errorf("open library folder: %w", err)
	}
	defer root.Close()

	items := l.Snapshot().ItemsOf(kind)
	slices.SortFunc(items, func(a, b Item) int {
		if order := strings.Compare(Fold(a.Artist), Fold(b.Artist)); order != 0 {
			return order
		}
		return strings.Compare(a.Path, b.Path)
	})
	sidecars := sidecarsOf(root, items)

	var plan []Rename
	targets := map[string]int{}
	for _, item := range items {
		rename, changed := l.renameOf(item, sidecars[item.Path])
		if !changed {
			continue
		}
		for _, move := range rename.Moves {
			targets[move.To]++
		}
		plan = append(plan, rename)
	}
	for index := range plan {
		rename := &plan[index]
		if rename.Problem != "" {
			continue
		}
		dir := path.Dir(rename.Moves[0].From)
		if l.busy != nil && l.busy(kind, dir) {
			rename.Problem = "A download for this artist is queued or running."
			continue
		}
		for _, move := range rename.Moves {
			if _, err := root.Lstat(move.To); !errors.Is(err, fs.ErrNotExist) {
				rename.Problem = "A file with the new name already exists: " + path.Base(move.To)
			} else if targets[move.To] > 1 {
				rename.Problem = "Two files would get the same name: " + path.Base(move.To)
			}
		}
	}
	return plan, nil
}

// renameOf returns what to do with one video, and false when its name is already right.
func (l *Library) renameOf(item Item, sidecars []string) (Rename, bool) {
	dir, name := path.Split(item.Path)
	extension := path.Ext(name)
	stem := strings.TrimSuffix(name, extension)
	result := Rename{Artist: item.Artist}

	relative, err := RelativePath(NamingOf(l.media().Naming, item.Kind), item.Artist, titleAfter(stem, item.Artist), 0, strings.TrimPrefix(extension, "."))
	if err != nil {
		slog.Warn("plan a rename", "path", item.Path, "error", err)
		result.Moves = []Move{{item.Path, item.Path}}
		result.Problem = "No usable name can be made from this one; rename it by hand."
		return result, true
	}
	renamed := path.Base(relative)
	// Names written by macOS differ only in how accents are encoded.
	if norm.NFC.String(renamed) == norm.NFC.String(name) {
		return Rename{}, false
	}
	newStem := strings.TrimSuffix(renamed, path.Ext(renamed))
	result.Moves = []Move{{item.Path, dir + renamed}}
	for _, sidecar := range sidecars {
		target := newStem + strings.TrimPrefix(sidecar, stem)
		if len(target) > maxNameBytes {
			result.Problem = "The new name of " + sidecar + " would be too long."
		}
		result.Moves = append(result.Moves, Move{dir + sidecar, dir + target})
	}
	return result, true
}

// titleAfter returns the name without its leading artist, or the whole name when it does
// not start with one: in "Song - Live" nothing is an artist to cut off.
func titleAfter(name, artist string) string {
	names := []string{Fold(artist)}
	if safe, err := Sanitise(artist); err == nil {
		names = append(names, Fold(safe))
	}
	for at := range name {
		for _, separator := range []string{" ~ ", " - "} {
			if strings.HasPrefix(name[at:], separator) && slices.Contains(names, Fold(name[:at])) {
				return name[at+len(separator):]
			}
		}
	}
	return name
}

// sidecarsOf maps a video's path to the other files named after it, such as "name.nfo"
// or "name-thumb.jpg". A file goes to the video with the longest matching name.
func sidecarsOf(root *os.Root, items []Item) map[string][]string {
	videos := map[string][]string{}
	for _, item := range items {
		dir := path.Dir(item.Path)
		videos[dir] = append(videos[dir], item.Path)
	}
	found := map[string][]string{}
	for dir, paths := range videos {
		entries, err := fs.ReadDir(root.FS(), dir)
		if err != nil {
			slog.Warn("list sidecar files", "folder", dir, "error", err)
			continue
		}
		for _, entry := range entries {
			name := entry.Name()
			if entry.IsDir() || hidden(name) || videoExtensions[strings.ToLower(path.Ext(name))] {
				continue
			}
			owner, longest := "", 0
			for _, video := range paths {
				base := path.Base(video)
				stem := strings.TrimSuffix(base, path.Ext(base))
				rest, ok := strings.CutPrefix(name, stem)
				if ok && len(stem) > longest && (strings.HasPrefix(rest, ".") || strings.HasPrefix(rest, "-")) {
					owner, longest = video, len(stem)
				}
			}
			if owner != "" {
				found[owner] = append(found[owner], name)
			}
		}
	}
	return found
}

// RenameFiles renames the chosen videos and their sidecar files. confirmed maps a video's
// path to the new path the user was shown.
//
// Nothing is overwritten. It returns how many videos were renamed, and one error for each
// that was not.
func (l *Library) RenameFiles(kind Kind, confirmed map[string]string) (int, error) {
	l.renaming.Lock()
	defer l.renaming.Unlock()
	plan, err := l.RenamePlan(kind)
	if err != nil {
		return 0, err
	}
	root, err := os.OpenRoot(l.folders[kind])
	if err != nil {
		return 0, fmt.Errorf("open library folder: %w", err)
	}
	defer root.Close()

	done := 0
	var failures []error
	left := len(confirmed)
	for _, rename := range plan {
		video := rename.Moves[0]
		shown, chosen := confirmed[video.From]
		if !chosen {
			continue
		}
		left--
		switch {
		case rename.Problem != "":
			failures = append(failures, fmt.Errorf("%s: %s", video.From, rename.Problem))
		case shown != video.To:
			failures = append(failures, fmt.Errorf("%s: its new name changed since the preview; open it again", video.From))
		default:
			if err := moveAll(root, rename.Moves); err != nil {
				failures = append(failures, fmt.Errorf("%s: %w", video.From, err))
				continue
			}
			for _, move := range rename.Moves {
				slog.Info("renamed a file", "kind", kind, "from", move.From, "to", move.To)
			}
			l.forget(kind, video.From)
			done++
		}
	}
	if left > 0 {
		failures = append(failures, fmt.Errorf("%d of the chosen files are no longer there to rename; rescan the library", left))
	}
	l.Rescan()
	return done, errors.Join(failures...)
}

// moveAll renames every file or none.
func moveAll(root *os.Root, moves []Move) error {
	for index, move := range moves {
		err := moveFile(root, move.From, move.To)
		if err == nil {
			continue
		}
		for _, undo := range moves[:index] {
			if back := moveFile(root, undo.To, undo.From); back != nil {
				err = errors.Join(err, fmt.Errorf("%s keeps its new name: %w", undo.To, back))
			}
		}
		return fmt.Errorf("rename %s: %w; check the permissions of the library folder", move.From, err)
	}
	return nil
}

// moveFile renames without ever replacing a file.
func moveFile(root *os.Root, from, to string) error {
	err := root.Link(from, to)
	if err == nil {
		if err := root.Remove(from); err != nil {
			return errors.Join(err, root.Remove(to))
		}
		return nil
	}
	if errors.Is(err, fs.ErrExist) {
		return err
	}
	// Linux refuses to link a file another user owns, and some filesystems have no links.
	// A plain rename replaces its target, so look first.
	if _, statErr := root.Lstat(to); !errors.Is(statErr, fs.ErrNotExist) {
		return errors.Join(err, fs.ErrExist)
	}
	return root.Rename(from, to)
}
