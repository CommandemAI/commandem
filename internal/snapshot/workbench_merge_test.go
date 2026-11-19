package snapshot

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/project"
	"github.com/CommandemAI/commandem/internal/workbench"
)

// --- small real-git fixture, mirroring internal/workbench's own test helpers ---

func wbRun(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@l",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@l")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

func wbNewRepo(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	repo := filepath.Join(root, "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	wbRun(t, repo, "init", "-q", "-b", "main")
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("base\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	wbRun(t, repo, "add", "-A")
	wbRun(t, repo, "commit", "-q", "-m", "base")
	return repo
}

// TestMergeWorkbenchStateFlagsUnlandedWork is the correctness case for the
// bounded-concurrency rewrite: a workbench with unlanded commits flags its
// BASE project, a clean/landed workbench does not, and a project with no
// registered workbenches is untouched. Exercises the same real `git`
// subprocess path mergeWorkbenchState spawns (PrimaryDir/TrunkBranch/
// Observe), just concurrently now instead of serially -- run with -race to
// catch any data race the parallelization introduced.
func TestMergeWorkbenchStateFlagsUnlandedWork(t *testing.T) {
	repo := wbNewRepo(t)

	// One workbench with 2 unlanded commits ("codex"), one clean/in-sync
	// ("synced") to prove a landed workbench does NOT flag.
	dirAhead := filepath.Join(filepath.Dir(repo), workbench.DirName, "repo-codex")
	if err := workbench.Create(repo, dirAhead, workbench.BranchFor("codex")); err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"one", "two"} {
		if err := os.WriteFile(filepath.Join(dirAhead, s+".txt"), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
		wbRun(t, dirAhead, "add", "-A")
		wbRun(t, dirAhead, "commit", "-q", "-m", s)
	}

	dirSynced := filepath.Join(filepath.Dir(repo), workbench.DirName, "repo-synced")
	if err := workbench.Create(repo, dirSynced, workbench.BranchFor("synced")); err != nil {
		t.Fatal(err)
	}

	projects := []project.Project{
		{Name: "repo", WorkingDir: repo},
		{Name: "repo-codex", WorkingDir: dirAhead, Tags: []string{workbench.Tag}},
		{Name: "repo-synced", WorkingDir: dirSynced, Tags: []string{workbench.Tag}},
		{Name: "unrelated", WorkingDir: ""}, // no working dir -- must be a pure no-op, never indexed as a base match
	}

	mergeWorkbenchState(projects)

	base := projects[0]
	if len(base.UnlandedWorkbenches) != 1 || base.UnlandedWorkbenches[0] != "codex" {
		t.Fatalf("UnlandedWorkbenches = %v, want exactly [\"codex\"]", base.UnlandedWorkbenches)
	}
	// WorkbenchCount tallies BOTH lanes (codex + synced), regardless of
	// which one has unlanded commits -- it's "how many lanes", not "how
	// many need landing" (Mission 800, 2026-10-14).
	if base.WorkbenchCount != 2 {
		t.Fatalf("WorkbenchCount = %d, want 2 (one per registered lane)", base.WorkbenchCount)
	}
	if len(projects[3].UnlandedWorkbenches) != 0 {
		t.Fatalf("unrelated project got flagged: %v", projects[3].UnlandedWorkbenches)
	}

	// Mobile workbench-clutter report (2026-10-13): every lane must carry
	// WorkbenchOf pointing at its real base, and the base/unrelated entries
	// must NOT carry one (they are not lanes).
	if projects[1].WorkbenchOf != "repo" {
		t.Fatalf("repo-codex.WorkbenchOf = %q, want %q", projects[1].WorkbenchOf, "repo")
	}
	if projects[2].WorkbenchOf != "repo" {
		t.Fatalf("repo-synced.WorkbenchOf = %q, want %q", projects[2].WorkbenchOf, "repo")
	}
	if base.WorkbenchOf != "" {
		t.Fatalf("base project got a WorkbenchOf: %q", base.WorkbenchOf)
	}
	if projects[3].WorkbenchOf != "" {
		t.Fatalf("unrelated (non-workbench) project got a WorkbenchOf: %q", projects[3].WorkbenchOf)
	}
}

// TestMergeWorkbenchStateStampsWorkbenchOfWithoutGitOrWorkingDir proves the
// base/lane relationship (WorkbenchOf) is a PURE NAMING fact, independent of
// the git-backed "unlanded commits" signal: a lane with no WorkingDir at all
// (so none of PrimaryDir/TrunkBranch/Observe can ever run for it) still
// resolves to its base. This is the field the iOS Chat/Status surfaces
// fold workbench lanes under their base project -- it must work even when
// the lane's working tree is missing/unreadable, exactly the "shell owns no
// logic, Go decides" fix for the mobile workbench-clutter report.
func TestMergeWorkbenchStateStampsWorkbenchOfWithoutGitOrWorkingDir(t *testing.T) {
	projects := []project.Project{
		{Name: "Commandem", WorkingDir: "/does/not/matter"},
		{Name: "Commandem-claude-acctquick", Tags: []string{workbench.Tag}}, // no WorkingDir
		{Name: "orphan-codex", Tags: []string{workbench.Tag}},               // base "orphan" never registered
	}
	mergeWorkbenchState(projects)

	if got := projects[1].WorkbenchOf; got != "Commandem" {
		t.Fatalf("Commandem-claude-acctquick.WorkbenchOf = %q, want %q", got, "Commandem")
	}
	if got := projects[2].WorkbenchOf; got != "" {
		t.Fatalf("orphan-codex.WorkbenchOf = %q, want empty (its base isn't registered, never silently resolved)", got)
	}
	// No WorkingDir on the lane means no git subprocess could have run for
	// it; it must not be flagged unlanded just because it was skipped.
	if len(projects[0].UnlandedWorkbenches) != 0 {
		t.Fatalf("base flagged unlanded from a lane with no WorkingDir: %v", projects[0].UnlandedWorkbenches)
	}
}

// TestMergeWorkbenchStateWorkbenchOfPicksLongestMatchingBase pins the SAME
// longest-dash-prefix rule workbench.BaseOf documents (and SidebarTree.swift
// hand-applies on the Mac): with both "a" and "a-b" registered, the lane
// "a-b-codex" must fold under "a-b", never under "a".
func TestMergeWorkbenchStateWorkbenchOfPicksLongestMatchingBase(t *testing.T) {
	projects := []project.Project{
		{Name: "a", WorkingDir: "/a"},
		{Name: "a-b", WorkingDir: "/a-b"},
		{Name: "a-b-codex", Tags: []string{workbench.Tag}},
	}
	mergeWorkbenchState(projects)
	if got := projects[2].WorkbenchOf; got != "a-b" {
		t.Fatalf("a-b-codex.WorkbenchOf = %q, want the longest match %q", got, "a-b")
	}
}

// TestMergeWorkbenchStateNoWorkbenchesIsNoOp is the common-case fast path:
// zero workbench-tagged projects must never spawn a single git subprocess
// (no PrimaryDir/TrunkBranch/Observe call), proven by passing a bogus
// WorkingDir that would error loudly if ever touched.
func TestMergeWorkbenchStateNoWorkbenchesIsNoOp(t *testing.T) {
	projects := []project.Project{
		{Name: "solo", WorkingDir: "/does/not/exist"},
	}
	mergeWorkbenchState(projects)
	if len(projects[0].UnlandedWorkbenches) != 0 {
		t.Fatalf("expected no-op, got %v", projects[0].UnlandedWorkbenches)
	}
}

// TestMergeWorkbenchStateManyWorkbenchesConcurrent is a scale smoke test
// mirroring the field finding (281 workbench-tagged projects dominating
// FetchFresh): many workbenches off ONE base repo must all resolve
// correctly under the bounded fan-out, not just serially-equivalent counts.
// Run with -race (see go test invocation in the report) to confirm the
// index-aligned result slices avoid a data race across goroutines.
func TestMergeWorkbenchStateManyWorkbenchesConcurrent(t *testing.T) {
	repo := wbNewRepo(t)
	const n = 24
	projects := []project.Project{{Name: "repo", WorkingDir: repo}}
	var wantUnlanded []string
	for i := 0; i < n; i++ {
		agent := "a" + string(rune('A'+i))
		dir := filepath.Join(filepath.Dir(repo), workbench.DirName, "repo-"+agent)
		if err := workbench.Create(repo, dir, workbench.BranchFor(agent)); err != nil {
			t.Fatal(err)
		}
		// Every third workbench gets an unlanded commit.
		if i%3 == 0 {
			if err := os.WriteFile(filepath.Join(dir, "x.txt"), []byte(agent), 0o644); err != nil {
				t.Fatal(err)
			}
			wbRun(t, dir, "add", "-A")
			wbRun(t, dir, "commit", "-q", "-m", agent)
			wantUnlanded = append(wantUnlanded, agent)
		}
		projects = append(projects, project.Project{
			Name: "repo-" + agent, WorkingDir: dir, Tags: []string{workbench.Tag},
		})
	}

	mergeWorkbenchState(projects)

	got := append([]string{}, projects[0].UnlandedWorkbenches...)
	if len(got) != len(wantUnlanded) {
		t.Fatalf("UnlandedWorkbenches = %v (%d), want %d entries", got, len(got), len(wantUnlanded))
	}
	gotSet := map[string]bool{}
	for _, a := range got {
		gotSet[a] = true
	}
	for _, want := range wantUnlanded {
		if !gotSet[want] {
			t.Fatalf("missing expected unlanded agent %q in %v", want, got)
		}
	}
}
