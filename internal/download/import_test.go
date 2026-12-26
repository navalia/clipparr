package download

import (
	"context"
	"os"
	"path/filepath"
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
