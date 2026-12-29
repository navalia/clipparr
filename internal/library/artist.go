package library

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"

	"golang.org/x/text/unicode/norm"
)

// ArtistRename is what renaming an artist moves.
type ArtistRename struct {
	Relocation
	// Name is the artist as it will be shown; Merge says it is already in the library.
	Name  string
	Merge bool
	// Kept are images left in the old folder, because the other artist has its own.
	Kept []string
	old  []string
}

// ArtistPlan lists what renaming an artist of one kind would move: everything in its
// folder, with the videos and the files named after them taking the new name. When the new
// name is already an artist, the two are merged. It only reads.
//
// It returns ErrUnknown when the last scan did not find the artist, ErrBusy while a
// download is about to write to a folder involved, and an error when a name is unusable or
// taken.
func (l *Library) ArtistPlan(kind Kind, name, newName string) (ArtistRename, error) {
	plan := ArtistRename{Relocation: Relocation{From: kind, To: kind}}
	dirs := l.artistDirs(kind, name)
	if len(dirs) == 0 {
		return plan, ErrUnknown
	}
	naming := NamingOf(l.media().Naming, kind)
	target, err := sanitise(newName, naming)
	if err != nil {
		return plan, fmt.Errorf("artist: %w", err)
	}
	display := strings.Join(strings.Fields(newName), " ")
	// Another artist with this name takes the files, spelled as it already is.
	for _, folder := range l.Snapshot().Folders {
		if folder.Kind == kind && folder.Name != name && Fold(folder.Name) == Fold(target) {
			target, display, plan.Merge = folder.Dir, folder.Name, true
			break
		}
	}
	plan.Name = norm.NFC.String(target)

	root, err := os.OpenRoot(l.folders[kind])
	if err != nil {
		return plan, fmt.Errorf("open library folder: %w", err)
	}
	defer root.Close()
	items := l.Snapshot().ItemsOf(kind)
	sidecars := sidecarsOf(root, items)
	taken := map[string]bool{}
	add := func(from, to string) error {
		if from == to {
			return nil
		}
		if taken[to] {
			return fmt.Errorf("two files would get the same name: %s", to)
		}
		taken[to] = true
		if err := vacant(root, to); err != nil {
			return err
		}
		plan.Moves = append(plan.Moves, Move{from, to})
		return nil
	}

	for _, dir := range dirs {
		if l.busy != nil && (l.busy(kind, dir) || l.busy(kind, target)) {
			return plan, ErrBusy
		}
		names := map[string]string{}
		for _, item := range items {
			if path.Dir(item.Path) != dir {
				continue
			}
			file := path.Base(item.Path)
			extension := path.Ext(file)
			stem := strings.TrimSuffix(file, extension)
			renamed, err := RelativePath(naming, display, titleAfter(stem, name), 0, strings.TrimPrefix(extension, "."))
			if err != nil {
				return plan, fmt.Errorf("%s: %w", item.Path, err)
			}
			names[file] = path.Base(renamed)
			newStem := strings.TrimSuffix(names[file], path.Ext(names[file]))
			for _, sidecar := range sidecars[item.Path] {
				names[sidecar] = newStem + strings.TrimPrefix(sidecar, stem)
				if len(names[sidecar]) > maxNameBytes {
					return plan, fmt.Errorf("the new name of %s would be too long", sidecar)
				}
			}
		}
		entries, err := fs.ReadDir(root.FS(), dir)
		if err != nil {
			return plan, fmt.Errorf("read the folder %s: %w", dir, err)
		}
		for _, entry := range entries {
			from := path.Join(dir, entry.Name())
			renamed, isNamed := names[entry.Name()]
			if !isNamed {
				renamed = entry.Name()
			}
			to := path.Join(target, renamed)
			if artwork(entry.Name()) && from != to {
				if _, err := root.Lstat(to); err == nil || taken[to] {
					plan.Kept = append(plan.Kept, from)
					continue
				}
			}
			if err := add(from, to); err != nil {
				return plan, err
			}
		}
		if dir != target {
			plan.old = append(plan.old, dir)
		}
	}
	return plan, nil
}

// artwork tells whether a file is the image of an artist folder.
func artwork(name string) bool {
	return slices.Contains([]string{"poster.jpg", "folder.jpg"}, name)
}

// RenameArtist carries out ArtistPlan and returns the artist's new name. Nothing is
// overwritten, and either every file moves or none.
func (l *Library) RenameArtist(kind Kind, name, newName string) (string, error) {
	l.renaming.Lock()
	defer l.renaming.Unlock()
	plan, err := l.ArtistPlan(kind, name, newName)
	if err != nil || len(plan.Moves) == 0 {
		return name, err
	}
	if err := l.relocate(plan.Relocation); err != nil {
		return name, err
	}
	root, err := os.OpenRoot(l.folders[kind])
	if err != nil {
		return name, fmt.Errorf("open library folder: %w", err)
	}
	defer root.Close()
	for _, move := range plan.Moves {
		l.forget(kind, move.From)
	}
	for _, dir := range plan.old {
		// A folder that still holds an image stays.
		if err := root.Remove(dir); err == nil || errors.Is(err, fs.ErrNotExist) {
			l.forget(kind, dir)
		}
	}
	l.refresh()
	return plan.Name, nil
}
