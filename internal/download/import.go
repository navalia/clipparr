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
)

// validate checks that the download is a whole video.
func validate(ctx context.Context, file string, expected time.Duration) error {
	media, err := library.Probe(ctx, filepath.Dir(file), filepath.Base(file))
	if err != nil {
		return &Failure{"invalid", "The downloaded file cannot be read as a video.", err}
	}
	if media.VideoCodec == "" || media.AudioCodec == "" {
		return &Failure{"invalid", "The downloaded file lacks a video or an audio stream.", nil}
	}
	tolerance := max(5*time.Second, expected/50)
	if expected > 0 && (media.Duration < expected-tolerance || media.Duration > expected+tolerance) {
		return &Failure{"invalid", fmt.Sprintf("The downloaded file lasts %s instead of %s.",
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

// place copies source to relative inside folder without ever replacing a file.
//
// The copy has no video extension until it is complete, because other apps scan the library.
// copied is told the size before the final name is given.
func place(ctx context.Context, source, folder, relative, id string, copied func(size int64) error) (err error) {
	target := filepath.Join(folder, relative)
	root, err := os.OpenRoot(folder)
	if err != nil {
		return &Failure{"folder", "Cannot open the library folder " + folder + ".", err}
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
	case !errors.Is(mkdirErr, fs.ErrExist):
		return &Failure{"folder", "Cannot create the artist folder " + filepath.Dir(target) + ". Check its permissions.", mkdirErr}
	}
	if _, statErr := root.Lstat(relative); statErr == nil {
		return targetTaken(target)
	}

	input, err := os.Open(source)
	if err != nil {
		return &Failure{"import", "Cannot read the downloaded file.", err}
	}
	defer input.Close()
	partial := partialName(relative, id)
	output, err := root.OpenFile(partial, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o664)
	if err != nil {
		return &Failure{"folder", "Cannot write in " + filepath.Dir(target) + ". Check its owner and permissions.", err}
	}
	defer root.Remove(partial) // The final name keeps the content.

	size, copyErr := io.Copy(output, contextReader{ctx, input})
	if err := errors.Join(copyErr, output.Sync(), output.Close()); err != nil {
		if errors.Is(err, context.Canceled) {
			return err
		}
		code, message := "import", "Copying to "+target+" failed."
		if errors.Is(err, syscall.ENOSPC) {
			code, message = "disk_full", "The library disk is full. Free some space and retry."
		}
		return &Failure{code, message, err}
	}
	if err := copied(size); err != nil {
		return &Failure{"import", "Cannot record the import.", err}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	// Link fails when the target exists, unlike rename.
	if err := root.Link(partial, relative); errors.Is(err, fs.ErrExist) {
		return targetTaken(target)
	} else if err != nil {
		return &Failure{"import", "Cannot give the file its final name " + target + ".", err}
	}
	return nil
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
