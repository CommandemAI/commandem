package workbench

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Gap 1 (2026-12-06, claude-8): a pool slot whose worktree HEAD is detached
// must resolve by its folder, and removing it must not try to delete a branch.
func TestLookupSlotResolvesDetachedSlotAndRemoveSkipsBranch(t *testing.T) {
	repo := newRepo(t)
	dir := DirFor(repo, "Proj", "claude-8")
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		t.Fatal(err)
	}
	run(t, repo, "worktree", "add", "--detach", dir)
	st, err := LookupSlot(repo, "Proj", "claude-8")
	if err != nil || st == nil {
		t.Fatalf("detached slot must resolve by folder: %+v, %v", st, err)
	}
	if !samePath(st.Dir, dir) || st.Branch != "" || st.Agent != "claude-8" {
		t.Fatalf("wrong detached state: %+v", st)
	}
	if err := DecideRemove(*st, false); err != nil {
		t.Fatalf("clean detached slot must be removable: %v", err)
	}
	if err := Remove(repo, st.Dir, st.Branch, false); err != nil {
		t.Fatalf("Remove of a detached slot: %v", err)
	}
	if _, err := os.Lstat(dir); !os.IsNotExist(err) {
		t.Fatalf("folder remains: %v", err)
	}
}

// Gap 3: git refuses `worktree remove` while nested repos exist. The fake git
// below reproduces the observed refusal whenever the ignored nested repo is
// present (real git 2.51 refuses only for a populated gitlink or a `modules`
// gitdir, which this environment could not make from ignored dirs alone).
// Remove must delete only the ignored paths, then retry.
func TestRemoveClearsIgnoredNestedReposOnRefusalAndKeepsUnignored(t *testing.T) {
	repo := newRepo(t)
	dir := filepath.Join(filepath.Dir(repo), "wt")
	run(t, repo, "worktree", "add", dir, "-b", "agent/nested")
	write := func(p, s string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(dir, ".gitignore"), "nested/\n")
	run(t, dir, "add", ".gitignore")
	run(t, dir, "commit", "-qm", "ignore nested")
	run(t, repo, "merge", "-q", "--ff-only", "agent/nested")
	write(filepath.Join(dir, "nested", "checkouts", "pkg", ".git", "HEAD"), "ref: refs/heads/x\n")
	write(filepath.Join(dir, "nested", "ro", "f"), "x")
	if err := os.Chmod(filepath.Join(dir, "nested", "ro"), 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(filepath.Join(dir, "nested", "ro"), 0o755) })

	bin := t.TempDir()
	real, _ := exec.LookPath("git")
	script := "#!/bin/sh\nif [ \"$3\" = worktree ] && [ \"$4\" = remove ] && [ -e \"$5/nested\" ]; then\n" +
		"  printf 'fatal: working trees containing submodules cannot be moved or removed\\n' >&2\n  exit 128\nfi\nexec \"" + real + "\" \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	if err := Remove(repo, dir, "agent/nested", false); err != nil {
		t.Fatalf("Remove must clear ignored nested dirs and retry: %v", err)
	}
	if _, err := os.Lstat(dir); !os.IsNotExist(err) {
		t.Fatalf("folder remains: %v", err)
	}
}

// The deletion list is git's own ignored set: tracked and unignored files
// survive ClearIgnored.
func TestClearIgnoredNeverTouchesUnignoredOrTracked(t *testing.T) {
	repo := newRepo(t)
	dir := filepath.Join(filepath.Dir(repo), "wt2")
	run(t, repo, "worktree", "add", dir, "-b", "agent/ci")
	for p, s := range map[string]string{".gitignore": "build/\n*.o\n", "tracked.txt": "t", "untracked.txt": "u", "build/x/y": "i", "a.o": "i"} {
		full := filepath.Join(dir, p)
		_ = os.MkdirAll(filepath.Dir(full), 0o755)
		if err := os.WriteFile(full, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run(t, dir, "add", ".gitignore", "tracked.txt")
	run(t, dir, "commit", "-qm", "c")
	n, err := ClearIgnored(dir)
	if err != nil || n != 2 {
		t.Fatalf("ClearIgnored = %d, %v; want 2 ignored paths", n, err)
	}
	for _, keep := range []string{".gitignore", "tracked.txt", "untracked.txt"} {
		if _, err := os.Lstat(filepath.Join(dir, keep)); err != nil {
			t.Fatalf("%s must survive: %v", keep, err)
		}
	}
	for _, gone := range []string{"build", "a.o"} {
		if _, err := os.Lstat(filepath.Join(dir, gone)); !os.IsNotExist(err) {
			t.Fatalf("%s must be removed: %v", gone, err)
		}
	}
}
