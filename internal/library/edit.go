package library

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"golang.org/x/text/unicode/norm"
)

// Relocation is the files an edit moves, from one library folder to another or within one.
type Relocation struct {
	From, To Kind
	// Moves hold paths relative to the folders of From and To. None means nothing changes.
	Moves []Move
}

// EditPlan lists what giving a video another kind, artist or title would move: the video,
// named after the file format of its kind, and the files named after it. It only reads.
//
// It returns ErrUnknown when the last scan did not find the video, ErrBusy while a download
// is about to write to either folder, and an error when a new name is unusable or taken.
func (l *Library) EditPlan(kind Kind, relative string, to Kind, artist, title string) (Relocation, error) {
	plan := Relocation{From: kind, To: to}
	item, known := l.item(kind, relative)
	if !known {
		return plan, ErrUnknown
	}
	root, err := os.OpenRoot(l.folders[kind])
	if err != nil {
		return plan, fmt.Errorf("open library folder: %w", err)
	}
	defer root.Close()

	dir, name := path.Split(item.Path)
	extension := path.Ext(name)
	stem := strings.TrimSuffix(name, extension)
	named, err := RelativePath(NamingOf(l.media().Naming, to), artist, title, 0, strings.TrimPrefix(extension, "."))
	if err != nil {
		return plan, err
	}
	safeArtist, newName := path.Split(named)
	newDir := l.folderFor(to, path.Clean(safeArtist))
	// Names written by macOS differ only in how accents are encoded.
	if to == kind && newDir+"/" == dir && norm.NFC.String(newName) == norm.NFC.String(name) {
		return plan, nil
	}
	if l.busy != nil && (l.busy(kind, path.Clean(dir)) || l.busy(to, newDir)) {
		return plan, ErrBusy
	}

	newStem := strings.TrimSuffix(newName, path.Ext(newName))
	plan.Moves = []Move{{item.Path, path.Join(newDir, newName)}}
	for _, sidecar := range sidecarsOf(root, l.Snapshot().ItemsOf(kind))[item.Path] {
		target := newStem + strings.TrimPrefix(sidecar, stem)
		if len(target) > maxNameBytes {
			return plan, fmt.Errorf("the new name of %s would be too long", sidecar)
		}
		plan.Moves = append(plan.Moves, Move{dir + sidecar, path.Join(newDir, target)})
	}
	destination, err := os.OpenRoot(l.folders[to])
	if err != nil {
		return plan, fmt.Errorf("open library folder: %w", err)
	}
	defer destination.Close()
	for _, move := range plan.Moves {
		if to == kind && move.From == move.To {
			continue
		}
		if err := vacant(destination, move.To); err != nil {
			return plan, err
		}
	}
	// A sidecar can keep its name, for example when only the extension's case differs.
	plan.Moves = slices.DeleteFunc(plan.Moves, func(move Move) bool { return to == kind && move.From == move.To })
	return plan, nil
}

// EditFile carries out EditPlan. Nothing is overwritten, and either every file moves or none.
func (l *Library) EditFile(kind Kind, relative string, to Kind, artist, title string) error {
	l.renaming.Lock()
	defer l.renaming.Unlock()
	plan, err := l.EditPlan(kind, relative, to, artist, title)
	if err != nil || len(plan.Moves) == 0 {
		return err
	}
	if err := l.relocate(plan); err != nil {
		return err
	}
	root, err := os.OpenRoot(l.folders[kind])
	if err != nil {
		return fmt.Errorf("open library folder: %w", err)
	}
	defer root.Close()
	l.forget(kind, relative)
	l.removeIfEmpty(root, kind, path.Dir(relative))
	l.refresh()
	return nil
}

// folderFor returns the folder of an artist: the one on disk with this name, ignoring case
// and accents when none matches exactly, or name itself for a new artist.
func (l *Library) folderFor(kind Kind, name string) string {
	found := ""
	for _, folder := range l.Snapshot().Folders {
		switch {
		case folder.Kind != kind:
		case folder.Name == norm.NFC.String(name):
			return folder.Dir
		case found == "" && Fold(folder.Name) == Fold(name):
			found = folder.Dir
		}
	}
	if found != "" {
		return found
	}
	return name
}

// vacant returns an error when something already has this name.
func vacant(root *os.Root, name string) error {
	_, err := root.Lstat(name)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil
	case err != nil:
		return fmt.Errorf("check %s: %w", name, err)
	}
	return fmt.Errorf("%s already exists; choose another name", name)
}

// relocate moves every file of a plan, or none.
func (l *Library) relocate(plan Relocation) error {
	from, err := os.OpenRoot(l.folders[plan.From])
	if err != nil {
		return fmt.Errorf("open library folder: %w", err)
	}
	defer from.Close()
	to, err := os.OpenRoot(l.folders[plan.To])
	if err != nil {
		return fmt.Errorf("open library folder: %w", err)
	}
	defer to.Close()

	var created []string
	for index, move := range plan.Moves {
		dir := path.Dir(move.To)
		if _, err := to.Lstat(dir); errors.Is(err, fs.ErrNotExist) {
			created = append(created, dir)
		}
		err := carry(from, to, move)
		if err == nil {
			continue
		}
		for _, done := range slices.Backward(plan.Moves[:index]) {
			if back := carry(to, from, Move{done.To, done.From}); back != nil {
				err = errors.Join(err, fmt.Errorf("%s stays at its new place: %w", done.To, back))
			}
		}
		for _, dir := range created {
			_ = to.Remove(dir) // Fails, and keeps it, when it holds anything.
		}
		return fmt.Errorf("move %s: %w; check the permissions of the library folders", move.From, err)
	}
	for _, move := range plan.Moves {
		slog.Info("moved a file", "from", plan.From, "path", move.From, "to", plan.To, "target", move.To)
	}
	return nil
}

// carry moves one file or folder without replacing anything. The library folders can be
// separate mounts: then the original goes only after the whole copy is there.
func carry(from, to *os.Root, move Move) error {
	if err := to.MkdirAll(path.Dir(move.To), 0o775); err != nil {
		return err
	}
	if err := vacant(to, move.To); err != nil {
		return err
	}
	source := filepath.Join(from.Name(), move.From)
	target := filepath.Join(to.Name(), move.To)
	err := os.Rename(source, target)
	if !errors.Is(err, syscall.EXDEV) {
		return err
	}
	info, err := from.Lstat(move.From)
	if err != nil {
		return err
	}
	if err := copyTree(from, move.From, target); err != nil {
		return errors.Join(err, os.RemoveAll(target))
	}
	if info.Mode().IsRegular() {
		if err := os.Chtimes(target, info.ModTime(), info.ModTime()); err != nil {
			slog.Warn("keep the date of a moved file", "path", target, "error", err)
		}
	}
	if err := from.RemoveAll(move.From); err != nil {
		return errors.Join(err, os.RemoveAll(target))
	}
	return nil
}

// refresh lists the folders again at once, so the next page shows what was just moved.
func (l *Library) refresh() {
	items, folders, problems := l.listAll(l.Snapshot())
	l.publish(Snapshot{Items: items, Folders: folders, Problems: problems, Scanning: true})
	l.Rescan()
}
