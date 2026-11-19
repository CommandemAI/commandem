package snapshot

import (
	"reflect"
	"testing"

	"github.com/CommandemAI/commandem/internal/project"
	"github.com/CommandemAI/commandem/internal/workbench"
)

// TestFilterSnapshotProjectsExcludesLanesByDefault pins Mission 800's
// default-exclusion contract (2026-10-14, 191 of 264 registered projects
// were workbench lanes on the owner's real registry): the zero-value
// Options excludes any project workbench.IsLaneProject recognizes --
// whether tagged, or recognized only by the path fallback -- and keeps
// every base project untouched.
func TestFilterSnapshotProjectsExcludesLanesByDefault(t *testing.T) {
	projects := []project.Project{
		{Name: "Base", WorkingDir: "/Users/me/Code/Base"},
		{Name: "Base-codex", WorkingDir: "/Users/me/Code/worktrees/Base-codex", Tags: []string{workbench.Tag}},
		{Name: "orphan-lane", WorkingDir: "/Users/me/Code/worktrees/orphan-lane"}, // untagged, path-recognized
		{Name: "Other", WorkingDir: "/Users/me/Code/Other"},
	}

	got := filterSnapshotProjects(projects, Options{})
	if len(got) != 2 {
		t.Fatalf("filterSnapshotProjects(default) = %d projects, want 2 (lanes excluded): %+v", len(got), got)
	}
	names := map[string]bool{}
	for _, p := range got {
		names[p.Name] = true
	}
	if !names["Base"] || !names["Other"] {
		t.Fatalf("filterSnapshotProjects(default) dropped a base project: %+v", got)
	}
	if names["Base-codex"] || names["orphan-lane"] {
		t.Fatalf("filterSnapshotProjects(default) kept a lane: %+v", got)
	}
}

// TestFilterSnapshotProjectsIncludeWorkbenchesKeepsEverything proves the
// opt-out: IncludeWorkbenches:true returns every project untouched (modulo
// workspace scoping, which is a no-op with no active workspace).
func TestFilterSnapshotProjectsIncludeWorkbenchesKeepsEverything(t *testing.T) {
	projects := []project.Project{
		{Name: "Base", WorkingDir: "/Users/me/Code/Base"},
		{Name: "Base-codex", WorkingDir: "/Users/me/Code/worktrees/Base-codex", Tags: []string{workbench.Tag}},
	}
	got := filterSnapshotProjects(projects, Options{IncludeWorkbenches: true})
	if len(got) != 2 {
		t.Fatalf("filterSnapshotProjects(IncludeWorkbenches) = %d projects, want 2: %+v", len(got), got)
	}
}

// TestFanoutWorkingDirsSkipsLanesByDefault is the actual performance seam:
// the expensive git/claude/vscode/gh fan-out must never even see a lane's
// working dir unless the caller opted in. This is what turns "hidden in
// the listing" into "never scanned" (CLAUDE.md: "the status fan-out must
// not even scan excluded lanes").
func TestFanoutWorkingDirsSkipsLanesByDefault(t *testing.T) {
	projects := []project.Project{
		{Name: "Base", WorkingDir: "/Users/me/Code/Base"},
		{Name: "Base-codex", WorkingDir: "/Users/me/Code/worktrees/Base-codex", Tags: []string{workbench.Tag}},
	}

	got := fanoutWorkingDirs(projects, Options{})
	want := []string{"/Users/me/Code/Base"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("fanoutWorkingDirs(default) = %v, want %v (lane dir excluded)", got, want)
	}

	gotAll := fanoutWorkingDirs(projects, Options{IncludeWorkbenches: true})
	wantAll := []string{"/Users/me/Code/Base", "/Users/me/Code/worktrees/Base-codex"}
	if !reflect.DeepEqual(gotAll, wantAll) {
		t.Fatalf("fanoutWorkingDirs(IncludeWorkbenches) = %v, want %v", gotAll, wantAll)
	}
}
