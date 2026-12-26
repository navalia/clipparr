package download

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"syscall"
	"time"

	"clipparr/internal/library"
	"clipparr/internal/settings"
)

// validate checks that the download is a whole video.
func validate(ctx context.Context, file string, expected time.Duration) error {
	media, err := library.Probe(ctx, filepath.Dir(file), filepath.Base(file))
	if err != nil {
		return &Failure{"invalid", "The downloaded file cannot be read as a video. Retry, or update yt-dlp under System → Status.", err}
	}
	if media.VideoCodec == "" || media.AudioCodec == "" {
		return &Failure{"invalid", "The downloaded file lacks a video or an audio stream. Retry, or choose another quality.", nil}
	}
	tolerance := max(5*time.Second, expected/50)
	if expected > 0 && (media.Duration < expected-tolerance || media.Duration > expected+tolerance) {
		return &Failure{"invalid", fmt.Sprintf("The downloaded file lasts %s instead of %s. Retry the download.",
			library.FormatDuration(media.Duration), library.FormatDuration(expected)), nil}
	}
	return nil
}

// checkSpace fails when folder's disk has less than needed bytes free.
func checkSpace(folder string, needed uint64) error {
	var disk syscall.Statfs_t
	if err := syscall.Statfs(folder, &disk); err != nil {
		return &Failure{"folder", fmt.Sprintf("Cannot check the free space of %s. Check that the folder exists.", folder), err}
	}
	if free := disk.Bavail * uint64(disk.Bsize); free < needed {
		return &Failure{"disk_full", fmt.Sprintf("Only %d MiB are free on the disk of %s; %d MiB are required.",
			free>>20, folder, needed>>20), nil}
	}
	return nil
}

func partialName(relative, id string) string {
	return path.Join(path.Dir(relative), "."+id+".partial")
}

func targetTaken(target string) *Failure {
	return &Failure{"target_exists", fmt.Sprintf("A file already exists at %s and is never overwritten. Change the title.", target), nil}
}

// attributes are what a new file is given besides its content.
type attributes struct {
	set                  bool
	folderMode, fileMode os.FileMode
	group                int // -1 leaves it.
	date                 time.Time
}

func attributesFor(media settings.Media, uploaded string) (attributes, error) {
	group, err := media.GroupID()
	if err != nil {
		return attributes{}, err
	}
	found := attributes{group: group}
	found.folderMode, found.fileMode, found.set = media.Modes()
	if date, err := time.Parse("20060102", uploaded); err == nil && media.FileDate == "upload" {
		found.date = date.Add(12 * time.Hour) // Noon UTC is the same day nearly everywhere.
	}
	return found, nil
}

// apply gives name, inside root, its permissions, group and date.
func (a attributes) apply(root *os.Root, name string, mode os.FileMode, dated bool) error {
	if a.set {
		if err := root.Chmod(name, mode); err != nil {
			return err
		}
		if a.group >= 0 {
			if err := root.Chown(name, -1, a.group); err != nil {
				return err
			}
		}
	}
	if dated && !a.date.IsZero() {
		return root.Chtimes(name, a.date, a.date)
	}
	return nil
}

// place moves source to relative inside folder without ever replacing a file.
//
// The file has no video extension until it is complete, because other apps scan the library.
// copied is told the size before the final name is given.
func place(ctx context.Context, source, folder, relative, id string, given attributes, copied func(size int64) error) (err error) {
	target := filepath.Join(folder, relative)
	root, err := os.OpenRoot(folder)
	if err != nil {
		return &Failure{"folder", "Cannot open the library folder " + folder + ". Check that it exists and is mounted.", err}
	}
	defer root.Close()

	directory := path.Dir(relative)
	switch mkdirErr := root.Mkdir(directory, 0o775); {
	case mkdirErr == nil:
		defer func() {
			if err != nil {
				_ = root.Remove(directory) // Ours and empty; anything inside keeps it.
			}
		}()
		// Only a folder made here is changed; existing ones are left as they are.
		if err := given.apply(root, directory, given.folderMode, false); err != nil {
			return &Failure{"permissions", "Cannot set the permissions of " + filepath.Dir(target) + ". Check Settings.", err}
		}
	case !errors.Is(mkdirErr, fs.ErrExist):
		return &Failure{"folder", "Cannot create the artist folder " + filepath.Dir(target) + ". Check its permissions.", mkdirErr}
	}
	if _, statErr := root.Lstat(relative); statErr == nil {
		return targetTaken(target)
	}

	info, err := os.Stat(source)
	if err != nil {
		return &Failure{"import", "Cannot read the downloaded file. Retry the download.", err}
	}
	// A leftover of this job would be overwritten by the move; it is only ours.
	partial := partialName(relative, id)
	defer root.Remove(partial) // The final name keeps the content.
	if err := transfer(ctx, source, root, folder, partial); err != nil {
		if errors.Is(err, context.Canceled) {
			return err
		}
		code, message := "import", "Moving the file to "+target+" failed. Check the permissions of the library folder."
		if errors.Is(err, syscall.ENOSPC) {
			code, message = "disk_full", "The library disk is full. Free some space and retry."
		}
		return &Failure{code, message, err}
	}
	size := info.Size()
	if err := given.apply(root, partial, given.fileMode, true); err != nil {
		return &Failure{"permissions", "Cannot set the permissions or date of " + target + ". Check Settings.", err}
	}
	if err := copied(size); err != nil {
		return &Failure{"import", "Cannot record the import. Check that the config folder is writable.", err}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	// Link fails when the target exists, unlike rename.
	if err := root.Link(partial, relative); errors.Is(err, fs.ErrExist) {
		return targetTaken(target)
	} else if err != nil {
		return &Failure{"import", "Cannot give the file its final name " + target + ". Check the permissions of the library folder.", err}
	}
	return nil
}

// rename is replaced by tests to stand for two different disks.
var rename = os.Rename

// transfer moves source to partial inside root. Across disks, or across two mounts of
// one disk, the system cannot move a file: it is copied and the original removed.
func transfer(ctx context.Context, source string, root *os.Root, folder, partial string) error {
	// root refuses a folder that leads outside the library, which a plain rename would follow.
	if _, err := root.Stat(path.Dir(partial)); err != nil {
		return err
	}
	switch err := rename(source, filepath.Join(folder, partial)); {
	case err == nil:
		// The same owner, mode and date as a new file.
		now := time.Now()
		return errors.Join(root.Chmod(partial, 0o664), root.Chtimes(partial, now, now))
	case !errors.Is(err, syscall.EXDEV):
		return err
	}

	input, err := os.Open(source)
	if err != nil {
		return err
	}
	defer input.Close()
	output, err := root.OpenFile(partial, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o664)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(output, contextReader{ctx, input})
	if err := errors.Join(copyErr, output.Sync(), output.Close()); err != nil {
		return err
	}
	return os.Remove(source)
}

type contextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (c contextReader) Read(buffer []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.reader.Read(buffer)
}
