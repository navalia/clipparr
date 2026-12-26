package add

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

const detailsTimeout = 60 * time.Second

// details is what the app reads about a video.
type details struct {
	ID         string   `json:"id"`
	Title      string   `json:"title"`
	Channel    string   `json:"channel"`
	Uploader   string   `json:"uploader"`
	Duration   float64  `json:"duration"`
	Artist     string   `json:"artist"`
	Artists    []string `json:"artists"`
	Track      string   `json:"track"`
	LiveStatus string   `json:"live_status"`
	Thumbnail  string   `json:"thumbnail"`
}

// YouTube asks yt-dlp about videos.
type YouTube struct {
	// Path is the yt-dlp binary.
	Path    string
	Timeout time.Duration
}

// NewYouTube uses the yt-dlp at path, or the one found in PATH when path is empty.
func NewYouTube(path string) YouTube {
	if path == "" {
		path = "yt-dlp"
	}
	return YouTube{Path: path, Timeout: detailsTimeout}
}

// failure is a message fit for the user, with the underlying cause.
type failure struct {
	Message string
	cause   error
}

func (f *failure) Error() string { return fmt.Sprintf("%s: %v", f.Message, f.cause) }
func (f *failure) Unwrap() error { return f.cause }

// knownErrors maps text in yt-dlp's output to what to tell the user.
var knownErrors = []struct{ fragment, message string }{
	{"not a bot", "YouTube asks to confirm you are not a bot. Wait a while, or add a cookies file."},
	{"confirm your age", "This video is age restricted and needs the cookies of a signed-in account."},
	{"Private video", "This video is private."},
	{"members-only", "This video is for channel members only."},
	{"Join this channel", "This video is for channel members only."},
	{"not available in your country", "This video is blocked in your region."},
	{"Video unavailable", "This video is unavailable or was removed."},
	{"Unable to download", "YouTube could not be reached. Check the network and try again."},
}

func (y YouTube) details(ctx context.Context, id string) (details, error) {
	ctx, cancel := context.WithTimeout(ctx, y.Timeout)
	defer cancel()
	var stdout, stderr bytes.Buffer
	command := exec.CommandContext(ctx, y.Path, "--ignore-config", "--no-playlist", "-J", "--", canonicalURL(id))
	command.Stdout, command.Stderr = &stdout, &stderr
	// yt-dlp starts helpers of its own: stop the whole group.
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	command.Cancel = func() error { return syscall.Kill(-command.Process.Pid, syscall.SIGKILL) }
	command.WaitDelay = 5 * time.Second

	if err := command.Run(); err != nil {
		return details{}, explain(ctx, y.Path, id, stderr.String(), err)
	}
	var found details
	if err := json.Unmarshal(stdout.Bytes(), &found); err != nil {
		return details{}, &failure{"yt-dlp returned an answer that cannot be read. It may need an update.", err}
	}
	if found.LiveStatus == "is_live" || found.LiveStatus == "is_upcoming" {
		return details{}, &failure{"This stream has not finished yet. Try again after it ends.",
			fmt.Errorf("video %s has live status %s", id, found.LiveStatus)}
	}
	return found, nil
}

func explain(ctx context.Context, path, id, output string, err error) error {
	cause := fmt.Errorf("yt-dlp on video %s: %w: %s", id, err, strings.TrimSpace(output))
	switch {
	case errors.Is(err, exec.ErrNotFound) || errors.Is(err, syscall.ENOENT):
		return &failure{fmt.Sprintf("yt-dlp was not found at %q. Set YTDLP_PATH to the binary.", path), cause}
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return &failure{"YouTube did not answer in time. Try again.", cause}
	}
	for _, known := range knownErrors {
		if strings.Contains(output, known.fragment) {
			return &failure{known.message, cause}
		}
	}
	lines := strings.Split(strings.TrimSpace(output), "\n")
	return &failure{"yt-dlp failed: " + lines[len(lines)-1], cause}
}
