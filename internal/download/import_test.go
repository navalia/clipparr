package download

import (
	"context"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"clipparr/internal/settings"
)

func TestPlaceWithPermissionsAndDate(t *testing.T) {
	source := filepath.Join(t.TempDir(), "file.mp4")
	if err := os.WriteFile(source, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	media := settings.DefaultMedia()
	media.SetPermissions, media.FolderMode, media.FileDate = true, "750", "upload"
	given, err := attributesFor(media, "20070305")
	if err != nil {
		t.Fatal(err)
	}
	library := t.TempDir()
	if err := place(context.Background(), source, library, "A/A - B.mp4", "id", given, func(int64) error { return nil }); err != nil {
		t.Fatal(err)
	}
	folder, err := os.Stat(filepath.Join(library, "A"))
	if err != nil {
		t.Fatal(err)
	}
	file, err := os.Stat(filepath.Join(library, "A", "A - B.mp4"))
	if err != nil {
		t.Fatal(err)
	}
	if folder.Mode().Perm() != 0o750 || file.Mode().Perm() != 0o640 {
		t.Errorf("modes: %v %v", folder.Mode(), file.Mode())
	}
	if got := file.ModTime().UTC().Format("2006-01-02 15:04"); got != "2007-03-05 12:00" {
		t.Errorf("date: %s", got)
	}
}

func TestPlaceMovesAlsoAcrossDisks(t *testing.T) {
	defer func() { rename = os.Rename }()
	for name, move := range map[string]func(string, string) error{
		"same disk":  os.Rename,
		"other disk": func(string, string) error { return &os.LinkError{Op: "rename", Err: syscall.EXDEV} },
	} {
		rename = move
		source, library := filepath.Join(t.TempDir(), "file.mp4"), t.TempDir()
		if err := os.WriteFile(source, []byte("content"), 0o600); err != nil {
			t.Fatal(err)
		}
		given := attributes{group: -1}
		if err := place(context.Background(), source, library, "A/A - B.mp4", "id", given, func(int64) error { return nil }); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if content, err := os.ReadFile(filepath.Join(library, "A", "A - B.mp4")); err != nil || string(content) != "content" {
			t.Errorf("%s: %q %v", name, content, err)
		}
		if _, err := os.Stat(source); !os.IsNotExist(err) {
			t.Errorf("%s: the download was left behind", name)
		}
		if entries, err := os.ReadDir(filepath.Join(library, "A")); err != nil || len(entries) != 1 {
			t.Errorf("%s: leftovers %v %v", name, entries, err)
		}
	}
}
