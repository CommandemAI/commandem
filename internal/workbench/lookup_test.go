package workbench

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func targetedFixture(t *testing.T) (string, string) {
	t.Helper()
	repo := newRepo(t)
	root, err := filepath.EvalSymlinks(filepath.Dir(repo))
	if err != nil {
		t.Fatal(err)
	}
	repo = filepath.Join(root, "repo")
	target := filepath.Join(root, "selected worktree")
	if err := Create(repo, target, BranchFor("codex-target")); err != nil {
		t.Fatal(err)
	}
	return repo, target
}

func TestTargetedWorkbenchMatchesFullListing(t *testing.T) {
	repo, target := targetedFixture(t)
	for _, agent := range []string{"peer", "codex-target-extra", "CoDeX-Other"} {
		run(t, repo, "worktree", "add", filepath.Join(filepath.Dir(repo), agent), "-b", "agent/"+agent)
	}
	listed, err := List(repo)
	if err != nil {
		t.Fatal(err)
	}
	var expected State
	for _, state := range listed {
		if state.Agent == "codex-target" {
			expected = state
		}
	}
	for _, agent := range []string{"codex-target", "Codex Target", "  CODEX__TARGET!!! "} {
		state, err := Lookup(repo, agent)
		if err != nil || state == nil || *state != expected || state.Dir != target {
			t.Fatalf("Lookup(%q) = %+v, %v; want %+v", agent, state, err, expected)
		}
	}
	for _, agent := range []string{"missing", "codex-targe", "codex-other", "", "../"} {
		if state, err := Lookup(repo, agent); err != nil || state != nil {
			t.Fatalf("absent exact branch %q resolved: %+v, %v", agent, state, err)
		}
	}
	if after, err := List(repo); err != nil || len(after) != len(listed) {
		t.Fatalf("actual full listing changed: %+v, %v", after, err)
	}
}

func TestTargetedWorkbenchDetachedAndNonAgentAreNotTargets(t *testing.T) {
	repo, _ := targetedFixture(t)
	root := filepath.Dir(repo)
	run(t, repo, "worktree", "add", filepath.Join(root, "non-agent"), "-b", "human")
	run(t, repo, "worktree", "add", "--detach", filepath.Join(root, "detached"))
	for _, agent := range []string{"human", "detached", "main"} {
		if state, err := Lookup(repo, agent); err != nil || state != nil {
			t.Fatalf("non-agent/detached worktree became an agent target: %+v, %v", state, err)
		}
	}
}

func TestTargetedWorkbenchLockedTargetKeepsObservation(t *testing.T) {
	repo, target := targetedFixture(t)
	run(t, repo, "worktree", "lock", target)
	want, err := Observe(target, BranchFor("codex-target"), "main")
	if err != nil {
		t.Fatal(err)
	}
	want.Agent = "codex-target"
	got, err := Lookup(repo, "codex-target")
	if err != nil || got == nil || *got != want {
		t.Fatalf("locked worktree observation changed: %+v, %v", got, err)
	}
}

func TestTargetedWorkbenchIsolatesUnrelatedPrunableWorktree(t *testing.T) {
	repo, target := targetedFixture(t)
	broken := filepath.Join(filepath.Dir(repo), "broken fixture worktree")
	if err := Create(repo, broken, BranchFor("broken")); err != nil {
		t.Fatal(err)
	}
	// Only this newly created t.TempDir fixture is removed. Git metadata remains
	// to exercise a real prunable record; no user/registered worktree is touched.
	if err := os.RemoveAll(broken); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(run(t, repo, "worktree", "list", "--porcelain"), "prunable") {
		t.Fatal("fixture must contain actual Git prunable metadata")
	}
	// List no longer fails outright over the one broken entry (Mission: List
	// resilience) -- it reports the healthy codex-target workbench AND a
	// Missing entry for the broken one, rather than losing visibility into
	// every OTHER workbench because one directory vanished.
	states, err := List(repo)
	if err != nil {
		t.Fatalf("one missing workbench must not fail the whole listing: %v", err)
	}
	var sawHealthy, sawMissing bool
	for _, s := range states {
		switch s.Agent {
		case "codex-target":
			sawHealthy = true
			if s.Missing || s.Dir != target {
				t.Fatalf("healthy entry corrupted: %+v", s)
			}
		case "broken":
			sawMissing = true
			if !s.Missing || s.Dir != broken {
				t.Fatalf("broken entry must be reported Missing with its path: %+v", s)
			}
		}
	}
	if !sawHealthy || !sawMissing {
		t.Fatalf("want both the healthy and the missing entry in the listing, got %+v", states)
	}
	state, err := Lookup(repo, "codex-target")
	if err != nil || state == nil || state.Dir != target {
		t.Fatalf("unrelated prunable record prevented healthy selection: %+v, %v", state, err)
	}
	if state, err := Lookup(repo, "broken"); err == nil || state != nil {
		t.Fatalf("selected prunable directory was reported healthy: %+v, %v", state, err)
	}
	if state, err := Lookup(repo, "missing"); err != nil || state != nil {
		t.Fatalf("unrelated broken target poisoned absence: %+v, %v", state, err)
	}
}

