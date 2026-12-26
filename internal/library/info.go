package library

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// InfoRow is one label and value of the media details.
type InfoRow struct {
	Label string
	Value string
}

// InfoGroup is a titled part of the media details.
type InfoGroup struct {
	Title string
	Rows  []InfoRow
}

// add keeps only the values that are known.
func (g *InfoGroup) add(label, value string) {
	if value != "" {
		g.Rows = append(g.Rows, InfoRow{label, value})
	}
}

type probeReport struct {
	Streams []struct {
		Type          string            `json:"codec_type"`
		Codec         string            `json:"codec_name"`
		Profile       string            `json:"profile"`
		Width         int               `json:"width"`
		Height        int               `json:"height"`
		PixelFormat   string            `json:"pix_fmt"`
		ColorTransfer string            `json:"color_transfer"`
		FrameRate     string            `json:"avg_frame_rate"`
		BitRate       string            `json:"bit_rate"`
		SampleRate    string            `json:"sample_rate"`
		Channels      int               `json:"channels"`
		ChannelLayout string            `json:"channel_layout"`
		Tags          map[string]string `json:"tags"`
		Disposition   struct {
			AttachedPicture int `json:"attached_pic"`
		} `json:"disposition"`
	} `json:"streams"`
	Format struct {
		Name     string `json:"format_long_name"`
		Duration string `json:"duration"`
		BitRate  string `json:"bit_rate"`
	} `json:"format"`
}

// fileInfo describes what the disk says about an item, without opening it.
func (l *Library) fileInfo(item Item) InfoGroup {
	full := filepath.Join(l.folders[item.Kind], item.Path)
	group := InfoGroup{Title: "File"}
	group.add("Name", path.Base(item.Path))
	group.add("Folder", filepath.Dir(full))
	group.add("Size", fmt.Sprintf("%s (%d bytes)", formatSize(item.Size), item.Size))
	group.add("Modified", item.ModTime.Format("2 Jan 2006, 15:04"))
	return group
}

// mediaInfo reads the streams of an item with ffprobe.
func (l *Library) mediaInfo(ctx context.Context, item Item) ([]InfoGroup, error) {
	output, err := runOn(ctx, l.folders[item.Kind], item.Path, "ffprobe",
		"-v", "error", "-print_format", "json", "-show_format", "-show_streams", inheritedFile)
	if err != nil {
		return nil, err
	}
	return describe(output)
}

func describe(output []byte) ([]InfoGroup, error) {
	var report probeReport
	if err := json.Unmarshal(output, &report); err != nil {
		return nil, fmt.Errorf("parse ffprobe output: %w", err)
	}
	format := InfoGroup{Title: "Format"}
	format.add("Container", report.Format.Name)
	if seconds, err := strconv.ParseFloat(report.Format.Duration, 64); err == nil {
		format.add("Duration", FormatDuration(time.Duration(seconds*float64(time.Second))))
	}
	format.add("Bitrate", formatBitRate(report.Format.BitRate))

	var videos, audios []InfoGroup
	subtitles := InfoGroup{Title: "Subtitles"}
	for _, stream := range report.Streams {
		codec := strings.ToUpper(stream.Codec)
		language := stream.Tags["language"]
		if language == "und" {
			language = ""
		}
		switch {
		case stream.Type == "video" && stream.Disposition.AttachedPicture == 0:
			group := InfoGroup{Title: "Video"}
			group.add("Codec", codec)
			group.add("Profile", stream.Profile)
			if stream.Height > 0 {
				group.add("Resolution", fmt.Sprintf("%d×%d", stream.Width, stream.Height))
			}
			group.add("Frame rate", formatFrameRate(stream.FrameRate))
			group.add("Bitrate", formatBitRate(stream.BitRate))
			group.add("Pixel format", stream.PixelFormat)
			group.add("Dynamic range", dynamicRange(stream.ColorTransfer))
			videos = append(videos, group)
		case stream.Type == "audio":
			group := InfoGroup{Title: "Audio"}
			group.add("Codec", codec)
			group.add("Profile", stream.Profile)
			group.add("Channels", formatChannels(stream.Channels, stream.ChannelLayout))
			if rate, err := strconv.ParseFloat(stream.SampleRate, 64); err == nil {
				group.add("Sample rate", strconv.FormatFloat(rate/1000, 'f', -1, 64)+" kHz")
			}
			group.add("Bitrate", formatBitRate(stream.BitRate))
			group.add("Language", language)
			audios = append(audios, group)
		case stream.Type == "subtitle":
			if language == "" {
				language = "Unknown language"
			}
			subtitles.add(language, codec)
		}
	}
	groups := append(append([]InfoGroup{format}, videos...), audios...)
	if len(subtitles.Rows) > 0 {
		groups = append(groups, subtitles)
	}
	return groups, nil
}

func formatBitRate(text string) string {
	bits, err := strconv.ParseFloat(text, 64)
	switch {
	case err != nil || bits <= 0:
		return ""
	case bits >= 1e6:
		return fmt.Sprintf("%.1f Mb/s", bits/1e6)
	}
	return fmt.Sprintf("%.0f kb/s", bits/1e3)
}

// formatFrameRate reads ffprobe's fraction, such as "30000/1001".
func formatFrameRate(fraction string) string {
	above, below, _ := strings.Cut(fraction, "/")
	frames, err := strconv.ParseFloat(above, 64)
	seconds, other := strconv.ParseFloat(below, 64)
	if err != nil || other != nil || frames <= 0 || seconds <= 0 {
		return ""
	}
	return strings.TrimSuffix(strings.TrimRight(strconv.FormatFloat(frames/seconds, 'f', 3, 64), "0"), ".") + " fps"
}

func formatChannels(count int, layout string) string {
	switch {
	case count == 0:
		return ""
	case layout == "":
		return strconv.Itoa(count)
	}
	return fmt.Sprintf("%d (%s)", count, layout)
}

func dynamicRange(transfer string) string {
	switch transfer {
	case "smpte2084":
		return "HDR (PQ)"
	case "arib-std-b67":
		return "HDR (HLG)"
	}
	return "SDR"
}

// entries lists everything inside an artist folder, for the confirmation before removing it.
func (l *Library) entries(kind Kind, folder string) ([]string, error) {
	root, err := os.OpenRoot(l.folders[kind])
	if err != nil {
		return nil, fmt.Errorf("open library folder: %w", err)
	}
	defer root.Close()
	return walk(root, folder)
}
