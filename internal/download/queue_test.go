package download

import (
	"context"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"clipparr/internal/library"
	"clipparr/internal/settings"
)

type fixture struct {
	config, videos, clip string
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg is not installed")
	}
	f := fixture{t.TempDir(), t.TempDir(), filepath.Join(t.TempDir(), "clip.mp4")}
	output, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc=size=320x180:duration=1",
		"-f", "lavfi", "-i", "sine=duration=1", "-c:v", "mpeg4", "-c:a", "aac", "-shortest", f.clip).CombinedOutput()
	if err != nil {
		t.Fatalf("generate clip: %v: %s", err, output)
	}
	t.Setenv("FAKE_CLIP", f.clip)
	return f
}

func (f fixture) options() Options {
	return Options{ConfigDir: f.config, YtDlp: "testdata/fake-yt-dlp.sh", Media: minimumFree(1),
		Folder: func(library.Kind) string { return f.videos }}
}

// start runs a queue and returns a function that stops it and waits.
func start(t *testing.T, options Options) (*Queue, func()) {
	t.Helper()
	q, err := Open(options)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); q.Run(ctx) }()
	stop := func() { cancel(); <-done }
	t.Cleanup(stop)
	return q, stop
}

func request(id, title string) Request {
	return Request{YouTubeID: id, Kind: library.Video, Artist: "Artist", Title: title,
		Profile: Profiles[0].ID, Duration: time.Second}
}

func wait(t *testing.T, what string, done func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); !done(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}

func settled(t *testing.T, q *Queue, index int) Job {
	t.Helper()
	wait(t, "the job to end", func() bool {
		q.mutex.Lock()
		defer q.mutex.Unlock()
		return q.jobs[index].InHistory() && q.running == ""
	})
	return q.Jobs()[index]
}

