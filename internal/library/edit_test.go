package library

import (
	"context"
	"path/filepath"
	"testing"
)

func TestEditFile(t *testing.T) {
	videos := t.TempDir()
	for _, name := range []string{"Muse/Muse ~ Uprsing.mp4", "Muse/Muse ~ Uprsing.nfo", "Air/Air ~ Kelly.mp4"} {
		write(t, filepath.Join(videos, filepath.FromSlash(name)), []byte("x"))
	}
	library := New(videos, t.TempDir(), t.TempDir())
	library.scan(context.Background())

	if _, err := library.EditPlan(Video, "Muse/Muse ~ Uprsing.mp4", Video, "Air", "Kelly"); err == nil {
		t.Error("a taken name was accepted")
	}
	if err := library.EditFile(Video, "Muse/Muse ~ Uprsing.mp4", Video, "air", "Uprising"); err != nil {
		t.Fatal(err)
	}
	if !exists(videos, "Air", "air ~ Uprising.mp4") || !exists(videos, "Air", "air ~ Uprising.nfo") {
		t.Error("the video and its sidecar should be in the existing artist folder")
	}
	if _, known := library.item(Video, "Air/air ~ Uprising.mp4"); !known {
		t.Error("the moved video is not listed")
	}
}

func TestRenameArtist(t *testing.T) {
	videos := t.TempDir()
	for _, name := range []string{
		"Muze/Muze ~ One.mp4", "Muze/poster.jpg", "Muse/Muse ~ Two.mp4", "Muse/poster.jpg",
	} {
		write(t, filepath.Join(videos, filepath.FromSlash(name)), []byte("x"))
	}
	library := New(videos, t.TempDir(), t.TempDir())
	library.scan(context.Background())

	name, err := library.RenameArtist(Video, "Muze", "muse")
	if err != nil || name != "Muse" {
		t.Fatalf("merge: %q, %v", name, err)
	}
	if !exists(videos, "Muse", "Muse ~ One.mp4") || !exists(videos, "Muze", "poster.jpg") {
		t.Error("the video should move and the second poster stay")
	}

	if _, err := library.RenameArtist(Video, "Muse", "MUSE"); err != nil {
		t.Fatal(err)
	}
	if !exists(videos, "MUSE", "MUSE ~ Two.mp4") || exists(videos, "Muse") {
		t.Error("the folder and its files should take the new spelling")
	}
}
