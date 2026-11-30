package workbench

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestObserveReportsRewrittenBranchLandedByContent(t *testing.T) {
	repo := newRepo(t)
	run(t, repo, "checkout", "-q", "-b", "work")
	if err := os.WriteFile(filepath.Join(repo, "w.txt"), []byte("work\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(t, repo, "add", "-A")
	run(t, repo, "commit", "-q", "-m", "work")
	run(t, repo, "checkout", "-q", "main")
	run(t, repo, "cherry-pick", "-x", "work")

	s, err := Observe(repo, "work", "main")
	if err != nil {
		t.Fatal(err)
	}
	if s.Ahead != 0 || s.LandedBy == "" || !strings.Contains(s.Summary(), "landed by content as "+s.LandedBy) {
		t.Errorf("state = %+v summary %q, want landed by content", s, s.Summary())
	}
	if n, err := Ahead(repo, "work", "main"); err != nil || n != 0 {
		t.Errorf("Ahead = %d, %v, want 0", n, err)
	}
	if a, err := DecideLand(s); err != nil || !a.NoOp {
		t.Errorf("DecideLand = %+v, %v, want NoOp", a, err)
	}
}