// files lists everything under a folder, hidden files included.
func files(t *testing.T, folder string) []string {
	t.Helper()
	var found []string
	err := filepath.WalkDir(folder, func(path string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			relative, _ := filepath.Rel(folder, path)
			found = append(found, relative)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func TestDownloadAndImport(t *testing.T) {
	f := newFixture(t)
	imported := make(chan struct{}, 1)
	options := f.options()
	options.Imported = func() { imported <- struct{}{} }
	q, _ := start(t, options)
	if err := q.Add(request("good0000000", "Song")); err != nil {
		t.Fatal(err)
	}
	job := settled(t, q, 0)
	if job.Status != Completed {
		t.Fatalf("job: %+v", job)
	}
	<-imported
	if got := files(t, f.videos); len(got) != 1 || got[0] != "Artist/Artist - Song.mp4" {
		t.Errorf("library holds %v", got)
	}
	if left := files(t, filepath.Join(f.config, "work")); left != nil {
		t.Errorf("work files left: %v", left)
	}
	if target, ok := q.Downloaded("good0000000"); !ok || !strings.HasSuffix(target, "Song.mp4") {
		t.Errorf("not remembered as downloaded: %q %v", target, ok)
	}
	if err := q.Add(request("good0000000", "Song")); err == nil {
		t.Error("an existing target was accepted")
	}
}

func TestExistingTargetIsNeverOverwritten(t *testing.T) {
	f := newFixture(t)
	q, err := Open(f.options())
	if err != nil {
		t.Fatal(err)
	}
	if err := q.Add(request("good0000000", "Song")); err != nil {
		t.Fatal(err)
	}
	// The file appears after the job was accepted.
	target := filepath.Join(f.videos, "Artist", "Artist - Song.mp4")
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("original"), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); q.Run(ctx) }()
	defer func() { cancel(); <-done }()

	job := settled(t, q, 0)
	if job.Status != Failed || job.ErrorCode != "target_exists" {
		t.Errorf("job: %+v", job)
	}
	if content, _ := os.ReadFile(target); string(content) != "original" {
		t.Error("the existing file was changed")
	}
	if got := files(t, f.videos); len(got) != 1 {
		t.Errorf("library holds %v", got)
	}
}

func TestFailuresLeaveNothing(t *testing.T) {
	f := newFixture(t)
	cases := []struct {
		id, code string
		change   func(*Options)
	}{
		{"botcheck000", "bot_check", nil},
		{"broken00000", "invalid", nil},
		{"good0000000", "disk_full", func(o *Options) { o.Media = minimumFree(1 << 40) }},
		{"good0000000", "folder", func(o *Options) {
			o.Folder = func(library.Kind) string { return filepath.Join(f.videos, "missing") }
		}},
		{"slow0000000", "stalled", func(o *Options) { o.StallTimeout = 300 * time.Millisecond }},
	}
	for _, tc := range cases {
		t.Run(tc.code, func(t *testing.T) {
			options := f.options()
			options.ConfigDir = t.TempDir()
			if tc.change != nil {
				tc.change(&options)
			}
			q, _ := start(t, options)
			if err := q.Add(request(tc.id, "Song")); err != nil {
				t.Fatal(err)
			}
			if job := settled(t, q, 0); job.Status != Failed || job.ErrorCode != tc.code {
				t.Errorf("got %s %s: %s", job.Status, job.ErrorCode, job.ErrorDetail)
			}
			if got := files(t, f.videos); got != nil {
				t.Errorf("library holds %v", got)
			}
			if left := files(t, filepath.Join(options.ConfigDir, "work")); left != nil {
				t.Errorf("work files left: %v", left)
			}
		})
	}
}

func TestCancelAndRetry(t *testing.T) {
	f := newFixture(t)
	q, _ := start(t, f.options())
	if err := q.Add(request("slow0000000", "Song")); err != nil {
		t.Fatal(err)
	}
	var child int
	wait(t, "the child process", func() bool {
		content, err := os.ReadFile(f.clip + ".child")
		child, _ = strconv.Atoi(strings.TrimSpace(string(content)))
		return err == nil && child > 0
	})
	if err := q.Cancel(q.Jobs()[0].ID); err != nil {
		t.Fatal(err)
	}
	if job := settled(t, q, 0); job.Status != Cancelled {
		t.Errorf("job: %+v", job)
	}
	wait(t, "the child to die", func() bool {
		if syscall.Kill(child, 0) != nil {
			return true
		}
		state, err := os.ReadFile("/proc/" + strconv.Itoa(child) + "/stat")
		return err != nil || strings.Contains(string(state), ") Z")
	})
	if got := append(files(t, f.videos), files(t, filepath.Join(f.config, "work"))...); len(got) != 0 {
		t.Errorf("files left: %v", got)
	}
	if err := q.Retry(q.Jobs()[0].ID); err != nil {
		t.Fatal(err)
	}
	if jobs := q.Jobs(); len(jobs) != 2 || jobs[1].YouTubeID != "slow0000000" {
		t.Errorf("jobs: %+v", jobs)
	}
	if err := q.Cancel(q.Jobs()[1].ID); err != nil {
		t.Fatal(err)
	}
}

func TestRestartRecovery(t *testing.T) {
	f := newFixture(t)
	q, stop := start(t, f.options())
	if err := q.Add(request("slow0000000", "Song")); err != nil {
		t.Fatal(err)
	}
	wait(t, "the download", func() bool { return q.Jobs()[0].Progress.Percent > 0 })
	stop()
	stale := filepath.Join(f.videos, partialName(q.Jobs()[0].Path, q.Jobs()[0].ID))
	if err := os.MkdirAll(filepath.Dir(stale), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stale, []byte("half"), 0o644); err != nil {
		t.Fatal(err)
	}

	reopened, err := Open(f.options())
	if err != nil {
		t.Fatal(err)
	}
	if job := reopened.Jobs()[0]; job.Status != Queued {
		t.Errorf("status after restart: %s", job.Status)
	}
	if _, err := os.Stat(stale); err == nil {
		t.Error("the partial file is still there")
	}
}

func TestDamagedJobListIsKept(t *testing.T) {
	config := t.TempDir()
	file := filepath.Join(config, "jobs.json")
	if err := os.WriteFile(file, []byte("{broken"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(Options{ConfigDir: config}); err == nil {
		t.Fatal("a damaged job list was accepted")
	}
	if content, _ := os.ReadFile(file); string(content) != "{broken" {
		t.Error("the damaged file was overwritten")
	}
}

func TestProgressCombinesStreams(t *testing.T) {
	var progress tracker
	progress.read("[info] x: Downloading 1 format(s): 137+140")
	got, _, step, ok := progress.read(`PROGRESS {"downloaded_bytes":50,"total_bytes_estimate":100,"filename":"a"}`)
	if !ok || got.Percent != 25 || step != "Downloading part 1 of 2" {
		t.Errorf("first stream: %+v %q", got, step)
	}
	got, _, _, _ = progress.read(`PROGRESS {"downloaded_bytes":100,"total_bytes":100,"filename":"b"}`)
	if got.Percent != 100 {
		t.Errorf("second stream: %+v", got)
	}
}

// minimumFree returns settings that ask for this much free space.
func minimumFree(mib uint64) func() settings.Media {
	return func() settings.Media {
		media := settings.DefaultMedia()
		media.MinimumFreeMiB = mib
		return media
	}
}