func TestTargetedWorkbenchExplicitRepositoryAndCwd(t *testing.T) {
	first, firstTarget := targetedFixture(t)
	second, secondTarget := targetedFixture(t)
	t.Chdir(second)
	for _, fixture := range []struct{ repo, target string }{{first, firstTarget}, {second, secondTarget}} {
		got, err := Lookup(fixture.repo, "codex-target")
		if err != nil || got == nil || got.Dir != fixture.target || got.Trunk != "main" {
			t.Fatalf("selection crossed repository or cwd: %+v, %v", got, err)
		}
	}
	// Keep the existing TrunkBranch(repo) contract when the caller supplies a
	// linked worktree as repo, rather than silently substituting the primary.
	got, err := Lookup(firstTarget, "codex-target")
	listed, listErr := List(firstTarget)
	if err != nil || listErr != nil || got == nil || len(listed) != 1 || *got != listed[0] {
		t.Fatalf("linked-repo observation differs from existing List: %+v/%v, %+v/%v", got, err, listed, listErr)
	}
}

func TestTargetedWorkbenchDirtyAndDivergedStateIsCurrent(t *testing.T) {
	repo, target := targetedFixture(t)
	if err := os.WriteFile(filepath.Join(target, "dirty.txt"), []byte("preserve fixture\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	state, err := Lookup(repo, "codex-target")
	if err != nil || state == nil || !state.Dirty {
		t.Fatalf("dirty observation missing: %+v, %v", state, err)
	}
	if _, err := DecideLand(*state); err == nil {
		t.Fatal("dirty selected state must still refuse landing")
	}
	if err := DecideRemove(*state, false); err == nil {
		t.Fatal("dirty selected state must still refuse removal")
	}
	run(t, target, "add", "dirty.txt")
	run(t, target, "commit", "-q", "-m", "fixture agent change")
	if err := os.WriteFile(filepath.Join(repo, "primary.txt"), []byte("primary fixture\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	run(t, repo, "add", "primary.txt")
	run(t, repo, "commit", "-q", "-m", "fixture primary change")
	state, err = Lookup(repo, "codex-target")
	if err != nil || state == nil || state.Dirty || state.Ahead != 1 || state.Behind != 1 {
		t.Fatalf("lookup cached old state or missed divergence: %+v, %v", state, err)
	}
	action, err := DecideLand(*state)
	if err != nil || !action.Rebase || !action.FF || action.NoOp {
		t.Fatalf("existing safety decision changed: %+v, %v", action, err)
	}
	if err := DecideRemove(*state, false); err == nil {
		t.Fatal("unlanded selected state must still refuse removal")
	}
}

func TestTargetedWorkbenchMetadataFailurePropagates(t *testing.T) {
	if state, err := Lookup(t.TempDir(), "codex-target"); err == nil || state != nil {
		t.Fatalf("invalid repo became missing/healthy target: %+v, %v", state, err)
	}
}

func TestTargetedWorkbenchTrunkAndSelectedGitFailuresPropagate(t *testing.T) {
	for _, operation := range []string{"rev-parse", "status", "rev-list"} {
		t.Run(operation, func(t *testing.T) {
			repo, _ := targetedFixture(t)
			realGit, err := exec.LookPath("git")
			if err != nil {
				t.Fatal(err)
			}
			wrapper := filepath.Join(t.TempDir(), "git")
			quotedGit := "'" + strings.ReplaceAll(realGit, "'", "'\\''") + "'"
			script := "#!/bin/sh\nif [ \"$3\" = \"" + operation + "\" ]; then\n  printf 'fixture Git failure\\n' >&2\n  exit 71\nfi\nexec " + quotedGit + " \"$@\"\n"
			if err := os.WriteFile(wrapper, []byte(script), 0o700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", filepath.Dir(wrapper)+string(os.PathListSeparator)+os.Getenv("PATH"))
			state, err := Lookup(repo, "codex-target")
			if state != nil || err == nil || !strings.Contains(err.Error(), "fixture Git failure") || !strings.Contains(err.Error(), operation) {
				t.Fatalf("Git failure became absence/healthy state: %+v, %v", state, err)
			}
		})
	}
}

// A reused pool slot works on a task branch, not agent/<slot>, so Lookup's
// branch match misses it while `workbench ls` lists it (the claude-5 case,
// 2026-12-06). LookupSlot resolves it by its pool folder and carries the
// folder's real branch; a non-slot name and a wrong project still miss.
func TestLookupSlotResolvesReusedPoolSlotByFolder(t *testing.T) {
	repo := newRepo(t)
	dir := DirFor(repo, "Proj", "claude-5")
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		t.Fatal(err)
	}
	run(t, repo, "worktree", "add", dir, "-b", "agent/claude-5-error-leak-sweep-2")
	if st, err := Lookup(repo, "claude-5"); err != nil || st != nil {
		t.Fatalf("control: branch lookup must miss a reused slot: %+v, %v", st, err)
	}
	st, err := LookupSlot(repo, "Proj", "claude-5")
	if err != nil || st == nil {
		t.Fatalf("LookupSlot must resolve the reused slot: %+v, %v", st, err)
	}
	if !samePath(st.Dir, dir) || st.Branch != "agent/claude-5-error-leak-sweep-2" || st.Agent != "claude-5" {
		t.Fatalf("wrong slot state: %+v", st)
	}
	for _, c := range []struct{ base, agent string }{{"Other", "claude-5"}, {"Proj", "claude-6"}, {"Proj", "claude"}} {
		if st, err := LookupSlot(repo, c.base, c.agent); err != nil || st != nil {
			t.Fatalf("LookupSlot(%q, %q) must miss: %+v, %v", c.base, c.agent, st, err)
		}
	}
}
