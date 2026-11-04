package screenshot

import (
	"context"
	"errors"
	"github.com/CommandemAI/commandem/internal/support"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// fakeDefaults answers `defaults read com.apple.screencapture <key>` from a map.
func fakeDefaults(m map[string]string) Runner {
	return func(_ context.Context, name string, args ...string) ([]byte, error) {
		if name != "defaults" || len(args) != 3 {
			return nil, errors.New("unexpected command")
		}
		if v, ok := m[args[2]]; ok {
			return []byte(v + "\n"), nil
		}
		return nil, errors.New("does not exist")
	}
}

func TestReadSettingsPrecedence(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	cases := []struct {
		name    string
		m       map[string]string
		wantDir string
		wantKey string
	}{
		{"screenshot key wins", map[string]string{"location-screenshot": "~/A", "location": "~/B"}, filepath.Join(home, "A"), "location-screenshot"},
		{"location fallback", map[string]string{"location": "~/B"}, filepath.Join(home, "B"), "location"},
		{"desktop default", map[string]string{}, filepath.Join(home, "Desktop"), "default"},
		{"recording key ignored", map[string]string{"location-screenrecording": "~/R"}, filepath.Join(home, "Desktop"), "default"},
	}
	for _, c := range cases {
		s := ReadSettings(fakeDefaults(c.m))
		if s.Dir != c.wantDir || s.Key != c.wantKey {
			t.Errorf("%s: got %q/%q want %q/%q", c.name, s.Dir, s.Key, c.wantDir, c.wantKey)
		}
		if !s.TargetIsFile || s.Warning != "" {
			t.Errorf("%s: unset target must mean file, got %+v", c.name, s)
		}
	}
}

func TestReadSettingsTarget(t *testing.T) {
	s := ReadSettings(fakeDefaults(map[string]string{"location": "/x", "target-screenshot": "clipboard"}))
	if s.TargetIsFile || s.Target != "clipboard" || s.Warning == "" {
		t.Fatalf("clipboard target must be flagged: %+v", s)
	}
	s = ReadSettings(fakeDefaults(map[string]string{"location": "/x", "target-screenshot": "file"}))
	if !s.TargetIsFile || s.Warning != "" {
		t.Fatalf("file target must be clean: %+v", s)
	}
}

func TestMergeDedupesAndLabels(t *testing.T) {
	d := t.TempDir()
	a := filepath.Join(d, "a.png")
	b := filepath.Join(d, "b.png")
	for _, p := range []string{a, b} {
		os.WriteFile(p, []byte("x"), 0o600)
	}
	folder := []Shot{{Path: a, ModTime: 10, Source: SourceFolder}}
	spot := []Shot{{Path: a, ModTime: 10, Source: SourceSpotlight}, {Path: b, ModTime: 20, Source: SourceSpotlight}}
	got := Merge(folder, spot)
	if len(got) != 2 || got[0].Path != b || got[1].Source != SourceBoth || got[0].Source != SourceSpotlight {
		t.Fatalf("bad merge: %+v", got)
	}
}

func TestAnnouncerOncePerPathAcrossSources(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, "x.png")
	os.WriteFile(p, []byte("x"), 0o600)
	start := time.Unix(1000, 0)
	an := NewAnnouncer(start)
	if n := an.Observe([]Shot{{Path: p, ModTime: 1005, Source: SourceFolder}}); len(n) != 1 {
		t.Fatalf("first sight must announce: %v", n)
	}
	if n := an.Observe([]Shot{{Path: p, ModTime: 1005, Source: SourceSpotlight}}); len(n) != 0 {
		t.Fatalf("second source must be silent: %v", n)
	}
	if n := an.Observe([]Shot{{Path: filepath.Join(d, "old.png"), ModTime: 999}}); len(n) != 0 {
		t.Fatalf("pre-start file must not announce: %v", n)
	}
}

func TestSpotlightFailureIsUnavailable(t *testing.T) {
	fail := func(context.Context, string, ...string) ([]byte, error) {
		return nil, errors.New("exec: mdfind: not found")
	}
	_, err := SpotlightSince(context.Background(), fail, time.Now())
	if !errors.Is(err, ErrSpotlightUnavailable) {
		t.Fatalf("want ErrSpotlightUnavailable, got %v", err)
	}
}

func TestParseMdfindKeepsExistingImagesOnly(t *testing.T) {
	d := t.TempDir()
	img := filepath.Join(d, "renamed-thing.png")
	txt := filepath.Join(d, "notes.txt")
	os.WriteFile(img, []byte("x"), 0o600)
	os.WriteFile(txt, []byte("x"), 0o600)
	out := []byte(img + "\n" + txt + "\n" + filepath.Join(d, "gone.png") + "\n\n")
	got := parseMdfind(out)
	if len(got) != 1 || got[0].Path != img || got[0].Source != SourceSpotlight {
		t.Fatalf("got %+v", got)
	}
}

func TestModeSelection(t *testing.T) {
	for mode, want := range map[string][2]bool{
		SourceBoth: {true, true}, ModeOff: {false, false}, SourceFolder: {true, false}, SourceSpotlight: {false, true}, "junk": {true, true},
	} {
		if UseFolder(mode) != want[0] || UseSpotlight(mode) != want[1] {
			t.Errorf("%s: folder=%v spotlight=%v", mode, UseFolder(mode), UseSpotlight(mode))
		}
	}
}

func TestSourcesPrefDegrades(t *testing.T) {
	// lives here to keep the screenshot contract in one place
	for in, want := range map[string]string{"": "folder+spotlight", "folder": "folder", " Spotlight ": "spotlight", "OFF": "off", "nonsense": "folder+spotlight"} {
		if got := support.ScreenshotSourcesOrDefault(in); got != want {
			t.Errorf("%q -> %q want %q", in, got, want)
		}
	}
}
