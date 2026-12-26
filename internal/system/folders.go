package system

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"syscall"
)

// access(2) modes: entering and writing a folder.
const writeAndEnter = 0x2 | 0x1

// Folders returns a check that describes every folder the app cannot write to, with
// what to do about it. Nothing is written to find out.
func Folders(paths ...string) func() []string {
	return func() []string {
		var problems []string
		for _, path := range paths {
			if problem := folderProblem(path); problem != "" {
				problems = append(problems, problem)
			}
		}
		return problems
	}
}

func folderProblem(path string) string {
	info, err := os.Stat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return fmt.Sprintf("%s does not exist. Create the folder on the host and mount it there.", path)
	case err != nil:
		return fmt.Sprintf("%s cannot be opened by user %d:%d: %v.", path, os.Getuid(), os.Getgid(), err)
	case !info.IsDir():
		return fmt.Sprintf("%s is a file, not a folder. Mount a folder there.", path)
	}
	switch err := syscall.Access(path, writeAndEnter); {
	case err == nil:
		return ""
	case errors.Is(err, syscall.EROFS):
		return fmt.Sprintf("%s is mounted read-only. Remove \":ro\" from its volume.", path)
	default:
		return fmt.Sprintf("%s is not writable by user %d:%d. On the host run: sudo chown -R %d:%d <folder mounted at %s>",
			path, os.Getuid(), os.Getgid(), os.Getuid(), os.Getgid(), path)
	}
}
