package playstore

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	c := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.invalid", "-c", "commit.gpgsign=false"}, args...)...)
	c.Dir = dir
	out, err := c.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func TestStaleness(t *testing.T) {
	repo := t.TempDir()
	git(t, repo, "init", "-q")
	ui := filepath.Join(repo, "android/app/src/main/kotlin/app/commandem/android/ui")
	os.MkdirAll(ui, 0o755)
	os.WriteFile(filepath.Join(ui, "A.kt"), []byte("a"), 0o644)
	git(t, repo, "add", ".")
	git(t, repo, "commit", "-qm", "ui")
	base := git(t, repo, "rev-parse", "HEAD")

	// Unrelated change after the capture does not make it stale.
	os.WriteFile(filepath.Join(repo, "README"), []byte("x"), 0o644)
	git(t, repo, "add", ".")
	git(t, repo, "commit", "-qm", "docs")
	if r := CheckStale(repo, base); r.Stale {
		t.Fatalf("unrelated change flagged stale: %+v", r)
	}
	// A UI change after the capture does.
	os.WriteFile(filepath.Join(ui, "A.kt"), []byte("b"), 0o644)
	git(t, repo, "add", ".")
	git(t, repo, "commit", "-qm", "ui change")
	r := CheckStale(repo, base)
	if !r.Stale || len(r.Changes) != 1 || !strings.Contains(r.Reason, "1 commit") {
		t.Fatalf("ui change must be stale: %+v", r)
	}
	if r := CheckStale(repo, git(t, repo, "rev-parse", "HEAD")); r.Stale {
		t.Fatalf("capture at HEAD stale: %+v", r)
	}
	if r := CheckStale(repo, "deadbeefdeadbeefdeadbeefdeadbeefdeadbeef"); !r.Stale || !strings.Contains(r.Reason, "not in this repository") {
		t.Fatalf("unknown commit must be stale: %+v", r)
	}
}
