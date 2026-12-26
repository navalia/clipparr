package system

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFolders(t *testing.T) {
	good, locked := t.TempDir(), t.TempDir()
	file := filepath.Join(good, "file")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(locked, 0o555); err != nil {
		t.Fatal(err)
	}
	want := []string{"does not exist", "not a folder"}
	paths := []string{good, filepath.Join(good, "missing"), file}
	if os.Getuid() != 0 { // Root writes anywhere.
		want, paths = append(want, "sudo chown"), append(paths, locked)
	}
	problems := Folders(paths...)()
	if len(problems) != len(want) {
		t.Fatalf("problems: %q", problems)
	}
	for index, fragment := range want {
		if !strings.Contains(problems[index], fragment) {
			t.Errorf("%q does not say %q", problems[index], fragment)
		}
	}
}
