package connectors

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

const testTimeout = time.Minute

var errExpired = errors.New("YouTube no longer accepts these cookies; export new ones and upload them")

// testYouTube asks for the watch history, which YouTube gives to a signed-in account only.
func testYouTube(ctx context.Context, ytdlp, cookies string) error {
	ctx, cancel := context.WithTimeout(ctx, testTimeout)
	defer cancel()
	var stderr bytes.Buffer
	command := exec.CommandContext(ctx, ytdlp, "--ignore-config", "--cookies", cookies,
		"--flat-playlist", "--playlist-items", "1", "--print", "id", "--", ":ythistory")
	command.Stderr = &stderr
	// yt-dlp starts helpers of its own: stop the whole group.
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	command.Cancel = func() error { return syscall.Kill(-command.Process.Pid, syscall.SIGKILL) }
	command.WaitDelay = 5 * time.Second

	err := command.Run()
	output := stderr.String()
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return errors.New("YouTube did not answer in time; try again")
	case strings.Contains(output, "no longer valid") || strings.Contains(output, "Login details are needed"):
		return errExpired
	case err != nil:
		lines := strings.Split(strings.TrimSpace(output), "\n")
		return fmt.Errorf("the test could not run: %s: %w; see System → Logs", lines[len(lines)-1], err)
	}
	return nil
}
