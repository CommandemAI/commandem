package longrun

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLastProgress(t *testing.T) {
	tests := []struct {
		name, content, re string
		wantN             int
		wantOK            bool
	}{
		{"single match", "window 5 done", `window (\d+) done`, 5, true},
		{"last of many", "window 1 done\nwindow 2 done\nwindow 12 done",
			`window (\d+) done`, 12, true},
		{"no match", "nothing here", `window (\d+) done`, 0, false},
		{"bad regex", "x", `window (\d+ done`, 0, false},
		{"no capture group", "window 5 done", `window \d+ done`, 0, false},
		{"non-numeric capture", "window abc done", `window (\w+) done`, 0, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			n, ok := lastProgress(tc.content, tc.re)
			if n != tc.wantN || ok != tc.wantOK {
				t.Errorf("lastProgress = (%d,%v), want (%d,%v)",
					n, ok, tc.wantN, tc.wantOK)
			}
		})
	}
}

func TestReadTail(t *testing.T) {
	path := filepath.Join(t.TempDir(), "log.txt")
	content := "0123456789abcdefghij"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	t.Run("limit larger than file returns whole file", func(t *testing.T) {
		got, err := readTail(path, 1000)
		if err != nil || got != content {
			t.Errorf("got (%q,%v), want (%q,nil)", got, err, content)
		}
	})
	t.Run("limit smaller returns tail", func(t *testing.T) {
		got, err := readTail(path, 5)
		if err != nil || got != "fghij" {
			t.Errorf("got (%q,%v), want (\"fghij\",nil)", got, err)
		}
	})
	t.Run("missing file errors", func(t *testing.T) {
		if _, err := readTail(filepath.Join(t.TempDir(), "nope"), 10); err == nil {
			t.Error("expected error for missing file")
		}
	})
}

func TestFindLatestLog(t *testing.T) {
	dir := t.TempDir()
	logsDir := filepath.Join(dir, "results")
	if err := os.MkdirAll(logsDir, 0o755); err != nil {
		t.Fatal(err)
	}

	older := filepath.Join(logsDir, "run_001.log")
	newer := filepath.Join(logsDir, "run_002.log")
	if err := os.WriteFile(older, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(newer, []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Force newer to have a later mtime.
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(older, old, old); err != nil {
		t.Fatal(err)
	}

	got, err := findLatestLog(dir, "results/*.log")
	if err != nil {
		t.Fatalf("findLatestLog: %v", err)
	}
	if got != newer {
		t.Errorf("got %q, want %q (most recently modified)", got, newer)
	}

	t.Run("no match returns empty", func(t *testing.T) {
		got, err := findLatestLog(dir, "nonexistent/*.log")
		if err != nil || got != "" {
			t.Errorf("got (%q,%v), want (\"\",nil)", got, err)
		}
	})

	// A glob can match a dangling symlink (the name exists, the target
	// doesn't); os.Stat follows the link and errors, and that candidate
	// must be skipped rather than crashing or winning as "latest".
	t.Run("dangling symlink glob match is skipped", func(t *testing.T) {
		symDir := t.TempDir()
		real := filepath.Join(symDir, "run_real.log")
		if err := os.WriteFile(real, []byte("real"), 0o644); err != nil {
			t.Fatal(err)
		}
		dangling := filepath.Join(symDir, "run_dangling.log")
		if err := os.Symlink(filepath.Join(symDir, "nonexistent-target"), dangling); err != nil {
			t.Fatal(err)
		}
		got, err := findLatestLog(symDir, "*.log")
		if err != nil {
			t.Fatalf("findLatestLog: %v", err)
		}
		if got != real {
			t.Errorf("got %q, want %q (dangling symlink must be skipped)", got, real)
		}
	})

	// An ABSOLUTE log_glob is used as-is (not joined to working_dir), so a job
	// whose log lives outside the repo (a /tmp scratch log) is trackable. The
	// working_dir passed here is deliberately unrelated to the log's location.
	t.Run("absolute log_glob ignores working_dir", func(t *testing.T) {
		ext := t.TempDir()
		logp := filepath.Join(ext, "train-1m.log")
		if err := os.WriteFile(logp, []byte("iter 5/10\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		got, err := findLatestLog("/some/unrelated/repo", filepath.Join(ext, "train-*.log"))
		if err != nil || got != logp {
			t.Errorf("absolute glob: got (%q,%v), want (%q,nil)", got, err, logp)
		}
	})
}
