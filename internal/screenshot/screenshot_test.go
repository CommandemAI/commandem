package screenshot

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestIsScreenshot(t *testing.T) {
	cases := []struct {
		name, prefix string
		want         bool
	}{
		{"Screenshot 2026-06-21 at 4.19.26 PM.png", "Screenshot", true},
		{"Screen Shot 2020-01-02 at 1.00.00 PM.png", "Screenshot", true}, // legacy macOS
		{"screenshot-lower.jpg", "Screenshot", true},
		{"CleanShot 2026-06-21.png", "CleanShot", true}, // configured prefix
		{"Screenshot 2026.heic", "Screenshot", true},    // alt image ext
		{"vacation.png", "Screenshot", false},           // image, not a screenshot
		{"Screenshot notes.txt", "Screenshot", false},   // screenshot-named, not an image
		{"CleanShot 2026.png", "Screenshot", false},     // prefix mismatch, no marker
	}
	for _, c := range cases {
		if got := IsScreenshot(c.name, c.prefix); got != c.want {
			t.Errorf("IsScreenshot(%q, %q) = %v, want %v", c.name, c.prefix, got, c.want)
		}
	}
}

func TestRecent(t *testing.T) {
	dir := t.TempDir()
	// Three screenshots at increasing mtimes + one decoy non-screenshot.
	mk := func(name string, ageMin int) {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		mt := time.Now().Add(-time.Duration(ageMin) * time.Minute)
		if err := os.Chtimes(p, mt, mt); err != nil {
			t.Fatal(err)
		}
	}
	mk("Screenshot old.png", 30)
	mk("Screenshot mid.png", 20)
	mk("Screenshot new.png", 10)
	mk("notes.txt", 5) // newest by time, but not a screenshot

	got := Recent(dir, 10)
	if len(got) != 3 {
		t.Fatalf("Recent returned %d, want 3 (decoy excluded)", len(got))
	}
	// Newest-first.
	if filepath.Base(got[0].Path) != "Screenshot new.png" ||
		filepath.Base(got[2].Path) != "Screenshot old.png" {
		t.Errorf("order = %s..%s, want new..old",
			filepath.Base(got[0].Path), filepath.Base(got[2].Path))
	}
	// Limit honored.
	if lim := Recent(dir, 2); len(lim) != 2 {
		t.Errorf("Recent(dir, 2) = %d, want 2", len(lim))
	}
}

func TestRecentMissingDir(t *testing.T) {
	if got := Recent(filepath.Join(t.TempDir(), "nope"), 5); got != nil {
		t.Errorf("Recent(missing) = %v, want nil", got)
	}
}
