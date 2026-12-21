package domain

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestResolveRejectsTraversalAndSymlinks(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "escape")); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"../escape", "/etc/passwd", "escape/x"} {
		if _, err := Confined(root, p); err == nil {
			t.Fatalf("accepted escape %q", p)
		}
	}
	if _, err := Confined(root, "artist/song.mp3"); err != nil {
		t.Fatal(err)
	}
}
func TestCleanupPreservesQualifiers(t *testing.T) {
	r := Recipe{CleanupRules: []string{"promotional_suffix", "matching_artist_prefix", "whitespace"}}
	a, title := Clean("Artist", "Artist - Song (Live) [Official Music Video]", r.CleanupRules)
	if a != "Artist" || title != "Song (Live)" {
		t.Fatalf("got %q / %q", a, title)
	}
}
func TestMonthlyScheduleRetainsAnchor(t *testing.T) {
	first := time.Date(2024, 1, 31, 10, 0, 0, 0, time.UTC)
	next := NextCheck(first, first, "monthly")
	if next.Day() != 29 {
		t.Fatal(next)
	}
	next = NextCheck(first, next, "monthly")
	if next.Month() != 3 || next.Day() != 31 {
		t.Fatal(next)
	}
}
func TestTempExpiryUsesCompletion(t *testing.T) {
	done := time.Now()
	if Expired(done, done.Add(71*time.Hour)) {
		t.Fatal("expired early")
	}
	if !Expired(done, done.Add(72*time.Hour)) {
		t.Fatal("not expired")
	}
}
func TestTemplateRejectsExpressions(t *testing.T) {
	r := Recipe{FilenameTemplate: "%(artist)s - %(title)s.%(ext)s"}
	got, err := Render(r, MediaItem{Title: "A/B", Uploader: "U"}, "mp3")
	if err != nil || got.Filename != "U - A_B.mp3" {
		t.Fatalf("%+v %v", got, err)
	}
	r.FilenameTemplate = "%(title)j"
	if _, err = Render(r, MediaItem{}, "mp3"); err == nil {
		t.Fatal("accepted arbitrary expression")
	}
}
