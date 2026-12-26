package library

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"clipparr/internal/settings"
)

// binFolder is the app's own corner of the recycling bin. Cleanup never looks outside it,
// so a bin pointed at a folder with other things in it loses none of them.
const binFolder = "clipparr"

var kindFolders = map[Kind]string{Video: "videos", Concert: "concerts"}

// CheckRecycleBin rejects a recycling bin that cannot be used safely.
func (l *Library) CheckRecycleBin(media settings.Media) error {
	bin := media.RecycleBin
	if bin == "" {
		return nil
	}
	if !filepath.IsAbs(bin) {
		return errors.New("the recycling bin must be a full path, such as /recycle")
	}
	resolved, err := filepath.EvalSymlinks(bin)
	if err != nil {
		return fmt.Errorf("the recycling bin %s cannot be opened; create it first: %w", bin, err)
	}
	if info, err := os.Stat(resolved); err != nil || !info.IsDir() || syscall.Access(resolved, 0x2|0x1) != nil {
		return fmt.Errorf("the recycling bin %s is not a folder the app can write to", bin)
	}
	for _, folder := range l.folders {
		root, err := filepath.EvalSymlinks(folder)
		if err != nil {
			continue
		}
		if inside, err := filepath.Rel(resolved, root); err == nil && filepath.IsLocal(inside) {
			return fmt.Errorf("the recycling bin %s holds the library folder %s", bin, folder)
		}
		// Inside a library, only a hidden folder at its top is left out of the scan.
		if inside, err := filepath.Rel(root, resolved); err == nil && filepath.IsLocal(inside) && !hidden(inside) {
			return fmt.Errorf("inside %s the recycling bin must be a hidden folder, such as %s", folder, filepath.Join(folder, ".recycle"))
		}
	}
	return nil
}

// discard removes a file or folder found inside root, or moves it to the recycling bin.
func (l *Library) discard(root *os.Root, kind Kind, relative string) error {
	bin := l.media().RecycleBin
	if _, err := root.Lstat(relative); errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	if bin == "" {
		return root.RemoveAll(relative)
	}
	if err := l.CheckRecycleBin(l.media()); err != nil {
		return err
	}
	target, err := freeName(filepath.Join(bin, binFolder, kindFolders[kind], relative))
	if err != nil {
		return fmt.Errorf("prepare the recycling bin: %w", err)
	}
	err = os.Rename(filepath.Join(l.folders[kind], relative), target)
	if errors.Is(err, syscall.EXDEV) {
		// Another disk: the original goes only after the whole copy is there.
		if err = copyTree(root, relative, target); err != nil {
			err = errors.Join(err, os.RemoveAll(target))
		} else {
			err = root.RemoveAll(relative)
		}
	}
	if err != nil {
		return fmt.Errorf("move to the recycling bin: %w", err)
	}
	touch(target, time.Now())
	return nil
}

// freeName creates the parent of target and returns a name that nothing has yet.
func freeName(target string) (string, error) {
	if err := os.MkdirAll(filepath.Dir(target), 0o775); err != nil {
		return "", err
	}
	extension := path.Ext(target)
	stem := strings.TrimSuffix(target, extension)
	for number := 2; ; number++ {
		if _, err := os.Lstat(target); errors.Is(err, fs.ErrNotExist) {
			return target, nil
		} else if err != nil {
			return "", err
		}
		target = fmt.Sprintf("%s (%d)%s", stem, number, extension)
	}
}

// copyTree copies a file, a folder or a link out of root. Links are not followed.
func copyTree(root *os.Root, relative, target string) error {
	info, err := root.Lstat(relative)
	if err != nil {
		return err
	}
	switch {
	case info.Mode()&fs.ModeSymlink != 0:
		destination, err := root.Readlink(relative)
		if err != nil {
			return err
		}
		return os.Symlink(destination, target)
	case info.IsDir():
		if err := os.Mkdir(target, info.Mode().Perm()|0o700); err != nil {
			return err
		}
		entries, err := fs.ReadDir(root.FS(), relative)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if err := copyTree(root, path.Join(relative, entry.Name()), filepath.Join(target, entry.Name())); err != nil {
				return err
			}
		}
		return nil
	case !info.Mode().IsRegular():
		return fmt.Errorf("%s is not a file, a folder or a link", relative)
	}
	input, err := root.Open(relative)
	if err != nil {
		return err
	}
	defer input.Close()
	// No video extension until the copy is whole.
	partial := target + ".partial"
	output, err := os.OpenFile(partial, os.O_WRONLY|os.O_CREATE|os.O_EXCL, info.Mode().Perm())
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(output, input)
	if err := errors.Join(copyErr, output.Sync(), output.Close()); err != nil {
		return errors.Join(err, os.Remove(partial))
	}
	return os.Rename(partial, target)
}

// touch dates recycled files with their arrival, which cleanup counts from.
func touch(target string, at time.Time) {
	err := filepath.WalkDir(target, func(name string, entry fs.DirEntry, err error) error {
		if err != nil || !entry.Type().IsRegular() {
			return err
		}
		return os.Chtimes(name, at, at)
	})
	if err != nil {
		slog.Warn("date the recycled files", "path", target, "error", err)
	}
}

// cleanRecycleBin removes what has been in the bin for longer than the chosen days.
func (l *Library) cleanRecycleBin(now time.Time) {
	media := l.media()
	if media.RecycleBin == "" || media.RecycleDays <= 0 {
		return
	}
	root, err := os.OpenRoot(filepath.Join(media.RecycleBin, binFolder))
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	if err != nil {
		slog.Warn("clean the recycling bin", "error", err)
		return
	}
	defer root.Close()
	limit := now.AddDate(0, 0, -media.RecycleDays)
	var folders []string
	err = fs.WalkDir(root.FS(), ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || name == "." {
			return err
		}
		if entry.IsDir() {
			folders = append(folders, name)
			return nil
		}
		info, err := entry.Info()
		if err != nil || !info.ModTime().Before(limit) {
			return err
		}
		return root.Remove(name)
	})
	if err != nil {
		slog.Warn("clean the recycling bin", "error", err)
	}
	// Deepest first; a folder that still holds something stays.
	for _, folder := range slices.Backward(folders) {
		_ = root.Remove(folder)
	}
}
