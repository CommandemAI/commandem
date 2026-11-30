package workbench

import (
	"os"
	"path/filepath"
	"testing"
)

func TestListForNamesSlotByFolderNotBranch(t *testing.T) {
	repo := newRepo(t)
	slotDir := DirFor(repo, "repo", "claude-1")
	if err := os.MkdirAll(filepath.Dir(slotDir), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Create(repo, slotDir, BranchFor("claude-1")); err != nil {
		t.Fatal(err)
	}
	run(t, slotDir, "switch", "-q", "-c", "agent/claude-1-foo")
	// A pool folder on a non-agent/ branch is a slot too.
	otherDir := DirFor(repo, "repo", "claude-7")
	run(t, repo, "worktree", "add", "-q", otherDir, "-b", "batch/V")

	got, err := ListFor(repo, "repo")
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]State{}
	for _, s := range got {
		by[s.Agent] = s
	}
	s, ok := by["claude-1"]
	if !ok || s.Slot != "claude-1" || s.Branch != "agent/claude-1-foo" {
		t.Fatalf("claude-1 must be found by folder with its real branch: %+v", got)
	}
	s, ok = by["claude-7"]
	if !ok || s.Slot != "claude-7" || s.Branch != "batch/V" {
		t.Fatalf("non-agent branch at a pool folder must be a slot: %+v", got)
	}
	if _, bad := by["claude-1-foo"]; bad {
		t.Fatalf("branch-derived name must not appear: %+v", got)
	}
	// List (no base) keeps the legacy branch identity.
	legacy, _ := List(repo)
	for _, s := range legacy {
		if s.Agent == "claude-1" {
			t.Fatalf("List must stay branch-named")
		}
	}
}
