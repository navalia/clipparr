package library

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestDelete(t *testing.T) {
	videos, concerts, outside := t.TempDir(), t.TempDir(), t.TempDir()
	for _, path := range []string{
		filepath.Join(videos, "A", "A - One.mp4"), filepath.Join(videos, "A", "poster.jpg"),
		filepath.Join(videos, "B", "B - Two.mp4"), filepath.Join(concerts, "A", "A - Live.mp4"),
		filepath.Join(outside, "keep.mp4"),
	} {
		write(t, path, []byte("x"))
	}
	if err := os.Symlink(outside, filepath.Join(videos, "B", "link")); err != nil {
		t.Fatal(err)
	}
	library := New(videos, concerts, t.TempDir())
	library.scan(context.Background())
	stale := library.Snapshot()
	exists := func(path ...string) bool {
		_, err := os.Lstat(filepath.Join(path...))
		return err == nil
	}

	for _, path := range []string{"../x", "A/poster.jpg", "A", ""} {
		if err := library.DeleteFile(Video, path); !errors.Is(err, ErrUnknown) {
			t.Errorf("DeleteFile(%q): %v", path, err)
		}
	}
	for _, name := range []string{"..", "", ".", "Nobody"} {
		if err := library.DeleteArtist(Video, name); !errors.Is(err, ErrUnknown) {
			t.Errorf("DeleteArtist(%q): %v", name, err)
		}
	}

	if err := library.DeleteFile(Video, "A/A - One.mp4"); err != nil {
		t.Fatal(err)
	}
	if exists(videos, "A", "A - One.mp4") || !exists(videos, "A", "poster.jpg") {
		t.Error("only the video file should be gone")
	}
	// A scan that started earlier publishes the old list: the file must not come back.
	library.publish(stale)
	if _, known := library.item(Video, "A/A - One.mp4"); known {
		t.Error("a deleted file came back")
	}
	if len(library.artistDirs(Video, "A")) != 1 {
		t.Error("the artist left without videos should stay")
	}

	library.Guard(func(Kind, string) bool { return true })
	if err := library.DeleteArtist(Video, "B"); !errors.Is(err, ErrBusy) {
		t.Errorf("busy artist: %v", err)
	}
	library.Guard(nil)
	listed, err := library.entries(Video, "B")
	if err != nil || !slices.Equal(listed, []string{"B/", "B/B - Two.mp4", "B/link"}) {
		t.Errorf("entries: %q %v", listed, err)
	}
	for _, name := range []string{"A", "B"} {
		if err := library.DeleteArtist(Video, name); err != nil {
			t.Fatal(err)
		}
	}
	if exists(videos, "A") || exists(videos, "B") {
		t.Error("the artist folders should be gone")
	}
	if !exists(videos) || !exists(concerts, "A", "A - Live.mp4") || !exists(outside, "keep.mp4") {
		t.Error("something else was removed")
	}
	library.scan(context.Background())
	if left := library.Snapshot().ItemsOf(Video); len(left) != 0 {
		t.Errorf("an emptied root kept deleted files: %+v", left)
	}

	// The same path written again is listed again.
	write(t, filepath.Join(videos, "A", "A - One.mp4"), []byte("x"))
	library.scan(context.Background())
	if _, known := library.item(Video, "A/A - One.mp4"); !known {
		t.Error("a new file at a deleted path is missing")
	}
}

func TestDescribe(t *testing.T) {
	groups, err := describe([]byte(`{"format":{"format_long_name":"MP4","duration":"187.2","bit_rate":"4200000"},"streams":[
		{"codec_type":"video","codec_name":"h264","width":1920,"height":1080,"avg_frame_rate":"30000/1001"},
		{"codec_type":"audio","codec_name":"aac","channels":2,"channel_layout":"stereo","sample_rate":"44100","bit_rate":"128000","tags":{"language":"und"}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, group := range groups {
		for _, row := range group.Rows {
			got = append(got, group.Title+" "+row.Label+": "+row.Value)
		}
	}
	for _, want := range []string{
		"Format Duration: 3:07", "Format Bitrate: 4.2 Mb/s", "Video Resolution: 1920×1080",
		"Video Frame rate: 29.97 fps", "Video Dynamic range: SDR", "Audio Channels: 2 (stereo)",
		"Audio Sample rate: 44.1 kHz", "Audio Bitrate: 128 kb/s",
	} {
		if !slices.Contains(got, want) {
			t.Errorf("missing %q in %q", want, got)
		}
	}
}
