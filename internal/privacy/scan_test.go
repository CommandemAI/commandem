package privacy

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestPrivacyScanTrackedOnly convicts the mechanism behind the 2026-09-23
// audit: a full-tree walk spent the 2000-file budget inside .claude/worktrees
// (a second copy of the repository), so the preview reported credential
// findings and truncated=true for files that are not project source at all.
func TestPrivacyScanTrackedOnly(t *testing.T) {
	root := t.TempDir()
	write := func(rel, body string) {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("tracked.txt", "owner@example.com\n")
	write(".gitignore", "ignored.txt\n")
	write("ignored.txt", "ignored@example.com\n")
	write("untracked.txt", "untracked@example.com\n")
	write(".claude/worktrees/copy/leak.txt", "worktree@example.com\n")
	write("node_modules/pkg/index.js", "vendor@example.com\n")

	for _, argv := range [][]string{
		{"init"}, {"config", "user.email", "t@example.com"}, {"config", "user.name", "t"},
		{"add", "tracked.txt", ".gitignore"}, {"commit", "-m", "seed"},
	} {
		cmd := exec.Command("git", append([]string{"-C", root}, argv...)...)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Skipf("git unavailable for fixture: %v (%s)", err, out)
		}
	}

	scan, err := ScanProject(root, ProjectPolicy{}, ScanOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if scan.FilesScanned != 2 {
		t.Fatalf("scanned %d files, want the 2 tracked files only", scan.FilesScanned)
	}
	for _, finding := range scan.Findings {
		switch finding.Path {
		case "tracked.txt":
		default:
			t.Fatalf("finding escaped the tracked set: %+v", finding)
		}
	}
	if scan.Truncated {
		t.Fatal("a two-file tracked set must not report truncation")
	}
}

// A cap still reports truncation honestly on a tracked set.
func TestPrivacyScanTrackedTruncationStillReported(t *testing.T) {
	root := t.TempDir()
	for i := range 4 {
		name := filepath.Join(root, string(rune('a'+i))+".txt")
		if err := os.WriteFile(name, []byte("hello\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	scan, err := ScanProject(root, ProjectPolicy{}, ScanOptions{MaxFiles: 2})
	if err != nil {
		t.Fatal(err)
	}
	if scan.FilesScanned != 2 || !scan.Truncated {
		t.Fatalf("files=%d truncated=%v, want 2 and true", scan.FilesScanned, scan.Truncated)
	}
}

// Excluded directories never enter the walk fallback either.
func TestPrivacyScanWalkFallbackExcludesScratchTrees(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".claude", "worktrees", "copy"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".claude", "worktrees", "copy", "leak.txt"), []byte("x@y.com\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "main.go"), []byte("package main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	scan, err := ScanProject(root, ProjectPolicy{}, ScanOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if scan.FilesScanned != 1 {
		t.Fatalf("walk fallback scanned %d files, want 1", scan.FilesScanned)
	}
}
