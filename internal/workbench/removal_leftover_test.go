package workbench

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Recreate the filesystem race after real Git has removed its admin record.
// Git success alone must not authorize deregistration or branch deletion.
func TestRemovePreservesLeftoverAfterGitSuccess(t *testing.T) {
	repo := newRepo(t)
	dir := filepath.Join(filepath.Dir(repo), "wb")
	branch := "agent/leftover"
	run(t, repo, "worktree", "add", "-b", branch, dir)
	realGit, e := exec.LookPath("git")
	if e != nil {
		t.Fatal(e)
	}
	bin := t.TempDir()
	script := `#!/bin/sh
"$REAL_GIT" "$@"
code=$?
if [ "$code" = 0 ] && [ "$3" = worktree ] && [ "$4" = remove ]; then
 mkdir -p "$LEFTOVER_DIR"
 printf 'gitdir: removed-admin-record\n' > "$LEFTOVER_DIR/.git"
 printf 'late write\n' > "$LEFTOVER_DIR/.DS_Store"
 echo 'warning: Directory not empty' >&2
fi
exit "$code"
`
	if e := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0700); e != nil {
		t.Fatal(e)
	}
	t.Setenv("REAL_GIT", realGit)
	t.Setenv("LEFTOVER_DIR", dir)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	err := Remove(repo, dir, branch, false)
	if err == nil || !strings.Contains(err.Error(), "remains") {
		t.Fatalf("leftover must refuse success: %v", err)
	}
	if _, e := os.Stat(filepath.Join(dir, ".DS_Store")); e != nil {
		t.Fatal(e)
	}
	if out := run(t, repo, "branch", "--list", branch); out == "" {
		t.Fatal("recovery branch deleted")
	}
}
