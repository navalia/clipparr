package discover

import (
	"context"
	"slices"

	"clipparr/internal/connectors"
	"clipparr/internal/library"
)

// songTab lists what Spotify has of an artist. Its songs are searched as music videos.
const songTab library.Kind = "song"

// songRequests is how many searches make one page of the Songs tab.
const songRequests = 5

// songs lists the songs of an artist, one per title, from the first pages of results.
// On error it returns what was read before it.
func songs(ctx context.Context, spotify *connectors.Spotify, artist string, pages int) (Listing, error) {
	var (
		listing Listing
		entries entrySet
		err     error
	)
	wanted := library.Fold(artist)
read:
	for listing.Pages < pages {
		for range songRequests {
			var found []connectors.Song
			var total int
			if found, total, err = spotify.Songs(ctx, artist, listing.Read); err != nil {
				break read
			}
			listing.Total = total
			listing.Read = min(listing.Read+connectors.SongPage, total)
			for _, song := range found {
				// The search is loose: it also finds other artists with a similar name.
				if slices.ContainsFunc(song.Artists, func(name string) bool { return library.Fold(name) == wanted }) {
					title := connectors.PlainTitle(song.Title)
					entries.add(title, title, song.Year)
				}
			}
			if listing.Read >= total {
				break
			}
		}
		listing.Pages++
		if listing.Read >= listing.Total {
			break
		}
	}
	listing.Entries = entries.sorted()
	return listing, err
}
