package add

import (
	"html/template"
	"net/url"

	"clipparr/internal/library"
)

// Query is the address query that opens Add New searching for a video whose artist and
// title are already known, encoded.
func Query(kind library.Kind, artist, title string) template.URL {
	return template.URL(url.Values{"q": {artist + " " + title}, "kind": {string(kind)}, "artist": {artist}, "title": {title}}.Encode())
}
