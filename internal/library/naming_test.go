package library

import (
	"errors"
	"strings"
	"testing"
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
	got, err := RelativePath("Linkin Park", "Numb / Encore", "mp4")
	if want := "Linkin Park/Linkin Park - Numb ⧸ Encore.mp4"; err != nil || got != want {
		t.Errorf("RelativePath = %q, %v; want %q", got, err, want)
	}

	long, err := RelativePath("Artist", strings.Repeat("è", 300), "webm")
	if err != nil {
		t.Fatal(err)
	}
	_, name, _ := strings.Cut(long, "/")
	if len(name) > maxNameBytes || len(name) < maxNameBytes-1 || !strings.HasSuffix(name, "è.webm") {
		t.Errorf("long name is %d bytes: %q", len(name), name)
	}

	if _, err := RelativePath(strings.Repeat("a", 260), "Title", "mp4"); err == nil {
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
	}
	for input, want := range cases {
		if got := titleFromName(input); got != want {
			t.Errorf("titleFromName(%q) = %q, want %q", input, got, want)
		}
	}
}
