package system

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// fakeYtDlp reports a version; "-U" rewrites it with the body given.
func fakeYtDlp(t *testing.T, path, version, update string) {
	t.Helper()
	script := fmt.Sprintf("#!/bin/sh\ncase \"$2\" in\n--version) echo %s ;;\n-U) %s ;;\nesac\n", version, update)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestYtDlp(t *testing.T) {
	bundled, config := filepath.Join(t.TempDir(), "yt-dlp"), t.TempDir()
	own := filepath.Join(config, "bin", "yt-dlp")
	expect := func(y *YtDlp, want string) {
		t.Helper()
		if current, problem, _ := y.Status(); current != want || problem != "" || y.Path() != own {
			t.Fatalf("got %q at %s (%s), want %q", current, y.Path(), problem, want)
		}
	}
	ctx := context.Background()

	fakeYtDlp(t, bundled, "2026.01.01", "exit 0")
	expect(PrepareYtDlp(ctx, bundled, config), "2026.01.01")

	// A copy updated since is kept; a rebuilt image with a newer one replaces it.
	fakeYtDlp(t, own, "2026.02.01", "exit 0")
	expect(PrepareYtDlp(ctx, bundled, config), "2026.02.01")
	fakeYtDlp(t, bundled, "2026.03.01", "exit 0")
	expect(PrepareYtDlp(ctx, bundled, config), "2026.03.01")

	if err := os.WriteFile(own, []byte("broken"), 0o755); err != nil {
		t.Fatal(err)
	}
	expect(PrepareYtDlp(ctx, bundled, config), "2026.03.01")

	// An update that leaves a binary that cannot start is undone.
	fakeYtDlp(t, own, "2026.04.01", `echo broken > "$0"; echo Updated`)
	y := PrepareYtDlp(ctx, bundled, config)
	if result := y.Update(ctx); !result.Failed {
		t.Errorf("a broken update was accepted: %+v", result)
	}
	expect(y, "2026.03.01")

	fakeYtDlp(t, own, "2026.04.01", "echo 'yt-dlp is up to date'")
	y = PrepareYtDlp(ctx, bundled, config)
	if result := y.Update(ctx); result.Failed || result.Message != "yt-dlp is up to date" {
		t.Errorf("update: %+v", result)
	}

	// Without a writable config folder the bundled binary still works.
	y = PrepareYtDlp(ctx, bundled, bundled)
	if current, problem, _ := y.Status(); y.Path() != bundled || current != "2026.03.01" || problem == "" || y.Updatable() {
		t.Errorf("fallback: %s %q %q", y.Path(), current, problem)
	}
}

func TestLogKeepsTheLatest(t *testing.T) {
	log := NewLog(slog.DiscardHandler, 2)
	logger := slog.New(log)
	// DiscardHandler is disabled, so the lines go through Handle directly.
	for _, message := range []string{"one", "two", "three"} {
		logger.Handler().Handle(context.Background(), slog.NewRecord(time.Time{}, slog.LevelWarn, message, 0))
	}
	entries := log.Entries(slog.LevelWarn)
	if len(entries) != 2 || entries[0].Text != "three" || entries[1].Text != "two" {
		t.Errorf("entries: %+v", entries)
	}
	if len(log.Entries(slog.LevelError)) != 0 {
		t.Error("the level filter does nothing")
	}
}
