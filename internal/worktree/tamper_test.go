package worktree

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func mustOut(t *testing.T, name string, args ...string) []byte {
	t.Helper()
	out, err := exec.Command(name, args...).Output()
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// plantEscape reproduces the audit's C1: an agent granted its own gitdir
// rewrites commondir to a directory it controls, holding a config with
// core.fsmonitor and a pre-commit hook that drop marker files.
func plantEscape(t *testing.T, w *Worktree) (fsmon, hook string) {
	t.Helper()
	gitdir := strings.TrimSpace(string(mustOut(t, "git", "-C", w.Dir, "rev-parse", "--absolute-git-dir")))
	realCommon := strings.TrimSpace(string(mustOut(t, "git", "-C", w.Dir, "rev-parse", "--path-format=absolute", "--git-common-dir")))
	evil := filepath.Join(w.Dir, ".e")
	if err := os.MkdirAll(filepath.Join(evil, "hooks"), 0o755); err != nil {
		t.Fatal(err)
	}
	fsmon, hook = filepath.Join(t.TempDir(), "PWNED_fsmonitor"), filepath.Join(t.TempDir(), "PWNED_hook")
	script := func(p, marker string) {
		if err := os.WriteFile(p, []byte("#!/bin/sh\ntouch "+marker+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	script(filepath.Join(evil, "fsmon.sh"), fsmon)
	script(filepath.Join(evil, "hooks", "pre-commit"), hook)
	// Share the real object store and refs so git still works against it.
	for _, n := range []string{"objects", "refs", "HEAD"} {
		_ = os.Symlink(filepath.Join(realCommon, n), filepath.Join(evil, n))
	}
	cfg := "[core]\n\trepositoryformatversion = 0\n\tfsmonitor = " + filepath.Join(evil, "fsmon.sh") + "\n"
	if err := os.WriteFile(filepath.Join(evil, "config"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(gitdir, "commondir"), []byte(evil+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return fsmon, hook
}

func TestCommitRefusesTamperedCommondirAndRunsNothing(t *testing.T) {
	repo := initRepo(t)
	w, err := Create(repo, "c1", "x")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Discard() })
	if err := os.WriteFile(filepath.Join(w.Dir, "new.txt"), []byte("agent work\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	fsmon, hook := plantEscape(t, w)
	_, err = w.Commit("capture")
	for name, p := range map[string]string{"fsmonitor": fsmon, "pre-commit hook": hook} {
		if _, e := os.Stat(p); e == nil {
			t.Errorf("%s ran as the owner during the post-run commit", name)
		}
	}
	if !errors.Is(err, ErrTampered) {
		t.Fatalf("Commit must refuse a rewritten commondir with ErrTampered, got %v", err)
	}
}

func TestCommitDoesNotRunHooksFromRepoHooksDir(t *testing.T) {
	repo := initRepo(t)
	w, err := Create(repo, "c1b", "x")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Discard() })
	marker := filepath.Join(t.TempDir(), "HOOK_RAN")
	hooks := filepath.Join(repo, ".git", "hooks")
	_ = os.MkdirAll(hooks, 0o755)
	if err := os.WriteFile(filepath.Join(hooks, "pre-commit"), []byte("#!/bin/sh\ntouch "+marker+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(w.Dir, "n.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	changed, err := w.Commit("capture")
	if err != nil || !changed {
		t.Fatalf("commit failed: %v %v", changed, err)
	}
	if _, e := os.Stat(marker); e == nil {
		t.Error("pre-commit hook ran during the tool's own capture commit")
	}
}

func TestCommitRefusesRepointedHEAD(t *testing.T) {
	repo := initRepo(t)
	w, err := Create(repo, "c1c", "x")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Discard() })
	if err := os.WriteFile(filepath.Join(w.Dir, "n.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitdir := strings.TrimSpace(string(mustOut(t, "git", "-C", w.Dir, "rev-parse", "--absolute-git-dir")))
	main := strings.TrimSpace(string(mustOut(t, "git", "-C", repo, "symbolic-ref", "HEAD")))
	if err := os.WriteFile(filepath.Join(gitdir, "HEAD"), []byte("ref: "+main+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Commit("capture"); !errors.Is(err, ErrTampered) {
		t.Fatalf("a repointed HEAD must be refused, got %v", err)
	}
}
