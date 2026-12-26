package library

import (
	"errors"
	"strings"
	"testing"

	"clipparr/internal/settings"
)

func TestSanitise(t *testing.T) {
	cases := map[string]string{
		`a/b\c*d:e?f"g<h>i|j`:  "a⧸b⧹c＊d：e？f＂g＜h＞i｜j",
		"  Numb \t  Encore \n": "Numb Encore",
		"Bad\x00\x07Name":      "BadName",
		"Perche\u0301":         "Perch\u00e9",
		"../etc":               "..⧸etc",
	}
	for input, want := range cases {
		if got, err := Sanitise(input); err != nil || got != want {
			t.Errorf("Sanitise(%q) = %q, %v; want %q", input, got, err, want)
		}
	}
	for _, input := range []string{"", "   ", ".", "..", "\x00"} {
		if _, err := Sanitise(input); !errors.Is(err, ErrEmptyName) {
			t.Errorf("Sanitise(%q): error %v, want ErrEmptyName", input, err)
		}
	}
}

func TestRelativePath(t *testing.T) {
	got, err := RelativePath(settings.DefaultNaming(), "Linkin Park", "Numb / Encore", 0, "mp4")
	if want := "Linkin Park/Linkin Park ~ Numb ⧸ Encore.mp4"; err != nil || got != want {
		t.Errorf("RelativePath = %q, %v; want %q", got, err, want)
	}

	long, err := RelativePath(settings.DefaultNaming(), "Artist", strings.Repeat("è", 300), 0, "webm")
	if err != nil {
		t.Fatal(err)
	}
	_, name, _ := strings.Cut(long, "/")
	if len(name) > maxNameBytes || len(name) < maxNameBytes-1 || !strings.HasSuffix(name, "è.webm") {
		t.Errorf("long name is %d bytes: %q", len(name), name)
	}

	if _, err := RelativePath(settings.DefaultNaming(), strings.Repeat("a", 260), "Title", 0, "mp4"); err == nil {
		t.Error("an artist too long for any title was accepted")
	}
}

func TestFold(t *testing.T) {
	if Fold("Perch\u00e9 NO") != Fold("perche\u0301 no") || Fold("Perché") != "perche" {
		t.Error("Fold does not ignore case and accents")
	}
}

func TestTitleFromName(t *testing.T) {
	cases := map[string]string{
		"Lenora - LENOLIVE - Arena 2008": "LENOLIVE - Arena 2008",
		"no separator":                       "no separator",
		"AC⧸DC ~ Live - Paris":               "Live - Paris",
		"Artist - Old ~ Name":                "Old ~ Name",
	}
	for input, want := range cases {
		if got := titleFromName(input); got != want {
			t.Errorf("titleFromName(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestNamingChoices(t *testing.T) {
	cases := []struct {
		naming settings.Naming
		year   int
		want   string
	}{
		{settings.Naming{ReplaceIllegal: true, Colon: "smart", Format: "{Artist} - {Title} ({Year})"}, 2003, "AC⧸DC/AC⧸DC - Live - Paris (2003).mp4"},
		{settings.Naming{ReplaceIllegal: true, Colon: "delete", Format: "{Artist} - {Title} ({Year})"}, 0, "AC⧸DC/AC⧸DC - Live Paris.mp4"},
		{settings.Naming{ReplaceIllegal: false, Colon: "smart", Format: "{Title}"}, 0, "ACDC/Live Paris.mp4"},
	}
	for _, tc := range cases {
		if got, err := RelativePath(tc.naming, "AC/DC", "Live: Paris", tc.year, "mp4"); err != nil || got != tc.want {
			t.Errorf("%+v: got %q, %v; want %q", tc.naming, got, err, tc.want)
		}
	}
	if got := WithExtension("A/A - B.mp4", "webm"); got != "A/A - B.webm" {
		t.Errorf("WithExtension = %q", got)
	}
}
