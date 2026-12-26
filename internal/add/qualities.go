package add

import (
	"cmp"
	"slices"
	"strings"

	"clipparr/internal/download"
	"clipparr/internal/library"
)

// format is one stream yt-dlp can fetch.
type format struct {
	VideoCodec     string  `json:"vcodec"`
	AudioCodec     string  `json:"acodec"`
	Width          int     `json:"width"`
	Height         int     `json:"height"`
	Filesize       float64 `json:"filesize"`
	FilesizeApprox float64 `json:"filesize_approx"`
	BitRate        float64 `json:"tbr"` // kbit/s
	DynamicRange   string  `json:"dynamic_range"`
	Note           string  `json:"format_note"`
	Protocol       string  `json:"protocol"`
}

// size is in bytes; 0 when nothing says it.
func (f format) size(duration float64) float64 {
	return cmp.Or(f.Filesize, f.FilesizeApprox, f.BitRate*1000/8*duration)
}

// resolution is the short side, which is what yt-dlp sorts by.
func (f format) resolution() int {
	return min(f.Width, f.Height)
}

// codecs maps yt-dlp's names to ours, the one most players handle first.
var codecs = []struct{ prefix, name string }{
	{"avc", download.H264}, {"av01", download.AV1}, {"vp09", download.VP9}, {"vp9", download.VP9},
}

func codecRank(codec string) int {
	return slices.IndexFunc(codecs, func(known struct{ prefix, name string }) bool {
		return strings.HasPrefix(codec, known.prefix)
	})
}

// quality is one entry of the Quality list.
type quality struct {
	ID         string
	Label      string
	resolution int
}

// qualities offers each resolution of a video once, in its most compatible codec,
// with the size of the download. The highest comes first.
func qualities(video details) []quality {
	var audio float64
	best := map[int]format{}
	for _, found := range video.Formats {
		// Streaming playlists duplicate the plain files and rarely say their size.
		if strings.HasPrefix(found.Protocol, "m3u8") {
			continue
		}
		if found.VideoCodec == "none" || found.VideoCodec == "" {
			if strings.HasPrefix(found.AudioCodec, "mp4a") {
				audio = max(audio, found.size(video.Duration))
			}
			continue
		}
		rank := codecRank(found.VideoCodec)
		if rank < 0 || found.resolution() <= 0 {
			continue
		}
		current, seen := best[found.resolution()]
		if !seen || rank < codecRank(current.VideoCodec) ||
			(rank == codecRank(current.VideoCodec) && found.size(video.Duration) > current.size(video.Duration)) {
			best[found.resolution()] = found
		}
	}
	var offered []quality
	for resolution, chosen := range best {
		profile := download.FormatProfile(resolution, codecs[codecRank(chosen.VideoCodec)].name)
		label := profile.Label
		// YouTube's own name, as a wide 1920×800 video is still its "1080p".
		if name, _, found := strings.Cut(chosen.Note, "p"); found {
			label = name + "p" + strings.TrimPrefix(label, strings.SplitN(label, " ", 2)[0])
		}
		if chosen.DynamicRange != "" && chosen.DynamicRange != "SDR" {
			label += " · HDR"
		}
		if size := chosen.size(video.Duration); size > 0 {
			label += " · ~" + library.FormatSize(int64(size+audio))
		}
		offered = append(offered, quality{profile.ID, label, resolution})
	}
	slices.SortFunc(offered, func(a, b quality) int { return cmp.Compare(b.resolution, a.resolution) })
	return offered
}

// preselect picks the highest resolution the default profile allows, else the lowest.
func preselect(offered []quality, profile string) string {
	limit := download.ProfileResolution(profile)
	for _, choice := range offered {
		if choice.resolution <= limit {
			return choice.ID
		}
	}
	if len(offered) == 0 {
		return profile
	}
	return offered[len(offered)-1].ID
}
