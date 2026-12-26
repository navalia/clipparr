package system

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	versionTimeout = 60 * time.Second
	updateTimeout  = 5 * time.Minute
)

// UpdateResult is how the last update went; the zero value means none was asked.
type UpdateResult struct {
	At      time.Time
	Message string
	Failed  bool
}

// YtDlp is the app's own copy of yt-dlp, which can be updated, with the bundled one behind it.
type YtDlp struct {
	bundled string
	// path is chosen once: an update or a repair replaces the file, never the path.
	path string

	mutex   sync.Mutex
	version string
	problem string
	last    UpdateResult
}

// PrepareYtDlp copies the bundled yt-dlp to the config folder when the copy there is
// missing, broken or older, and picks the one to run.
//
// bundled is a path, or empty for the one found in PATH. A failure is not fatal: it is
// reported by Problem and the bundled binary is used.
func PrepareYtDlp(ctx context.Context, bundled, configDir string) *YtDlp {
	if bundled == "" {
		bundled = "yt-dlp"
	}
	if found, err := exec.LookPath(bundled); err == nil {
		bundled = found
	}
	y := &YtDlp{bundled: bundled, path: filepath.Join(configDir, "bin", "yt-dlp")}
	shipped, shippedErr := version(ctx, bundled)
	own, ownErr := version(ctx, y.path)
	switch {
	case ownErr == nil && (shippedErr != nil || !newer(shipped, own)):
		y.version = own
		return y
	case shippedErr == nil:
		err := y.restore()
		if err == nil {
			if y.version, err = version(ctx, y.path); err == nil {
				slog.Info("copied yt-dlp to the config folder", "version", y.version)
				return y
			}
		}
		slog.Error("prepare yt-dlp", "error", err)
		y.problem = fmt.Sprintf("Cannot keep a copy of yt-dlp in %s, so the bundled one runs and cannot be updated: %v.", y.path, err)
		y.path, y.version = bundled, shipped
	default:
		slog.Error("prepare yt-dlp", "error", shippedErr)
		y.path, y.problem = bundled, fmt.Sprintf("yt-dlp does not start (%v). Set YTDLP_PATH to the binary.", shippedErr)
	}
	return y
}

// Path is the binary to run.
func (y *YtDlp) Path() string {
	return y.path
}

// Status returns the version in use, the problem if there is one, and the last update.
func (y *YtDlp) Status() (current, problem string, last UpdateResult) {
	y.mutex.Lock()
	defer y.mutex.Unlock()
	return y.version, y.problem, y.last
}

// Updatable reports whether the copy in the config folder is in use.
func (y *YtDlp) Updatable() bool {
	return y.path != y.bundled
}

// Update runs "yt-dlp -U" on the copy, which checks what it downloads. A copy that no
// longer starts afterwards is replaced by the bundled one.
func (y *YtDlp) Update(ctx context.Context) UpdateResult {
	result := UpdateResult{At: time.Now()}
	current := ""
	output, err := run(ctx, updateTimeout, y.path, "--ignore-config", "-U")
	if err != nil {
		result.Failed, result.Message = true, "The update failed: "+lastLine(output, err)
	} else {
		result.Message = lastLine(output, nil)
	}
	if current, err = version(ctx, y.path); err != nil {
		result.Failed, result.Message = true, "The updated yt-dlp does not start; the bundled one was restored."
		slog.Error("check the updated yt-dlp", "error", err)
		if err = y.restore(); err == nil {
			current, err = version(ctx, y.path)
		}
		if err != nil {
			result.Message = "yt-dlp does not start and cannot be restored. Restart Clipparr."
			slog.Error("restore yt-dlp", "error", err)
		}
	}
	if result.Failed {
		slog.Warn("update yt-dlp", "result", result.Message)
	} else {
		slog.Info("update yt-dlp", "result", result.Message)
	}
	y.mutex.Lock()
	defer y.mutex.Unlock()
	y.version, y.last = current, result
	return result
}

// restore copies the bundled binary over the copy, in one step.
func (y *YtDlp) restore() (err error) {
	input, err := os.Open(y.bundled)
	if err != nil {
		return err
	}
	defer input.Close()
	if err := os.MkdirAll(filepath.Dir(y.path), 0o775); err != nil {
		return err
	}
	output, err := os.CreateTemp(filepath.Dir(y.path), ".yt-dlp-*")
	if err != nil {
		return err
	}
	defer os.Remove(output.Name()) // Already renamed away on success.
	_, copyErr := io.Copy(output, input)
	if err := errors.Join(copyErr, output.Chmod(0o755), output.Sync(), output.Close()); err != nil {
		return err
	}
	return os.Rename(output.Name(), y.path)
}

func version(ctx context.Context, path string) (string, error) {
	output, err := run(ctx, versionTimeout, path, "--ignore-config", "--version")
	if err != nil {
		return "", fmt.Errorf("%s --version: %s", path, lastLine(output, err))
	}
	return strings.TrimSpace(output), nil
}

// newer compares dotted dates such as "2026.12.12" or "2026.12.12.232345".
func newer(candidate, than string) bool {
	numbers := func(text string) []int {
		var found []int
		for _, part := range strings.Split(text, ".") {
			number, _ := strconv.Atoi(part) // Anything else counts as zero.
			found = append(found, number)
		}
		return found
	}
	return slices.Compare(numbers(candidate), numbers(than)) > 0
}

// run returns what a tool prints, errors included.
func run(ctx context.Context, timeout time.Duration, path string, arguments ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	command := exec.CommandContext(ctx, path, arguments...)
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	command.Cancel = func() error { return syscall.Kill(-command.Process.Pid, syscall.SIGKILL) }
	command.WaitDelay = 5 * time.Second
	output, err := command.CombinedOutput()
	return string(output), err
}

func lastLine(output string, err error) string {
	lines := strings.Split(strings.TrimSpace(output), "\n")
	if last := lines[len(lines)-1]; last != "" {
		return last
	}
	if err != nil {
		return err.Error()
	}
	return "Done."
}
