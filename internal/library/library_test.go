package library

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func write(t *testing.T, path string, content []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatal(err)
	}
}

func clip(t *testing.T) []byte {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg is not installed")
	}
	target := filepath.Join(t.TempDir(), "clip.mp4")
	output, err := exec.Command("ffmpeg", "-v", "error",
		"-f", "lavfi", "-i", "testsrc=size=320x180:duration=1",
		"-f", "lavfi", "-i", "sine=duration=1",
		"-c:v", "mpeg4", "-c:a", "aac", "-shortest", target).CombinedOutput()
	if err != nil {
		t.Fatalf("generate clip: %v: %s", err, output)
	}
	content, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	return content
}

// state describes every entry of a tree, to show that nothing in it changed.
func state(t *testing.T, root string) string {
	t.Helper()
	var description string
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		description += fmt.Sprintln(path, info.Mode(), info.Size(), info.ModTime().UnixNano())
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return description
}

func TestScanReadsWithoutWriting(t *testing.T) {
	videos, concerts, cache := t.TempDir(), t.TempDir(), t.TempDir()
	content := clip(t)
	write(t, filepath.Join(videos, "Linkin Park", "Linkin Park - Numb ⧸ Encore.mp4"), content)
	write(t, filepath.Join(videos, "Linkin Park", ".hidden.mp4"), content)
	write(t, filepath.Join(videos, "Linkin Park", "notes.txt"), content)
	write(t, filepath.Join(videos, ".trash", "x.mp4"), content)
	write(t, filepath.Join(concerts, "Lenora", "Lenora - LENOLIVE - Arena 2008.mp4"), content)
	outside := filepath.Join(t.TempDir(), "secret.mp4")
	write(t, outside, content)
	if err := os.Symlink(outside, filepath.Join(videos, "Linkin Park", "escape.mp4")); err != nil {
		t.Fatal(err)
	}
	before := state(t, videos) + state(t, concerts)

	library := New(videos, concerts, cache)
	library.scan(context.Background())
	snapshot := library.Snapshot()

	if after := state(t, videos) + state(t, concerts); after != before {
		t.Errorf("the scan changed the library:\n%s\n%s", before, after)
	}
	if len(snapshot.Items) != 2 || len(snapshot.Problems) != 0 || snapshot.Scanning {
		t.Fatalf("unexpected snapshot: %+v", snapshot)
	}
	video := snapshot.ItemsOf(Video)[0]
	if video.Artist != "Linkin Park" || video.Title != "Numb ⧸ Encore" {
		t.Errorf("got %q - %q", video.Artist, video.Title)
	}
	if video.Media.Height != 180 || video.Media.AudioCodec != "aac" || video.Media.Duration <= 0 {
		t.Errorf("unexpected media: %+v", video.Media)
	}
	if _, err := os.Stat(framePath(cache, video)); err != nil {
		t.Errorf("no cached frame: %v", err)
	}
}

func TestMissingAndEmptiedRoots(t *testing.T) {
	videos := t.TempDir()
	file := filepath.Join(videos, "A", "A - B.mp4")
	write(t, file, []byte("not a video"))
	library := New(videos, filepath.Join(videos, "missing"), t.TempDir())

	library.scan(context.Background())
	first := library.Snapshot()
	if len(first.Items) != 1 || first.Problems[Concert] == "" || first.Problems[Video] != "" {
		t.Fatalf("unexpected snapshot: %+v", first)
	}

	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	library.scan(context.Background())
	second := library.Snapshot()
	if len(second.Items) != 1 || second.Problems[Video] == "" {
		t.Errorf("an emptied root should keep its list and report it: %+v", second)
	}
}
