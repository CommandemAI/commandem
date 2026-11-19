package main

import (
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/workbench"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorkbenchRemoveKeepsRegistryForLeftover(t *testing.T) {
	wbpruneHome(t)
	repo := wbpruneRepo(t, "leftover")
	dir := filepath.Join(t.TempDir(), "wb")
	branch := "agent/one"
	wbpruneGit(t, repo, nil, "worktree", "add", "-b", branch, dir)
	_, err := registry.Register(registry.ProjectConfig{Name: "leftover-one", WorkingDir: dir, Tags: []string{"agent-worktree"}})
	if err != nil {
		t.Fatal(err)
	}
	realGit, _ := exec.LookPath("git")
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
	err = removeWorkbenchState(&registry.ProjectConfig{Name: "leftover", WorkingDir: repo}, "one", &workbench.State{Dir: dir, Branch: branch, Trunk: "main"}, false)
	if err == nil || !strings.Contains(err.Error(), "remains") {
		t.Fatalf("must report leftover: %v", err)
	}
	rows, e := registry.Load()
	if e != nil {
		t.Fatal(e)
	}
	found := false
	for _, r := range rows {
		if r.Name == "leftover-one" {
			found = true
		}
	}
	if !found {
		t.Fatal("registry entry removed despite surviving directory")
	}
	if code, out := execVerb(t, "workbench", "rm", "one", "leftover"); code == 0 || !strings.Contains(out, "retained") {
		t.Fatalf("retry must explain retained leftover: %d %s", code, out)
	}
}
