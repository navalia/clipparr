package add

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"clipparr/internal/download"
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
	UploadDate string   `json:"upload_date"`
	Formats    []format `json:"formats"`
}

// YouTube asks yt-dlp about videos.
type YouTube struct {
	// Path is the yt-dlp binary.
	Path string
	// Cookies is a cookies file, used when it exists.
	Cookies string
	Timeout time.Duration
}

// NewYouTube uses the yt-dlp at path, or the one found in PATH when path is empty.
func NewYouTube(path string) YouTube {
	if path == "" {
		path = "yt-dlp"
	}
	return YouTube{Path: path, Timeout: detailsTimeout}
}

func (y YouTube) details(ctx context.Context, id string) (details, error) {
	output, err := y.run(ctx, "video "+id, "--no-playlist", "-J", "--", canonicalURL(id))
	if err != nil {
		return details{}, err
	}
	var found details
	if err := json.Unmarshal(output, &found); err != nil {
		return details{}, unreadable(err)
	}
	if found.LiveStatus == "is_live" || found.LiveStatus == "is_upcoming" {
		return details{}, &download.Failure{Code: "live", Message: "This stream has not finished yet. Try again after it ends.",
			Cause: fmt.Errorf("video %s has live status %s", id, found.LiveStatus)}
	}
	return found, nil
}

// run starts yt-dlp and returns what it prints; subject names the request in errors.
func (y YouTube) run(ctx context.Context, subject string, arguments ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, y.Timeout)
	defer cancel()
	var stdout, stderr bytes.Buffer
	all := append([]string{"--ignore-config"}, download.CookieArguments(y.Cookies, fileExists)...)
	command := exec.CommandContext(ctx, y.Path, append(all, arguments...)...)
	command.Stdout, command.Stderr = &stdout, &stderr
	// yt-dlp starts helpers of its own: stop the whole group.
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	command.Cancel = func() error { return syscall.Kill(-command.Process.Pid, syscall.SIGKILL) }
	command.WaitDelay = 5 * time.Second

	if err := command.Run(); err != nil {
		return nil, explain(ctx, y.Path, subject, stderr.String(), err)
	}
	return stdout.Bytes(), nil
}

func unreadable(cause error) error {
	return &download.Failure{Code: "yt-dlp", Message: "yt-dlp returned an answer that cannot be read. It may need an update.", Cause: cause}
}

func explain(ctx context.Context, path, subject, output string, err error) error {
	cause := fmt.Errorf("yt-dlp on %s: %w: %s", subject, err, strings.TrimSpace(output))
	switch {
	case errors.Is(err, exec.ErrNotFound) || errors.Is(err, syscall.ENOENT):
		return &download.Failure{Code: "yt-dlp", Message: fmt.Sprintf("yt-dlp was not found at %q. Set YTDLP_PATH to the binary.", path), Cause: cause}
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return &download.Failure{Code: "timeout", Message: "YouTube did not answer in time. Try again.", Cause: cause}
	}
	return download.Explain(output, cause)
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
