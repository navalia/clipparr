package add

import (
	"html/template"
	"net/url"

	"clipparr/internal/library"
)

// Query is the address query that opens Add New searching YouTube for a song, encoded.
// The dialog reads artist and title from the chosen video, not from here.
func Query(kind library.Kind, artist, title string) template.URL {
	return template.URL(url.Values{"q": {artist + " " + title}, "kind": {string(kind)}}.Encode())
}
