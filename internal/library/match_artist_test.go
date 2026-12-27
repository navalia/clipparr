package library

import "testing"

func TestResembles(t *testing.T) {
	snapshot := Snapshot{Folders: []ArtistFolder{{Name: "The Zen Circus"}, {Name: "Linkin Park"}, {Name: "AC⧸DC"}, {Name: "Muse"}}}
	for name, want := range map[string]struct {
		found Resemblance
		like  string
	}{
		"linkin park":            {KnownArtist, "Linkin Park"},
		"AC/DC":                  {KnownArtist, "AC⧸DC"},
		"Zen Circus":             {SimilarArtist, "The Zen Circus"},
		"LinkinPark":             {SimilarArtist, "Linkin Park"},
		"Linkin Prak":            {SimilarArtist, "Linkin Park"},
		"Linkin Park feat. Jayz": {SimilarArtist, "Linkin Park"},
		"Mina":                   {NewArtist, ""},
		"Subsonica":              {NewArtist, ""},
		"":                       {NewArtist, ""},
	} {
		if found, like := snapshot.Resembles(name); found != want.found || like != want.like {
			t.Errorf("%q: %d %q", name, found, like)
		}
	}
}
