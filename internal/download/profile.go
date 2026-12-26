// Package download turns a chosen video into a file in the library.
package download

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
