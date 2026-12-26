package library

import (
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"strings"

	"golang.org/x/text/unicode/norm"
)

var videoExtensions = map[string]bool{".mp4": true, ".mkv": true, ".webm": true}

// list reads {Artist}/{file} under a root folder. It only ever reads.
//
// Symlinks that leave the root are skipped. It returns an error when the root cannot be read.
func list(kind Kind, folder string) ([]Item, []ArtistFolder, error) {
	root, err := os.OpenRoot(folder)
	if err != nil {
		return nil, nil, fmt.Errorf("open library folder: %w", err)
	}
	defer root.Close()

	artists, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return nil, nil, fmt.Errorf("read library folder %s: %w", folder, err)
	}
	var items []Item
	var folders []ArtistFolder
	for _, artist := range artists {
		if hidden(artist.Name()) {
			continue
		}
		if info, err := root.Stat(artist.Name()); err != nil || !info.IsDir() {
			if err != nil {
				slog.Warn("skip library entry", "folder", folder, "name", artist.Name(), "error", err)
			}
			continue
		}
		folders = append(folders, ArtistFolder{Kind: kind, Name: norm.NFC.String(artist.Name()), Dir: artist.Name()})
		files, err := fs.ReadDir(root.FS(), artist.Name())
		if err != nil {
			slog.Warn("skip artist folder", "folder", folder, "name", artist.Name(), "error", err)
			continue
		}
		for _, file := range files {
			name := file.Name()
			extension := path.Ext(name)
			if hidden(name) || !videoExtensions[strings.ToLower(extension)] {
				continue
			}
			relative := path.Join(artist.Name(), name)
			info, err := root.Stat(relative)
			if err != nil || !info.Mode().IsRegular() {
				slog.Warn("skip library file", "folder", folder, "path", relative, "error", err)
				continue
			}
			items = append(items, Item{
				Kind:    kind,
				Artist:  norm.NFC.String(artist.Name()),
				Title:   titleFromName(norm.NFC.String(strings.TrimSuffix(name, extension))),
				Path:    relative,
				Size:    info.Size(),
				ModTime: info.ModTime(),
			})
		}
	}
	return items, folders, nil
}

func hidden(name string) bool {
	return strings.HasPrefix(name, ".")
}
