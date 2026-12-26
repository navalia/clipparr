// Package download turns a chosen video into a file in the library.
package download

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
)

// Profile is a built-in quality choice.
type Profile struct {
	ID    string
	Label string
	// Sort is the yt-dlp format sort, a preference rather than a limit.
	Sort string
}

// Extension is the container every profile merges into.
const Extension = "mp4"

// Profiles lists the built-in choices; the first is the default.
var Profiles = []Profile{
	{"compatible-1080p", "Compatible 1080p", "res:1080,vcodec:h264,acodec:aac"},
	{"compatible-720p", "Compatible 720p", "res:720,vcodec:h264,acodec:aac"},
	{"best-1440p", "Best up to 1440p", "res:1440"},
}

// The codecs a single resolution can be asked in.
const (
	H264 = "h264"
	AV1  = "av1"
	VP9  = "vp9"
)

// codecNames are how a codec is shown, and how yt-dlp's format sort calls it.
var codecNames = map[string]struct{ label, sort string }{
	H264: {"H.264", "h264"}, AV1: {"AV1", "av01"}, VP9: {"VP9", "vp9"},
}

var formatID = regexp.MustCompile(`^r([1-9]\d{2,3})-(h264|av1|vp9)$`)

// FormatProfile is the choice of one resolution of one video in one codec.
func FormatProfile(resolution int, codec string) Profile {
	name := codecNames[codec]
	return Profile{
		ID:    fmt.Sprintf("r%d-%s", resolution, codec),
		Label: fmt.Sprintf("%dp · %s", resolution, name.label),
		Sort:  fmt.Sprintf("res:%d,vcodec:%s,acodec:aac", resolution, name.sort),
	}
}

// ProfileResolution is the resolution a built-in profile aims at; unknown means the default's.
func ProfileResolution(id string) int {
	switch id {
	case "compatible-720p":
		return 720
	case "best-1440p":
		return 1440
	}
	return 1080
}

// profileByID finds a built-in profile or rebuilds the choice of one format.
func profileByID(id string) (Profile, bool) {
	if index := slices.IndexFunc(Profiles, func(p Profile) bool { return p.ID == id }); index >= 0 {
		return Profiles[index], true
	}
	if found := formatID.FindStringSubmatch(id); found != nil {
		resolution, err := strconv.Atoi(found[1])
		return FormatProfile(resolution, found[2]), err == nil
	}
	return Profile{}, false
}
