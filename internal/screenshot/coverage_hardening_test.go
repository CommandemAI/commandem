package screenshot

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

// The coverage baseline left path resolution untested. These cases isolate
// HOME and preferences so discovery never reads the user's screenshot settings.
func isolateScreenshotState(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("PATH", t.TempDir()) // No defaults executable: use the documented fallback.
	return home
}

func TestPathResolutionHardening(t *testing.T) {
	home := isolateScreenshotState(t)
	for _, tc := range []struct{ input, want string }{
		{"~", home},
		{"~/Pictures/screenshots", filepath.Join(home, "Pictures", "screenshots")},
		{"~/", home},
		{"~another/Pictures", "~another/Pictures"},
		{"relative/Pictures", "relative/Pictures"},
		{"/absolute/Pictures", "/absolute/Pictures"},
		{"", ""},
	} {
		t.Run(tc.input, func(t *testing.T) {
			if got := expandTilde(tc.input); got != tc.want {
				t.Errorf("expandTilde(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
	for _, sub := range []string{"", "Desktop", "Pictures/screenshots"} {
		if got, want := defaultDir(sub), filepath.Join(home, sub); got != want {
			t.Errorf("defaultDir(%q) = %q, want %q", sub, got, want)
		}
	}
	t.Setenv("HOME", "")
	if _, err := os.UserHomeDir(); err == nil {
		t.Fatal("empty HOME must exercise the unavailable-home fallback")
	}
	for _, sub := range []string{"", "Desktop"} {
		if got := defaultDir(sub); got != sub {
			t.Errorf("defaultDir(%q) without HOME = %q", sub, got)
		}
	}
	if got := expandTilde("~/Pictures"); got != "~/Pictures" {
		t.Errorf("expandTilde without HOME = %q, want unchanged path", got)
	}
}

func TestScreenshotFilteringHardening(t *testing.T) {
	isolateScreenshotState(t)
	for _, tc := range []struct {
		name, prefix string
		want         bool
	}{
		{"capture.PNG", "CAPTURE", true},
		{"capture.JPG", "capture", true},
		{"capture.JPEG", "capture", true},
		{"Screenshot.HEIC", "", true},
		{"Screen Shot.TIFF", "", true},
		{"archived SCREENSHOT.GIF", "other", true},
		{"photo.png", "", false},
		{"capture.png.backup", "capture", false},
		{"Screenshot", "", false},
		{"Screenshot.svg", "", false},
		{"capture.txt", "capture", false},
		{"precapture.png", "capture", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsScreenshot(tc.name, tc.prefix); got != tc.want {
				t.Errorf("IsScreenshot(%q, %q) = %v, want %v", tc.name, tc.prefix, got, tc.want)
			}
		})
	}
}

func TestRecentFilesystemHardening(t *testing.T) {
	isolateScreenshotState(t)
	if got := NamePrefix(); got != "Screenshot" {
		t.Fatalf("unavailable preferences prefix = %q, want Screenshot", got)
	}
	dir := t.TempDir()
	write := func(name string, seconds int64) Shot {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte("fixture"), 0o600); err != nil {
			t.Fatal(err)
		}
		stamp := time.Unix(seconds, 0)
		if err := os.Chtimes(path, stamp, stamp); err != nil {
			t.Fatal(err)
		}
		return Shot{Path: path, ModTime: seconds}
	}
	// Lexical order differs from modification order; newer decoys must be ignored.
	old := write("Screenshot A.PNG", 100)
	newest := write("Screen Shot Z.jpeg", 300)
	middle := write("archived screenshot.gif", 200)
	write("vacation.png", 400)
	write("Screenshot notes.txt", 500)
	if err := os.Mkdir(filepath.Join(dir, "Screenshot folder.png"), 0o700); err != nil {
		t.Fatal(err)
	}
	all := []Shot{newest, middle, old}
	for _, tc := range []struct {
		name string
		n    int
		want []Shot
	}{
		{"unlimited zero", 0, all},
		{"unlimited negative", -1, all},
		{"one", 1, all[:1]},
		{"two", 2, all[:2]},
		{"exact", 3, all},
		{"above count", 10, all},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := Recent(dir, tc.n); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("Recent(%d) = %#v, want %#v", tc.n, got, tc.want)
			}
		})
	}
	for _, path := range []string{t.TempDir(), filepath.Join(dir, "missing"), old.Path} {
		if got := Recent(path, 5); len(got) != 0 {
			t.Errorf("Recent(%q) = %#v, want no screenshots", path, got)
		}
	}
	// A refreshed discovery reflects deletion and creation, without cached entries.
	if err := os.Remove(newest.Path); err != nil {
		t.Fatal(err)
	}
	replacement := write("Screenshot replacement.tiff", 600)
	if got, want := Recent(dir, 2), []Shot{replacement, middle}; !reflect.DeepEqual(got, want) {
		t.Errorf("Recent after filesystem changes = %#v, want %#v", got, want)
	}
}
