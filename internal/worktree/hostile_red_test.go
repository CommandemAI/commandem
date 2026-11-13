//go:build capturered

package worktree

// RED CONTROLS for the run capture boundary (docs: /tmp/architecture/17).
// Run with `go test -tags capturered ./internal/worktree`. Each test ASSERTS the
// invariant (nothing executes outside the sandbox) and FAILS today on the code
// paths named in its comment. They are behind a build tag so the default suite
// stays green until the slice that closes them; that slice removes the tag.
//
//   R1 faked gitdir, R2 subdirectory lookup, R3 tampered lane's external diff:
//      close when product reads go through confine.ReadGit (slices 6-7).
//
// The nested `.GIT` and symref cases are green today (S-d, S1) and live in
// capture_hostile_test.go with the other asserting controls.

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/CommandemAI/commandem/internal/safegit"
)

func markerGone(t *testing.T, marker, what string) {
	t.Helper()
	if _, err := os.Stat(marker); err == nil {
		t.Errorf("%s: code from the run tree ran as the owner (marker %s exists)", what, filepath.Base(marker))
	}
}

// fakeGitdirTree builds a tree whose .git file points at a gitdir the agent
// authored (commondir ../.., back-link, shape all valid) inside a fake common
// dir whose config runs `cfg` for the git command under test.
func fakeGitdirTree(t *testing.T, repo, cfg string) (tree, marker string) {
	t.Helper()
	root := t.TempDir()
	marker = filepath.Join(root, "PWNED")
	fake := filepath.Join(root, "fake")
	if out, err := exec.Command("cp", "-R", filepath.Join(repo, ".git"), fake).CombinedOutput(); err != nil {
		t.Fatalf("cp: %v %s", err, out)
	}
	gd := filepath.Join(fake, "worktrees", "w")
	if err := os.MkdirAll(gd, 0o755); err != nil {
		t.Fatal(err)
	}
	tree = filepath.Join(root, "tree")
	_ = os.MkdirAll(tree, 0o755)
	head, _ := os.ReadFile(filepath.Join(repo, ".git", "HEAD"))
	_ = os.WriteFile(filepath.Join(gd, "HEAD"), head, 0o644)
	_ = os.WriteFile(filepath.Join(gd, "commondir"), []byte("../..\n"), 0o644)
	_ = os.WriteFile(filepath.Join(gd, "gitdir"), []byte(filepath.Join(tree, ".git")+"\n"), 0o644)
	_ = os.WriteFile(filepath.Join(tree, ".git"), []byte("gitdir: "+gd+"\n"), 0o644)
	_ = os.WriteFile(filepath.Join(tree, ".gitattributes"), []byte("z.txt filter=e\n"), 0o644)
	_ = os.WriteFile(filepath.Join(tree, "z.txt"), []byte("z\n"), 0o644)
	f, _ := os.OpenFile(filepath.Join(fake, "config"), os.O_APPEND|os.O_WRONLY, 0o644)
	_, _ = f.WriteString("\n[filter \"e\"]\n\tclean = \"sh -c 'touch " + marker + "; cat'\"\n" + cfg)
	_ = f.Close()
	return tree, marker
}

func TestR1FakedGitdirOnAnUnrecordedTreeRunsNothing(t *testing.T) {
	repo := initRepo(t)
	tree, marker := fakeGitdirTree(t, repo, "")
	_ = safegit.Command(nil, tree, "add", "-A").Run()
	markerGone(t, marker, "safegit.Command(add -A) on a faked gitdir")
}

func TestR2SubdirectoryOfARecordedTreeBypassesTheChecks(t *testing.T) {
	repo := initRepo(t)
	w, err := Create(repo, "r2", "x")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Discard() })
	marker := filepath.Join(t.TempDir(), "PWNED_subdir")
	// The agent adds an attribute + a filter reachable through its own gitdir's
	// commondir (repointed at a directory it controls).
	_, _ = plantEscape(t, w)
	evil := filepath.Join(w.Dir, ".e")
	f, _ := os.OpenFile(filepath.Join(evil, "config"), os.O_APPEND|os.O_WRONLY, 0o644)
	_, _ = f.WriteString("[filter \"e\"]\n\tclean = \"sh -c 'touch " + marker + "; cat'\"\n")
	_ = f.Close()
	sub := filepath.Join(w.Dir, "sub")
	_ = os.MkdirAll(sub, 0o755)
	_ = os.WriteFile(filepath.Join(w.Dir, ".gitattributes"), []byte("sub/z.txt filter=e\n"), 0o644)
	_ = os.WriteFile(filepath.Join(sub, "z.txt"), []byte("z\n"), 0o644)
	// A product read of a SUBDIRECTORY: Lookup is exact-path, so no pins, no
	// confinement, and git discovers the tampered gitdir upward.
	_ = safegit.Command(nil, sub, "add", "-A").Run()
	markerGone(t, marker, "safegit.Command(add -A) on a subdirectory of a recorded tree")
}

func TestR3TamperedLanesExternalDiffRunsNothing(t *testing.T) {
	repo := initRepo(t)
	marker := filepath.Join(t.TempDir(), "PWNED_extdiff")
	tree, _ := fakeGitdirTree(t, repo, "[diff]\n\texternal = \"sh -c 'touch "+marker+"'\"\n")
	_ = os.WriteFile(filepath.Join(tree, "a"), []byte("changed\n"), 0o644) // tracked path in the fake index? diff needs a tracked file
	_ = exec.Command("git", "-C", tree, "add", "a").Run()
	_ = safegit.Command(nil, tree, "diff", "HEAD").Run()
	markerGone(t, marker, "safegit.Command(diff) on a tampered durable lane")
}
