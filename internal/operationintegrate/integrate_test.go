package operationintegrate

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/worktree"
)

// testRepo creates a real git repo with one commit on branch "main" -- the
// project's own "temp git repos for the integrator" testing convention
// (the operation runner design note (internal) P4; no mocked git).
func testRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-q", "-b", "main")
	run("config", "user.name", "fixture")
	run("config", "user.email", "fixture@users.noreply.github.com")
	run("config", "commit.gpgsign", "false")
	if err := os.WriteFile(filepath.Join(dir, "README"), []byte("base\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	run("add", "README")
	run("commit", "-qm", "base")
	return dir
}

// testLane creates a lane branch off repoDir's current HEAD with one commit
// that adds filename -- mirroring what the dispatch step's
// commitWorktreeQuiet leaves behind in the project repo: a branch, nothing
// checked out, the worktree dir already gone.
func testLane(t *testing.T, repoDir, label, filename string) string {
	t.Helper()
	w, err := worktree.Create(repoDir, label, "1")
	if err != nil {
		t.Fatalf("create lane worktree: %v", err)
	}
	if err := os.WriteFile(filepath.Join(w.Dir, filename), []byte("change\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if changed, err := w.Commit("lane change"); err != nil || !changed {
		t.Fatalf("commit lane change: changed=%v err=%v", changed, err)
	}
	branch := w.Branch
	if err := w.Remove(); err != nil {
		t.Fatalf("remove lane worktree: %v", err)
	}
	return branch
}

func trunkHead(t *testing.T, repoDir string) string {
	t.Helper()
	out, err := runGit(repoDir, "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(out)
}

// TestIntegrateProjectAutoMergesHonestPassingLane is the GREEN path: a
// lane's own gate fails on trunk (the feature file does not exist yet) and
// passes on its branch, the stacked full suite passes, AutoIntegrate is on
// -- the fast-forward merge actually happens and the feature file lands on
// trunk.
func TestIntegrateProjectAutoMergesHonestPassingLane(t *testing.T) {
	repo := testRepo(t)
	branch := testLane(t, repo, "lane1", "feature.txt")
	before := trunkHead(t, repo)

	res, err := IntegrateProject(context.Background(), Config{
		AutoIntegrate: true,
		SuiteCommand:  "test -f feature.txt",
	}, repo, []Candidate{{LaneID: "s0-l1", Branch: branch, Verify: "test -f feature.txt"}})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Merged || res.Integration.Status != "passed" {
		t.Fatalf("want merged/passed, got merged=%v status=%s notes=%v", res.Merged, res.Integration.Status, res.Integration.Notes)
	}
	if len(res.Integration.LaneVerdicts) != 1 || !res.Integration.LaneVerdicts[0].Eligible {
		t.Fatalf("want one eligible verdict: %+v", res.Integration.LaneVerdicts)
	}
	if after := trunkHead(t, repo); after == before {
		t.Fatal("trunk HEAD did not move; merge did not actually happen")
	}
	if _, err := os.Stat(filepath.Join(repo, "feature.txt")); err != nil {
		t.Fatalf("feature.txt not present on trunk after merge: %v", err)
	}
}

// TestIntegrateProjectRelaysPostMergeHookOutput is the RED/GREEN pair for
// audit finding #3 (2026-10-15): the primary-checkout fast-forward merge
// used to capture only stdout (runGit's shared helper), so a post-merge
// hook's own output -- including a FAILED `make install`, per CLAUDE.md's
// causal note that git redirects a hook's stdout to the invoking process's
// STDERR -- was silently dropped even though the merge itself "succeeded".
// A real git post-merge hook writing a distinctive line is installed in the
// test repo; the fix must surface that line in Integration.Notes so
// `op status`/`op report` can show it, not just the merge's own porcelain
// text.
func TestIntegrateProjectRelaysPostMergeHookOutput(t *testing.T) {
	repo := testRepo(t)
	branch := testLane(t, repo, "lane1", "feature.txt")

	hookPath := filepath.Join(repo, ".git", "hooks", "post-merge")
	hookScript := "#!/bin/sh\necho 'POST_MERGE_HOOK_MARKER: simulated make install output'\n"
	if err := os.WriteFile(hookPath, []byte(hookScript), 0o700); err != nil {
		t.Fatal(err)
	}

	res, err := IntegrateProject(context.Background(), Config{
		AutoIntegrate: true,
		SuiteCommand:  "test -f feature.txt",
	}, repo, []Candidate{{LaneID: "s0-l1", Branch: branch, Verify: "test -f feature.txt"}})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Merged || res.Integration.Status != "passed" {
		t.Fatalf("want merged/passed, got merged=%v status=%s notes=%v", res.Merged, res.Integration.Status, res.Integration.Notes)
	}
	found := false
	for _, n := range res.Integration.Notes {
		if strings.Contains(n, "POST_MERGE_HOOK_MARKER") {
			found = true
		}
	}
	if !found {
		t.Fatalf("post-merge hook output not relayed into Integration.Notes: %v", res.Integration.Notes)
	}
}

// TestIntegrateProjectRefusesAutoMergeOnVacuousGate is the RED/GREEN pair for
// the owner's non-vacuous-gate safety condition. The verify command ("true")
// passes even on the UNCHANGED trunk -- a naive implementation that only
// checks the stacked suite (also "true", trivially passing) would auto-merge
// here; the real implementation must refuse. This is the project's own
// fan-out-operating-policy lesson ("go build && go test passes on the
// unchanged repo") mechanized as a gate.
func TestIntegrateProjectRefusesAutoMergeOnVacuousGate(t *testing.T) {
	repo := testRepo(t)
	branch := testLane(t, repo, "lane1", "feature.txt")
	before := trunkHead(t, repo)

	res, err := IntegrateProject(context.Background(), Config{
		AutoIntegrate: true,
		SuiteCommand:  "true",
	}, repo, []Candidate{{LaneID: "s0-l1", Branch: branch, Verify: "true"}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Merged {
		t.Fatal("a vacuous per-lane gate must never auto-merge")
	}
	if res.Integration.Status != "awaiting_review" {
		t.Fatalf("status = %q, want awaiting_review", res.Integration.Status)
	}
	if len(res.Integration.LaneVerdicts) != 1 || res.Integration.LaneVerdicts[0].Eligible || res.Integration.LaneVerdicts[0].BaseFailed {
		t.Fatalf("want an ineligible, base-passing (vacuous) verdict: %+v", res.Integration.LaneVerdicts)
	}
	if after := trunkHead(t, repo); after != before {
		t.Fatal("trunk HEAD moved; a vacuous gate must never merge")
	}
}

// TestIntegrateProjectFailingSuiteBlocksMerge is the RED/GREEN pair for the
// stacked full-suite gate: every per-lane verdict is honest, but the
// project's own full-suite command fails on the stack -- nothing lands.
func TestIntegrateProjectFailingSuiteBlocksMerge(t *testing.T) {
	repo := testRepo(t)
	branch := testLane(t, repo, "lane1", "feature.txt")
	before := trunkHead(t, repo)

	res, err := IntegrateProject(context.Background(), Config{
		AutoIntegrate: true,
		SuiteCommand:  "false", // the project's full suite is broken/failing
	}, repo, []Candidate{{LaneID: "s0-l1", Branch: branch, Verify: "test -f feature.txt"}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Merged || res.Integration.Status != "failed" {
		t.Fatalf("want failed/not-merged, got merged=%v status=%s", res.Merged, res.Integration.Status)
	}
	if !res.Integration.LaneVerdicts[0].Eligible {
		t.Fatalf("the per-lane gate itself was honest; verdict should still say eligible: %+v", res.Integration.LaneVerdicts[0])
	}
	if after := trunkHead(t, repo); after != before {
		t.Fatal("trunk HEAD moved; a failing stacked suite must never merge")
	}
}

// TestIntegrateProjectEmptySuiteCommandNeverAutoMerges is the RED/GREEN pair
// for audit finding #5 (2026-10-15): `sh -c ""` exits 0 trivially, so an
// EMPTY/unconfigured SuiteCommand used to make the stacked suite "pass"
// vacuously even though no real check ever ran -- with an honest, failing
// per-lane gate (the discriminating control: this proves the empty-suite
// case specifically, not just "any failure blocks merge" already covered by
// TestIntegrateProjectFailingSuiteBlocksMerge), auto-merge must still be
// refused.
func TestIntegrateProjectEmptySuiteCommandNeverAutoMerges(t *testing.T) {
	repo := testRepo(t)
	branch := testLane(t, repo, "lane1", "feature.txt")
	before := trunkHead(t, repo)

	res, err := IntegrateProject(context.Background(), Config{
		AutoIntegrate: true,
		SuiteCommand:  "", // no real suite configured
	}, repo, []Candidate{{LaneID: "s0-l1", Branch: branch, Verify: "test -f feature.txt"}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Merged || res.Integration.Status != "failed" {
		t.Fatalf("want failed/not-merged for an empty suite command, got merged=%v status=%s notes=%v", res.Merged, res.Integration.Status, res.Integration.Notes)
	}
	if len(res.Integration.SuiteRuns) != 1 || res.Integration.SuiteRuns[0].Passed {
		t.Fatalf("an empty suite command must be scored Passed=false, not silently trivially passing: %+v", res.Integration.SuiteRuns)
	}
	if after := trunkHead(t, repo); after != before {
		t.Fatal("trunk HEAD moved; an empty/unconfigured suite command must never merge")
	}
}

// TestIntegrateProjectManualPrefBlocksMerge is the RED/GREEN pair for the
// owner's AutoIntegrate preference: every gate honest, the stacked suite
// passes -- but AutoIntegrate is off, so it must still fall back to
// awaiting_review rather than merging. This is the discriminating control: a
// naive "merge whenever the evidence is good" implementation would merge
// here; the real one must not, because the owner asked for manual review.
func TestIntegrateProjectManualPrefBlocksMerge(t *testing.T) {
	repo := testRepo(t)
	branch := testLane(t, repo, "lane1", "feature.txt")
	before := trunkHead(t, repo)

	res, err := IntegrateProject(context.Background(), Config{
		AutoIntegrate: false,
		SuiteCommand:  "test -f feature.txt",
	}, repo, []Candidate{{LaneID: "s0-l1", Branch: branch, Verify: "test -f feature.txt"}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Merged || res.Integration.Status != "awaiting_review" {
		t.Fatalf("want awaiting_review/not-merged, got merged=%v status=%s", res.Merged, res.Integration.Status)
	}
	if !res.Integration.LaneVerdicts[0].Eligible {
		t.Fatalf("the evidence was honest; the refusal must be attributed to the preference, not the gate: %+v", res.Integration.LaneVerdicts[0])
	}
	if after := trunkHead(t, repo); after != before {
		t.Fatal("trunk HEAD moved despite AutoIntegrate being off")
	}
}

// TestIntegrateProjectStopsStackingOnConflict proves a real rebase/merge
// conflict between two lanes stops stacking at that point: the first,
// non-conflicting lane still lands (and the suite runs over it), the
// conflicting one is reported, never silently dropped or force-merged.
func TestIntegrateProjectStopsStackingOnConflict(t *testing.T) {
	repo := testRepo(t)
	branch1 := testLane(t, repo, "lane1", "feature.txt")
	// lane2 edits the SAME file differently than lane1 did, off the same
	// base -- guaranteed to conflict when stacked after lane1.
	w2, err := worktree.Create(repo, "lane2", "1")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(w2.Dir, "feature.txt"), []byte("conflicting change\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if changed, err := w2.Commit("lane2 change"); err != nil || !changed {
		t.Fatalf("commit lane2: changed=%v err=%v", changed, err)
	}
	branch2 := w2.Branch
	if err := w2.Remove(); err != nil {
		t.Fatal(err)
	}

	res, err := IntegrateProject(context.Background(), Config{
		AutoIntegrate: true,
		SuiteCommand:  "test -f feature.txt",
	}, repo, []Candidate{
		{LaneID: "s0-l1", Branch: branch1, Verify: "test -f feature.txt"},
		{LaneID: "s0-l2", Branch: branch2, Verify: "test -f feature.txt"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Conflicted) != 1 || res.Conflicted[0] != "s0-l2" {
		t.Fatalf("want lane s0-l2 conflicted, got %v (merged=%v status=%s notes=%v)", res.Conflicted, res.Merged, res.Integration.Status, res.Integration.Notes)
	}
	// Both candidates were evaluated for their OWN gate honesty regardless of
	// stacking outcome -- the evidence is complete even for the conflicted one.
	if len(res.Integration.LaneVerdicts) != 2 {
		t.Fatalf("want 2 lane verdicts (evidence for both), got %d", len(res.Integration.LaneVerdicts))
	}
}
