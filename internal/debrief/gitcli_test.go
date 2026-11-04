package debrief

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@e.com", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@e.com")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func TestGitCLIAgainstRealRepo(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q", "-b", "main")
	write := func(rel, body string) {
		p := filepath.Join(dir, rel)
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("commandem.toml", "[[mission]]\nid = \"m-aaaaaaaa\"\ntitle = \"T\"\nstatus = \"now\"\n")
	write("a.go", "package a\n")
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "-m", "base")
	wt := filepath.Join(t.TempDir(), "wt")
	gitIn(t, dir, "worktree", "add", "-q", "-b", "agent/x", wt)
	write2 := func(rel, body string) { _ = os.WriteFile(filepath.Join(wt, rel), []byte(body), 0o644) }
	write2("commandem.toml", "[[mission]]\nid = \"m-aaaaaaaa\"\ntitle = \"T\"\nstatus = \"done\"\n")
	write2("new file with space.go", "package b\nvar x = 1\n")
	gitIn(t, wt, "add", "-A")
	gitIn(t, wt, "commit", "-q", "-m", "work")

	g := GitCLI{Dir: dir}
	if ok, err := g.BranchExists("agent/x"); err != nil || !ok {
		t.Fatalf("exists %v %v", ok, err)
	}
	if ok, _ := g.BranchExists("agent/nope"); ok {
		t.Fatal("phantom branch")
	}
	if g.HeadName() != "main" {
		t.Fatalf("head %q", g.HeadName())
	}
	base, merged, err := g.Base("agent/x")
	if err != nil || merged || len(base) < 40 {
		t.Fatalf("base %q merged=%v err=%v", base, merged, err)
	}
	files, err := g.Numstat(base, "agent/x")
	if err != nil || len(files) != 2 {
		t.Fatalf("numstat %v %v", files, err)
	}
	got := map[string]FileStat{}
	for _, f := range files {
		got[f.Path] = f
	}
	if got["new file with space.go"].Insertions != 2 || got["commandem.toml"].Deletions != 1 {
		t.Fatalf("%+v", got)
	}
	data, found, err := g.Show(base, "commandem.toml")
	if err != nil || !found || !strings.Contains(string(data), `"now"`) {
		t.Fatalf("show base: %q %v %v", data, found, err)
	}
	data, found, _ = g.Show("agent/x", "commandem.toml")
	if !found || !strings.Contains(string(data), `"done"`) {
		t.Fatalf("show branch: %q", data)
	}
	if _, found, _ := g.Show("agent/x", "missing.txt"); found {
		t.Fatal("missing file reported found")
	}
	if s := missionStatusOrEmpty(t, g, base); s != "now" {
		t.Fatalf("status %q", s)
	}
	// live worktree: clean, then dirty
	if g.WorktreeDirty("agent/x") != "no" {
		t.Fatal("expected clean")
	}
	write2("stray.txt", "x")
	if g.WorktreeDirty("agent/x") != "yes" {
		t.Fatal("expected dirty")
	}
	if g.WorktreeDirty("agent/nope") != "unknown" {
		t.Fatal("no worktree should be unknown")
	}
}

func missionStatusOrEmpty(t *testing.T, g GitCLI, rev string) string {
	data, _, _ := g.Show(rev, "commandem.toml")
	s, _ := missionStatusIn(data, "m-aaaaaaaa")
	return s
}

// Seed run 1793828461: an isolated run commits its work onto a branch and
// removes the worktree, so the branch exists with no checkout. left_dirty read
// "unknown" for that, the normal finished shape. It now reads no_checkout: no
// checkout of the branch remains. It is not "no", which would claim the
// worktree was clean when it went away. A branch that does not exist
// at all stays unknown.
func TestWorktreeDirtyBranchWithNoCheckoutIsClean(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q", "-b", "main")
	if err := os.WriteFile(filepath.Join(dir, "a.go"), []byte("package a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "-m", "base")
	gitIn(t, dir, "branch", "agent/done")
	g := GitCLI{Dir: dir}
	if got := g.WorktreeDirty("agent/done"); got != "no_checkout" {
		t.Fatalf("branch with no checkout = %q, want no_checkout (not no: that claims a clean tree)", got)
	}
	if got := g.WorktreeDirty("agent/nope"); got != "unknown" {
		t.Fatalf("missing branch = %q, want unknown", got)
	}
}
