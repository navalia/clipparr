package connectors

import "testing"

func TestRemaster(t *testing.T) {
	for title, want := range map[string]string{
		"Numb - Remastered":           "Numb",
		"Heroes - 2017 Remaster":      "Heroes",
		"Song (Remastered 2011)":      "Song",
		"Africa - Remastered Version": "Africa",
		"The Remaster":                "The Remaster",
		"Numb - Live":                 "Numb - Live",
	} {
		if got := PlainTitle(title); got != want {
			t.Errorf("%q became %q", title, got)
		}
	}
}
