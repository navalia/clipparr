package library

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const toolTimeout = 60 * time.Second

// inheritedFile is how a child process names the first of its ExtraFiles.
const inheritedFile = "file:/proc/self/fd/3"

// runOn runs a tool on a file opened inside folder, so a symlink cannot lead outside it.
func runOn(ctx context.Context, folder, relative, tool string, arguments ...string) ([]byte, error) {
	file, err := os.OpenInRoot(folder, relative)
	if err != nil {
		return nil, fmt.Errorf("open %s in %s: %w", relative, folder, err)
	}
	defer file.Close()

	ctx, cancel := context.WithTimeout(ctx, toolTimeout)
	defer cancel()
	var stdout, stderr bytes.Buffer
	command := exec.CommandContext(ctx, tool, arguments...)
	command.ExtraFiles = []*os.File{file}
	command.Stdout, command.Stderr = &stdout, &stderr
	if err := command.Run(); err != nil {
		return nil, fmt.Errorf("%s on %s: %w: %s", tool, relative, err, strings.TrimSpace(stderr.String()))
	}
	return stdout.Bytes(), nil
}

// Probe reads the media details of a file inside folder.
func Probe(ctx context.Context, folder, relative string) (Media, error) {
	output, err := runOn(ctx, folder, relative, "ffprobe",
		"-v", "error", "-print_format", "json", "-show_format", "-show_streams", inheritedFile)
	if err != nil {
		return Media{}, err
	}
	return parseProbe(output)
}

func parseProbe(output []byte) (Media, error) {
	var report struct {
		Streams []struct {
			Type        string `json:"codec_type"`
			Codec       string `json:"codec_name"`
			Width       int    `json:"width"`
			Height      int    `json:"height"`
			Disposition struct {
				AttachedPicture int `json:"attached_pic"`
			} `json:"disposition"`
		} `json:"streams"`
		Format struct {
			Duration string `json:"duration"`
		} `json:"format"`
	}
	if err := json.Unmarshal(output, &report); err != nil {
		return Media{}, fmt.Errorf("parse ffprobe output: %w", err)
	}
	var media Media
	for _, stream := range report.Streams {
		switch {
		case stream.Type == "video" && stream.Disposition.AttachedPicture == 0 && media.VideoCodec == "":
			media.VideoCodec, media.Width, media.Height = stream.Codec, stream.Width, stream.Height
		case stream.Type == "audio" && media.AudioCodec == "":
			media.AudioCodec = stream.Codec
		}
	}
	// Some containers carry no duration; it then stays unknown.
	if seconds, err := strconv.ParseFloat(report.Format.Duration, 64); err == nil {
		media.Duration = time.Duration(seconds * float64(time.Second))
	}
	return media, nil
}

// framePath names the cached image of an item; a changed file gets a new name.
func framePath(cache string, item Item) string {
	key := fmt.Sprintf("%s\x00%s\x00%d\x00%d", item.Kind, item.Path, item.Size, item.ModTime.UnixNano())
	return filepath.Join(cache, fmt.Sprintf("%x.jpg", sha256.Sum256([]byte(key))))
}

// extractFrame saves one frame of the item to the cache, unless it is already there.
func extractFrame(ctx context.Context, folder, cache string, item Item) error {
	target := framePath(cache, item)
	if _, err := os.Stat(target); err == nil {
		return nil
	}
	if err := os.MkdirAll(cache, 0o775); err != nil {
		return fmt.Errorf("create image cache: %w", err)
	}
	partial := target + ".partial"
	defer os.Remove(partial) // Already renamed away on success.
	at := strconv.FormatFloat((item.Media.Duration / 10).Seconds(), 'f', 3, 64)
	if _, err := runOn(ctx, folder, item.Path, "ffmpeg", "-v", "error", "-y", "-ss", at, "-i", inheritedFile,
		"-frames:v", "1", "-vf", "scale=-2:540", "-c:v", "mjpeg", "-f", "image2", partial); err != nil {
		return err
	}
	if err := os.Rename(partial, target); err != nil {
		return fmt.Errorf("store frame of %s: %w", item.Path, err)
	}
	return nil
}
