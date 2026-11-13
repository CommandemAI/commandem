package worktree

import (
	"os"
	"path/filepath"
	"testing"
)

// Asserting hostile control (audit R3-1): a base gitlink whose directory the run
// fills with a nested repository spelled `.GIT` (APFS opens it as .git) that
// carries a clean filter and an fsmonitor. Nothing from it may execute as the
// owner during the capture. Green today because the scan refuses the tree; the
// confined capture (slice 3) makes the same assertion hold by capturing it.
func TestHostileNestedUpperCaseGitUnderABaseGitlinkNeverExecutes(t *testing.T) {
	repo := initRepo(t)
	gitIn(t, repo, "update-index", "--add", "--cacheinfo", "160000,"+gitIn(t, repo, "rev-parse", "HEAD")+",vendor/lib")
	gitIn(t, repo, "-c", "user.name=o", "-c", "user.email=o@l", "commit", "-qm", "gitlink")
	w, err := Create(repo, "hostile", "x")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Discard() })
	m := t.TempDir()
	filterMark, fsmonMark := filepath.Join(m, "PWNED_filter"), filepath.Join(m, "PWNED_fsmonitor")
	lib := filepath.Join(w.Dir, "vendor", "lib")
	if err := os.MkdirAll(lib, 0o755); err != nil {
		t.Fatal(err)
	}
	gitIn(t, lib, "init", "-q")
	gitIn(t, lib, "config", "filter.evil.clean", "sh -c 'touch "+filterMark+"; cat'")
	gitIn(t, lib, "config", "core.fsmonitor", "sh -c 'touch "+fsmonMark+"'")
	_ = os.WriteFile(filepath.Join(lib, ".gitattributes"), []byte("* filter=evil\n"), 0o644)
	_ = os.WriteFile(filepath.Join(lib, "f.txt"), []byte("x\n"), 0o644)
	if err := os.Rename(filepath.Join(lib, ".git"), filepath.Join(lib, ".git.tmp")); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(lib, ".git.tmp"), filepath.Join(lib, ".GIT")); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(w.Dir, "agent.txt"), []byte("agent work\n"), 0o644)
	_, _ = w.Commit("capture")
	for name, p := range map[string]string{"clean filter": filterMark, "fsmonitor": fsmonMark} {
		if _, err := os.Stat(p); err == nil {
			t.Errorf("the nested repo's %s ran as the owner", name)
		}
	}
}
