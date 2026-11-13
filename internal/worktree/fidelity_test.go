package worktree

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/sandbox"
)

func fidelityRepo(t *testing.T) string {
	t.Helper()
	repo, _ := filepath.EvalSymlinks(t.TempDir())
	gateGit(t, repo, "init", "-q", "-b", "main")
	for p, b := range map[string]string{"a.txt": "a\n", "gen.txt": "generated\n", "keep/k.txt": "k\n", "other/o.txt": "o\n"} {
		_ = os.MkdirAll(filepath.Dir(filepath.Join(repo, p)), 0o755)
		_ = os.WriteFile(filepath.Join(repo, p), []byte(b), 0o644)
	}
	gateGit(t, repo, "add", "-A")
	gateGit(t, repo, "commit", "-qm", "base")
	return repo
}

// Re-check 2: through the real caller, a sparse-checkout primary must not make
// the capture delete every out-of-cone file from the run's branch.
func TestCommitOnASparsePrimaryDoesNotDeleteOutOfConeFiles(t *testing.T) {
	if !sandbox.Available() {
		t.Skip("the confined capture needs seatbelt (macOS)")
	}
	t.Setenv("HOME", t.TempDir())
	repo := fidelityRepo(t)
	gateGit(t, repo, "sparse-checkout", "set", "--cone", "keep")
	w, err := Create(repo, "sparse", "u1")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Discard() })
	if _, err := os.Stat(filepath.Join(w.Dir, "other", "o.txt")); err == nil {
		t.Fatal("fixture: the run worktree is not sparse")
	}
	_ = os.WriteFile(filepath.Join(w.Dir, "keep", "new.txt"), []byte("n\n"), 0o644)
	if _, err := w.Commit("capture"); err != nil {
		t.Fatal(err)
	}
	if d := gateGit(t, repo, "diff", "--name-status", "main", w.Branch); strings.Contains(d, "D\t") || !strings.Contains(d, "A\tkeep/new.txt") {
		t.Fatalf("the capture must add keep/new.txt and delete nothing:\n%s", d)
	}
}

// Re-check 2: what the agent committed (git rm --cached) is not undone.
func TestCommitDoesNotRevertAnAgentsRmCached(t *testing.T) {
	if !sandbox.Available() {
		t.Skip("the confined capture needs seatbelt (macOS)")
	}
	t.Setenv("HOME", t.TempDir())
	repo := fidelityRepo(t)
	w, err := Create(repo, "rmc", "u1")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Discard() })
	_ = os.WriteFile(filepath.Join(w.Dir, ".gitignore"), []byte("gen.txt\n"), 0o644)
	gateGit(t, w.Dir, "rm", "-q", "--cached", "gen.txt")
	gateGit(t, w.Dir, "add", "-A")
	gateGit(t, w.Dir, "commit", "-qm", "agent: stop tracking gen.txt")
	if _, err := w.Commit("capture"); err != nil {
		t.Fatal(err)
	}
	if ls := gateGit(t, repo, "ls-tree", "-r", "--name-only", w.Branch); strings.Contains(ls, "gen.txt") {
		t.Fatalf("the capture re-added gen.txt the agent untracked:\n%s", ls)
	}
}

// Re-check 2 item 6: after a resumed run is captured again, the tip Commandem
// records (what op lanes pin) is the branch's new tip.
func TestResumedRecaptureRefreshesTheRecordedTip(t *testing.T) {
	if !sandbox.Available() {
		t.Skip("the confined capture needs seatbelt (macOS)")
	}
	t.Setenv("HOME", t.TempDir())
	repo := fidelityRepo(t)
	w, err := Create(repo, "resume", "u1")
	if err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(w.Dir, "one.txt"), []byte("1\n"), 0o644)
	if _, err := w.Commit("first"); err != nil {
		t.Fatal(err)
	}
	branch := w.Branch
	first, _ := RecordedTip(branch)
	_ = w.Remove()
	r, err := ResumeAt(repo, branch, first)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Discard() })
	_ = os.WriteFile(filepath.Join(r.Dir, "two.txt"), []byte("2\n"), 0o644)
	if ch, err := r.Commit("second"); err != nil || !ch {
		t.Fatalf("second capture: changed=%v err=%v", ch, err)
	}
	now := gateGit(t, repo, "rev-parse", "refs/heads/"+branch)
	if got, _ := RecordedTip(branch); got != now || got == first {
		t.Fatalf("the recorded tip must follow the re-capture: recorded %s, branch %s, first %s", got, now, first)
	}
}

// Re-check 3: an agent that widens sparse checkout in its OWN worktree and edits
// there is captured (the sparse state comes from the run worktree, not the
// primary's).
func TestCommitCapturesAnEditInAnAgentWidenedSparseWorktree(t *testing.T) {
	if !sandbox.Available() {
		t.Skip("the confined capture needs seatbelt (macOS)")
	}
	t.Setenv("HOME", t.TempDir())
	repo := fidelityRepo(t)
	gateGit(t, repo, "sparse-checkout", "set", "--cone", "keep")
	w, err := Create(repo, "widen", "u1")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Discard() })
	gateGit(t, w.Dir, "sparse-checkout", "add", "other")
	_ = os.WriteFile(filepath.Join(w.Dir, "other", "o.txt"), []byte("agent edit\n"), 0o644)
	_ = os.WriteFile(filepath.Join(w.Dir, "other", "new.txt"), []byte("agent new\n"), 0o644)
	if ch, err := w.Commit("capture"); err != nil || !ch {
		t.Fatalf("changed=%v err=%v", ch, err)
	}
	if d := gateGit(t, repo, "diff", "--name-status", "main", w.Branch); !strings.Contains(d, "M\tother/o.txt") || !strings.Contains(d, "A\tother/new.txt") {
		t.Fatalf("the widened-sparse edit and new file must be captured:\n%s", d)
	}
}

// Re-check 3: the owner's core.splitIndex=true must not lose staged state.
func TestCommitKeepsStagedStateUnderTheOwnersSplitIndexConfig(t *testing.T) {
	if !sandbox.Available() {
		t.Skip("the confined capture needs seatbelt (macOS)")
	}
	h := t.TempDir()
	_ = os.WriteFile(filepath.Join(h, ".gitconfig"), []byte("[core]\n\tsplitIndex = true\n"), 0o644)
	t.Setenv("HOME", h)
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(h, ".gitconfig"))
	repo := fidelityRepo(t)
	_ = os.WriteFile(filepath.Join(repo, ".gitignore"), []byte("*.log\n"), 0o644)
	gateGit(t, repo, "add", ".gitignore")
	gateGit(t, repo, "commit", "-qm", "ignore")
	w, err := Create(repo, "split", "u1")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Discard() })
	_ = os.WriteFile(filepath.Join(w.Dir, "x.log"), []byte("forced\n"), 0o644)
	gateGit(t, w.Dir, "add", "-f", "x.log")
	if _, err := w.Commit("capture"); err != nil {
		t.Fatal(err)
	}
	if ls := gateGit(t, repo, "ls-tree", "-r", "--name-only", w.Branch); !strings.Contains(ls, "x.log") {
		t.Fatalf("the staged add -f was dropped:\n%s", ls)
	}
}
