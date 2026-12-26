package add

import (
	"slices"
	"testing"

	"clipparr/internal/download"
)

func TestQualities(t *testing.T) {
	video := details{Duration: 100, Formats: []format{
		{AudioCodec: "mp4a.40.2", VideoCodec: "none", Filesize: 1 << 20},
		{VideoCodec: "vp9", Width: 3840, Height: 2160, Filesize: 300 << 20, Note: "2160p"},
		{VideoCodec: "av01.0.12M", Width: 3840, Height: 2160, Filesize: 200 << 20, Note: "2160p"},
		{VideoCodec: "av01.0.08M", Width: 1920, Height: 800, Filesize: 20 << 20, Note: "1080p"},
		{VideoCodec: "avc1.6400", Width: 1920, Height: 800, Filesize: 40 << 20, Note: "1080p"},
		{VideoCodec: "avc1.6400", Width: 1920, Height: 800, Protocol: "m3u8_native", BitRate: 9000},
		{VideoCodec: "avc1.4D40", Width: 1280, Height: 720, Note: "720p"},
	}}
	offered := qualities(video)
	var got []string
	for _, choice := range offered {
		got = append(got, choice.ID+" = "+choice.Label)
	}
	want := []string{
		"r2160-av1 = 2160p · AV1 · ~201.0 MiB",
		"r800-h264 = 1080p · H.264 · ~41.0 MiB",
		"r720-h264 = 720p · H.264",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	for profile, id := range map[string]string{"": "r800-h264", "compatible-720p": "r720-h264", "best-1440p": "r800-h264"} {
		if got := preselect(offered, profile); got != id {
			t.Errorf("preselect(%q) = %q, want %q", profile, got, id)
		}
	}
	if got := preselect(offered[:1], download.Profiles[1].ID); got != "r2160-av1" {
		t.Errorf("only higher resolutions: %q", got)
	}
}
