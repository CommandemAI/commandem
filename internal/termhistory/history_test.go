package termhistory

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestSavedScrollbackRedactedAndCapped(t *testing.T) {
	s := Store{Root: filepath.Join(t.TempDir(), "history")}
	if err := s.Save("Demo", "/repo", strings.Repeat("a long line\n", 3000)+("token=ghp_"+"012345678901234567890123456789012345\n"), time.Now()); err != nil {
		t.Fatal(err)
	}
	path, text, _, err := s.Peek("Demo", "/repo", time.Now())
	if err != nil || path == "" || strings.Contains(text, "ghp_") || strings.Count(text, "\n") >= 2000 {
		t.Fatalf("unexpected clip; path=%t lines=%d err=%v", path != "", strings.Count(text, "\n"), err)
	}
}

func TestRestoreStripsEscapes(t *testing.T) {
	s := Store{Root: filepath.Join(t.TempDir(), "history")}
	now := time.Now()
	if err := s.Save("Demo", "/repo", "safe", now); err != nil {
		t.Fatal(err)
	}
	path, _, _, err := s.Peek("Demo", "/repo", now)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("cool\x1b]52;c;fixture\x07text"), 0600); err != nil {
		t.Fatal(err)
	}
	_, text, _, err := s.Peek("Demo", "/repo", now)
	if err != nil || text != "cooltext" {
		t.Fatalf("unsafe restore: %q %v", text, err)
	}
}

func TestRestoreIsOneShot(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("persistent terminal restore requires a Unix shell")
	}

	s := Store{Root: filepath.Join(t.TempDir(), "history")}
	now := time.Now()
	if err := s.Save("Demo", "/repo", "old output", now); err != nil {
		t.Fatal(err)
	}
	a, cleanup, err := s.RestorePrefix("Demo", "/repo", "aaaaaaaaaaaaaaaaaaaaaaaa", now)
	defer cleanup()
	if err != nil || len(a) == 0 {
		t.Fatalf("prefix missing: %v", err)
	}
	b, cleanup, err := s.RestorePrefix("Demo", "/repo", "bbbbbbbbbbbbbbbbbbbbbbbb", now)
	defer cleanup()
	if err != nil {
		t.Fatal(err)
	}
	for i, prefix := range [][]string{a, b} {
		out, err := exec.Command(prefix[0], append(prefix[1:], "/usr/bin/true")...).Output()
		if err != nil || strings.Contains(string(out), "old output") != (i == 0) {
			t.Fatalf("restore %d: %q %v", i, out, err)
		}
	}
}

func TestSavedScrollbackRetentionBounds(t *testing.T) {
	s := Store{Root: filepath.Join(t.TempDir(), "history")}
	now := time.Now()
	for i := range maxTabs + 1 {
		if err := s.Save("Demo", "/repo", "fixture line", now.Add(time.Duration(i)*time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	files, err := filepath.Glob(filepath.Join(s.dir("Demo", "/repo"), "tab-*.txt"))
	if err != nil || len(files) != maxTabs {
		t.Fatalf("tab cap: got %d files, err=%v", len(files), err)
	}
	path, _, _, err := s.Peek("Demo", "/repo", now.Add(lifetime+time.Minute))
	if err != nil || path != "" {
		t.Fatalf("expired restore surfaced: path=%t, err=%v", path != "", err)
	}
	files, err = filepath.Glob(filepath.Join(s.dir("Demo", "/repo"), "tab-*.txt"))
	if err != nil || len(files) != 0 {
		t.Fatalf("expired scrollback retained on restore: got %d files, err=%v", len(files), err)
	}
}

func TestRestoreUsesResolvedProjectRoot(t *testing.T) {
	root := t.TempDir()
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(root, alias); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	s := Store{Root: filepath.Join(t.TempDir(), "history")}
	now := time.Now()
	if err := s.Save("Demo", root, "fixture", now); err != nil {
		t.Fatal(err)
	}
	_, output, _, err := s.Peek("Demo", alias, now)
	if err != nil || output != "fixture" {
		t.Fatalf("alias did not find saved scrollback: %q %v", output, err)
	}
}

func TestRestoreBannerDescribesMaskingScope(t *testing.T) {
	s := Store{Root: filepath.Join(t.TempDir(), "history")}
	now := time.Now()
	if err := s.Save("Demo", "/repo", "fixture", now); err != nil {
		t.Fatal(err)
	}
	prefix, cleanup, err := s.RestorePrefix("Demo", "/repo", "cccccccccccccccccccccccc", now)
	defer cleanup()
	if err != nil || len(prefix) == 0 {
		t.Fatalf("missing restore: %v", err)
	}
	body, err := os.ReadFile(prefix[len(prefix)-1])
	if err != nil || !strings.Contains(string(body), "Known secret formats were masked") {
		t.Fatalf("restore banner overclaims masking: %q %v", body, err)
	}
}
