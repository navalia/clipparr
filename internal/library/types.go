// Package library reads the music videos and concerts already on disk.
package library

import "time"

// Kind tells music videos and concerts apart.
type Kind string

const (
	Video   Kind = "video"
	Concert Kind = "concert"
)

// kinds is the scan order.
var kinds = []Kind{Video, Concert}

// Media is what ffprobe reports about a file. The zero value means "not probed yet".
type Media struct {
	Duration   time.Duration
	Width      int
	Height     int
	VideoCodec string
	AudioCodec string
}

// Item is one video file in the library.
type Item struct {
	Kind   Kind
	Artist string
	Title  string
	// Path is relative to the root folder of Kind, exactly as it is on disk.
	Path    string
	Size    int64
	ModTime time.Time
	Media   Media
}

// Snapshot is the library at one moment. It is never modified after it is published.
type Snapshot struct {
	Items []Item
	// Folders holds every artist folder, those without videos included.
	Folders  []ArtistFolder
	Problems map[Kind]string
	Scanning bool
}

// ItemsOf returns the items of one kind, in path order.
func (s Snapshot) ItemsOf(kind Kind) []Item {
	var found []Item
	for _, item := range s.Items {
		if item.Kind == kind {
			found = append(found, item)
		}
	}
	return found
}
