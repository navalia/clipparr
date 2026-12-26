package library

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"clipparr/internal/settings"
)

func exists(path ...string) bool {
	_, err := os.Lstat(filepath.Join(path...))
	return err == nil
}

func TestRecycleBin(t *testing.T) {
	videos, concerts, bin := t.TempDir(), t.TempDir(), t.TempDir()
	write(t, filepath.Join(videos, "A", "A - One.mp4"), []byte("one"))
	write(t, filepath.Join(videos, "B", "B - Two.mp4"), []byte("two"))
	write(t, filepath.Join(videos, "B", "poster.jpg"), []byte("x"))
	// Something of the user's own in the bin must survive every cleanup.
	write(t, filepath.Join(bin, "mine.txt"), []byte("x"))
	old := time.Now().AddDate(-1, 0, 0)
	if err := os.Chtimes(filepath.Join(bin, "mine.txt"), old, old); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(filepath.Join(videos, "A", "A - One.mp4"), old, old); err != nil {
		t.Fatal(err)
	}
	media := settings.DefaultMedia()
	media.RecycleBin, media.RecycleDays, media.DeleteEmptyFolders = bin, 7, true
	library := New(videos, concerts, t.TempDir())
	library.Configure(func() settings.Media { return media })
	library.scan(context.Background())

	if err := library.DeleteFile(Video, "A/A - One.mp4"); err != nil {
		t.Fatal(err)
	}
	if exists(videos, "A") || !exists(bin, "clipparr", "videos", "A", "A - One.mp4") {
		t.Fatal("the file should be in the bin and its empty folder gone")
	}
	if err := library.DeleteArtist(Video, "B"); err != nil {
		t.Fatal(err)
	}
	if exists(videos, "B") || !exists(bin, "clipparr", "videos", "B", "poster.jpg") {
		t.Fatal("the artist folder should be in the bin")
	}

	// Cleanup counts from arrival, not from the file's own date.
	library.cleanRecycleBin(time.Now())
	if !exists(bin, "clipparr", "videos", "A", "A - One.mp4") {
		t.Fatal("a file recycled just now was removed")
	}
	library.cleanRecycleBin(time.Now().AddDate(0, 0, 8))
	if exists(bin, "clipparr", "videos") || !exists(bin, "mine.txt") {
		t.Fatal("cleanup should empty its own folder only")
	}
}

func TestCheckRecycleBin(t *testing.T) {
	videos, concerts := t.TempDir(), t.TempDir()
	library := New(videos, concerts, t.TempDir())
	for _, folder := range []string{".recycle", "Artist/.recycle", "visible"} {
		if err := os.MkdirAll(filepath.Join(videos, folder), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for path, good := range map[string]bool{
		"": true, t.TempDir(): true, filepath.Join(videos, ".recycle"): true,
		"relative": false, "/does/not/exist": false, videos: false, filepath.Dir(videos): false,
		filepath.Join(videos, "visible"): false, filepath.Join(videos, "Artist", ".recycle"): false,
	} {
		media := settings.DefaultMedia()
		media.RecycleBin = path
		if err := library.CheckRecycleBin(media); (err == nil) != good {
			t.Errorf("%q: %v", path, err)
		}
	}
}

func TestCopyTree(t *testing.T) {
	source, target := t.TempDir(), filepath.Join(t.TempDir(), "copy")
	write(t, filepath.Join(source, "A", "A - B.mp4"), []byte("content"))
	if err := os.Symlink("/etc", filepath.Join(source, "A", "link")); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(source)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err := copyTree(root, "A", target); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(filepath.Join(target, "A - B.mp4"))
	link, linkErr := os.Readlink(filepath.Join(target, "link"))
	if err != nil || string(content) != "content" || linkErr != nil || link != "/etc" {
		t.Errorf("copy: %q %v, link %q %v", content, err, link, linkErr)
	}
}
