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
)

var (
	// ErrUnknown reports a file or artist that the last scan did not find.
	ErrUnknown = errors.New("this is no longer in the library; rescan and try again")
	// ErrBusy reports an artist that a download is about to write to.
	ErrBusy = errors.New("a download for this artist is queued or running; wait for it or cancel it")
)

// ArtistFolder is an artist folder on disk.
type ArtistFolder struct {
	Kind Kind
	// Name is the artist as shown; Dir is the folder's name exactly as on disk.
	Name string
	Dir  string
}

// Guard sets how to tell that a download is about to write into an artist folder.
func (l *Library) Guard(busy func(kind Kind, dir string) bool) {
	l.busy = busy
}

// item finds a scanned file, so a request can only name files the app has listed.
func (l *Library) item(kind Kind, relative string) (Item, bool) {
	for _, item := range l.Snapshot().Items {
		if item.Kind == kind && item.Path == relative {
			return item, true
		}
	}
	return Item{}, false
}

// artistDirs returns the folders shown as one artist, as named on disk.
func (l *Library) artistDirs(kind Kind, name string) []string {
	var dirs []string
	for _, folder := range l.Snapshot().Folders {
		if folder.Kind == kind && folder.Name == name {
			dirs = append(dirs, folder.Dir)
		}
	}
	return dirs
}

// DeleteFile removes one video, to the recycling bin when there is one. Its artist folder
// stays, unless empty folders are to be deleted.
//
// It returns ErrUnknown when the last scan did not find the file.
func (l *Library) DeleteFile(kind Kind, relative string) error {
	if _, known := l.item(kind, relative); !known {
		return ErrUnknown
	}
	root, err := os.OpenRoot(l.folders[kind])
	if err != nil {
		return fmt.Errorf("open library folder: %w", err)
	}
	defer root.Close()
	if info, err := root.Lstat(relative); err == nil && info.IsDir() {
		return fmt.Errorf("%s is a folder, not a video", relative)
	}
	if err := l.discard(root, kind, relative); err != nil {
		return fmt.Errorf("delete %s: %w", relative, err)
	}
	slog.Info("deleted a file", "kind", kind, "path", relative)
	l.forget(kind, relative)
	l.removeIfEmpty(root, kind, path.Dir(relative))
	return nil
}

func (l *Library) removeIfEmpty(root *os.Root, kind Kind, dir string) {
	if !l.media().DeleteEmptyFolders || dir == "." || (l.busy != nil && l.busy(kind, dir)) {
		return
	}
	// A link would be removed even when its target is full.
	if info, err := root.Lstat(dir); err != nil || !info.IsDir() {
		return
	}
	// Removing a folder that holds anything fails, which keeps it.
	if err := root.Remove(dir); err == nil {
		l.forget(kind, dir)
	}
}

// DeleteArtist removes an artist's folder of one kind, with everything inside, to the
// recycling bin when there is one.
//
// It returns ErrUnknown when the last scan did not find the artist, and ErrBusy while a
// download is about to write there.
func (l *Library) DeleteArtist(kind Kind, name string) error {
	dirs := l.artistDirs(kind, name)
	if len(dirs) == 0 {
		return ErrUnknown
	}
	for _, dir := range dirs {
		if l.busy != nil && l.busy(kind, dir) {
			return ErrBusy
		}
	}
	root, err := os.OpenRoot(l.folders[kind])
	if err != nil {
		return fmt.Errorf("open library folder: %w", err)
	}
	defer root.Close()
	for _, dir := range dirs {
		// An empty or nested name would reach more than one artist.
		if dir == "" || hidden(dir) || strings.Contains(dir, "/") {
			return fmt.Errorf("%q is not an artist folder", dir)
		}
		if err := l.discard(root, kind, dir); err != nil {
			return fmt.Errorf("delete the folder %s: %w", dir, err)
		}
		slog.Info("deleted an artist folder", "kind", kind, "folder", dir)
		l.forget(kind, dir)
	}
	return nil
}

// walk lists what is under a folder. A link is listed and not followed, as removal does.
func walk(root *os.Root, folder string) ([]string, error) {
	info, err := root.Lstat(folder)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", folder, err)
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		return []string{folder + " (a link: only the link is removed)"}, nil
	}
	var found []string
	err = fs.WalkDir(root.FS(), folder, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			path += "/"
		}
		found = append(found, path)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", folder, err)
	}
	return found, nil
}

// forget drops a removed file or folder at once. A scan already running may still
// publish it, so it is remembered until it appears on disk again.
func (l *Library) forget(kind Kind, relative string) {
	l.mutex.Lock()
	if l.gone == nil {
		l.gone = map[removal]bool{}
	}
	l.gone[removal{kind, relative}] = true
	l.snapshot = l.withoutGone(l.snapshot)
	l.mutex.Unlock()
	l.Rescan()
}

type removal struct {
	kind Kind
	path string
}

// withoutGone is called with the mutex held.
func (l *Library) withoutGone(snapshot Snapshot) Snapshot {
	for gone := range l.gone {
		root, err := os.OpenRoot(l.folders[gone.kind])
		if err != nil {
			continue
		}
		_, err = root.Lstat(gone.path)
		root.Close()
		if !errors.Is(err, fs.ErrNotExist) {
			delete(l.gone, gone) // Written again, for example by a new download.
			continue
		}
		inside := func(path string) bool { return path == gone.path || strings.HasPrefix(path, gone.path+"/") }
		snapshot.Items = slices.DeleteFunc(slices.Clone(snapshot.Items), func(item Item) bool {
			return item.Kind == gone.kind && inside(item.Path)
		})
		snapshot.Folders = slices.DeleteFunc(slices.Clone(snapshot.Folders), func(folder ArtistFolder) bool {
			return folder.Kind == gone.kind && inside(folder.Dir)
		})
	}
	return snapshot
}
