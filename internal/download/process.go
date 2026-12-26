package download

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
)

const (
	progressPrefix = "PROGRESS "
	keptLines      = 40
)

var formatsLine = regexp.MustCompile(`Downloading \d+ format\(s\): (\S+)`)

var errStalled = errors.New("no output for too long")

// tracker turns yt-dlp's lines into one combined progress over all streams.
type tracker struct {
	parts    int
	part     int
	filename string
}

// read returns the progress and step a line reports; ok is false for other lines.
func (t *tracker) read(line string) (progress Progress, status Status, step string, ok bool) {
	if found := formatsLine.FindStringSubmatch(line); found != nil {
		t.parts = strings.Count(found[1], "+") + 1
		return Progress{}, "", "", false
	}
	if strings.HasPrefix(line, "[Merger]") || strings.HasPrefix(line, "[VideoRemuxer]") {
		return Progress{Percent: 100}, Processing, "Merging video and audio", true
	}
	report, found := strings.CutPrefix(line, progressPrefix)
	if !found {
		return Progress{}, "", "", false
	}
	var update struct {
		Downloaded float64  `json:"downloaded_bytes"`
		Total      float64  `json:"total_bytes"`
		Estimate   float64  `json:"total_bytes_estimate"`
		Speed      *float64 `json:"speed"`
		ETA        *float64 `json:"eta"`
		Filename   string   `json:"filename"`
	}
	if err := json.Unmarshal([]byte(report), &update); err != nil {
		return Progress{}, "", "", false // A broken line only skips one update.
	}
	if update.Filename != t.filename {
		t.filename = update.Filename
		t.part++
	}
	parts := max(t.parts, t.part, 1)
	progress.Percent = -1
	if total := max(update.Total, update.Estimate); total > 0 {
		progress.Percent = (float64(t.part-1) + min(update.Downloaded/total, 1)) / float64(parts) * 100
	}
	if update.Speed != nil {
		progress.Speed = *update.Speed
	}
	if update.ETA != nil {
		progress.ETA = time.Duration(*update.ETA * float64(time.Second))
	}
	step = "Downloading"
	if parts > 1 {
		step = fmt.Sprintf("Downloading part %d of %d", t.part, parts)
	}
	return progress, Downloading, step, true
}

// fetch runs yt-dlp into folder and returns the path of the file it made.
func (q *Queue) fetch(ctx context.Context, job Job, profile Profile, folder string) (string, error) {
	arguments := []string{"--ignore-config", "--no-playlist", "--newline", "--progress", "--no-mtime",
		"--progress-template", "download:" + progressPrefix + "%(progress)j",
		"-S", profile.Sort, "--merge-output-format", Extension,
		"-o", filepath.Join(folder, "video.%(ext)s")}
	arguments = append(arguments, CookieArguments(q.options.Cookies, exists)...)
	arguments = append(arguments, "--", "https://www.youtube.com/watch?v="+job.YouTubeID)

	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	command := exec.CommandContext(ctx, q.options.YtDlp, arguments...)
	// ffmpeg runs as a child of yt-dlp: stop the whole group.
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	command.Cancel = func() error { return syscall.Kill(-command.Process.Pid, syscall.SIGKILL) }
	command.WaitDelay = 5 * time.Second
	reader, writer := io.Pipe()
	command.Stdout, command.Stderr = writer, writer
	if err := command.Start(); err != nil {
		return "", &Failure{"yt-dlp", fmt.Sprintf("yt-dlp could not start from %q. Set YTDLP_PATH to the binary.", q.options.YtDlp), err}
	}

	stall := time.AfterFunc(q.options.StallTimeout, func() { stop(errStalled) })
	defer stall.Stop()
	var output []string
	read := make(chan struct{})
	go func() {
		defer close(read)
		var progress tracker
		scanner := bufio.NewScanner(reader)
		scanner.Buffer(nil, 1<<20)
		for scanner.Scan() {
			stall.Reset(q.options.StallTimeout)
			line := scanner.Text()
			if update, status, step, ok := progress.read(line); ok {
				q.progress(job.ID, status, step, update)
			}
			if !strings.HasPrefix(line, progressPrefix) {
				output = append(output, line)
				output = output[max(0, len(output)-keptLines):]
			}
		}
		_, _ = io.Copy(io.Discard, reader) // Never let an overlong line block the process.
	}()
	err := command.Wait()
	writer.Close()
	<-read

	text := strings.Join(output, "\n")
	cause := fmt.Errorf("%w\n%s", err, text)
	switch {
	case errors.Is(context.Cause(ctx), errStalled):
		return "", &Failure{"stalled", "The download stopped responding. Retry it.", cause}
	case ctx.Err() != nil:
		return "", ctx.Err()
	case err != nil:
		return "", Explain(text, cause)
	}
	made, err := os.ReadDir(folder)
	if err != nil {
		return "", &Failure{"download", "The downloaded file cannot be read. Retry the download.", err}
	}
	for _, entry := range made {
		switch filepath.Ext(entry.Name()) {
		case ".mp4", ".mkv", ".webm":
			if strings.TrimSuffix(entry.Name(), filepath.Ext(entry.Name())) == "video" {
				return filepath.Join(folder, entry.Name()), nil
			}
		}
	}
	return "", &Failure{"download", "yt-dlp finished without producing a video file. Update yt-dlp under System → Status, then retry.", cause}
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}
