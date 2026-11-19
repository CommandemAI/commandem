package e2e

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
)

// TestWorkbenchLifecycle drives the real binary through create -> land -> rm,
// which is the loop that keeps multi-agent work trunk-based. A unit test can
// prove DecideLand; only this proves the verb wires resolution, the registry
// entry, and the git plumbing together.
func TestWorkbenchLifecycle(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	repo := c.gitRepo("alpha")

	// Create.
	out, stderr, code := c.run("workbench", "new", "codex", "alpha")
	if code != 0 {
		t.Fatalf("workbench new exited %d: %s%s", code, out, stderr)
	}
	wt := filepath.Join(filepath.Dir(repo), "worktrees", "alpha-codex")
	if _, err := os.Stat(wt); err != nil {
		t.Fatalf("worktree not created at %s: %v", wt, err)
	}

	// The desktop chat bridge consumes this stable state contract to decide
	// whether to create, route, sync, or land the provider workbench.
	listJSON, listErr, listCode := c.run("workbench", "ls", "--json", "alpha")
	if listCode != 0 {
		t.Fatalf("workbench json exited %d: %s%s", listCode, listJSON, listErr)
	}
	var report struct {
		Project     string `json:"project"`
		Workbenches []struct {
			Agent, Branch, Dir, Summary string
			Dirty                       bool
			Ahead, Behind               int
		} `json:"workbenches"`
	}
	if err := json.Unmarshal([]byte(listJSON), &report); err != nil {
		t.Fatalf("workbench json: %v\n%s", err, listJSON)
	}
	// macOS canonicalizes /var to /private/var in `git worktree list`, while
	// testing.T.TempDir reports the shorter spelling. Compare the filesystem
	// objects instead of their two equivalent path spellings.
	sameDir := false
	if len(report.Workbenches) == 1 {
		wantDir, wantDirErr := os.Stat(wt)
		gotDir, gotDirErr := os.Stat(report.Workbenches[0].Dir)
		sameDir = wantDirErr == nil && gotDirErr == nil && os.SameFile(wantDir, gotDir)
	}
	if report.Project != "alpha" || len(report.Workbenches) != 1 ||
		report.Workbenches[0].Agent != "codex" ||
		report.Workbenches[0].Branch != "agent/codex" ||
		!sameDir || report.Workbenches[0].Dirty ||
		report.Workbenches[0].Ahead != 0 || report.Workbenches[0].Behind != 0 {
		t.Fatalf("unexpected workbench json: %+v", report)
	}
	// Session discovery resolves the same worktree without starting or spending
	// provider quota. An empty archive is still a successful routed read.
	if out, stderr, code := c.run("sessions", "--json", "--agent", "codex", "--workbench", "alpha"); code != 0 || !strings.Contains(out, `"provider": "codex"`) {
		t.Fatalf("workbench sessions exited %d: %s%s", code, out, stderr)
	}

	// Fill both safe interactive slots on the BASE checkout, then prove a real
	// chat invocation still starts in the workbench's distinct lock namespace.
	// The provider itself is a local JSON fixture, so this spends no quota.
	lockPath := filepath.Join(c.home, "Library", "Application Support", "commandem", "agents.lock")
	releaseClaude, err := agents.AcquireAt(lockPath, repo, "alpha", "chat")
	if err != nil {
		t.Fatalf("occupy base Claude slot: %v", err)
	}
	t.Cleanup(releaseClaude)
	releaseGemini, err := agents.AcquireAt(lockPath, repo, "alpha", "chat:gemini")
	if err != nil {
		t.Fatalf("occupy base Gemini slot: %v", err)
	}
	t.Cleanup(releaseGemini)
	fixture := filepath.Join(c.home, "codex-workbench-fixture")
	writeF(t, fixture, "#!/bin/sh\nprintf '{\"type\":\"item.completed\",\"item\":{\"type\":\"agent_message\",\"text\":\"cwd=%s\"}}\\n' \"$PWD\"\nprintf '%s\\n' '{\"type\":\"thread.started\",\"thread_id\":\"fixture-thread\"}' '{\"type\":\"turn.completed\",\"usage\":{\"input_tokens\":7,\"output_tokens\":3}}'\n")
	if err := os.Chmod(fixture, 0o700); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(binPath, "chat", "--agent", "codex", "--workbench", "alpha")
	cmd.Env = []string{"HOME=" + c.home, "PATH=" + os.Getenv("PATH"), "COMMANDEM_CODEX_BIN=" + fixture}
	cmd.Stdin = strings.NewReader("{\"text\":\"probe\"}\n")
	var chatOut, chatErr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &chatOut, &chatErr
	if err := cmd.Run(); err != nil {
		t.Fatalf("workbench chat while base is full: %v\n%s%s", err, chatOut.String(), chatErr.String())
	}
	if !strings.Contains(chatOut.String(), "cwd=") ||
		!strings.Contains(chatOut.String(), filepath.Join("worktrees", "alpha-codex")) {
		t.Fatalf("chat did not execute in the workbench:\n%s%s", chatOut.String(), chatErr.String())
	}

	// It must be registered as its OWN project -- that distinct entry is what
	// gives the agent a lock slot of its own -- WITHOUT repointing the base.
	projects, _, _ := c.run("projects", "--include-workbenches")
	if !strings.Contains(projects, "alpha-codex") {
		t.Fatalf("workbench not registered as its own project:\n%s", projects)
	}
	if !strings.Contains(projects, repo) {
		t.Fatalf("base project's working_dir was disturbed:\n%s", projects)
	}

	// Nothing to land yet.
	out, _, code = c.run("workbench", "land", "codex", "alpha")
	if code != 0 || !strings.Contains(out, "already in sync") {
		t.Fatalf("empty land should be a clean no-op, got %d: %s", code, out)
	}

	// The agent commits in ITS tree.
	writeF(t, filepath.Join(wt, "feature.txt"), "agent work\n")
	for _, a := range [][]string{{"add", "-A"}, {"commit", "-q", "-m", "agent work"}} {
		if o, err := exec.Command("git", append([]string{"-C", wt}, a...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", a, err, o)
		}
	}

	// rm must REFUSE while the commit has not reached trunk.
	_, stderr, code = c.run("workbench", "rm", "codex", "alpha")
	if code == 0 {
		t.Fatal("rm must refuse to discard unlanded commits")
	}
	if !strings.Contains(stderr, "land") {
		t.Fatalf("the refusal must name the fix, got: %s", stderr)
	}

	// Land it.
	out, stderr, code = c.run("workbench", "land", "codex", "alpha")
	if code != 0 {
		t.Fatalf("land exited %d: %s%s", code, out, stderr)
	}
	if !strings.Contains(out, "landed 1 commit") {
		t.Fatalf("land did not report the landed commit: %s", out)
	}
	// The work is on trunk in the MAIN checkout.
	if _, err := os.Stat(filepath.Join(repo, "feature.txt")); err != nil {
		t.Fatalf("landed work missing from trunk: %v", err)
	}

	// And now rm is clean, because divergence is back to zero.
	out, stderr, code = c.run("workbench", "rm", "codex", "alpha")
	if code != 0 {
		t.Fatalf("rm after land exited %d: %s%s", code, out, stderr)
	}
	if _, err := os.Stat(wt); !os.IsNotExist(err) {
		t.Fatalf("worktree still present after rm")
	}
	projects, _, _ = c.run("projects", "--include-workbenches")
	if strings.Contains(projects, "alpha-codex") {
		t.Fatalf("registry entry survived rm:\n%s", projects)
	}
}

// TestWorkbenchLandRelaysInstallHookOutput pins the hookfix2 fix (2026-10-13):
// `commandem workbench land`'s fast-forward used to discard the merge
// subprocess's own stdout entirely (internal/workbench/git.go), so a Go
// change landed onto main silently dropped the post-merge installer's
// output -- including a FAILED `make install`, visible only via an
// easy-to-miss macOS notification. This installs the REAL hooks into the
// fixture repo's .git/hooks and drives a real `commandem workbench land`
// under COMMANDEM_HOOK_DRYRUN=1 (no build ever actually runs), asserting the
// installer's own "would run: make install" line reaches land's own stdout.
func TestWorkbenchLandRelaysInstallHookOutput(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	repo := c.gitRepo("hookland")
	// The real hook admits primary main; name the fixture before copying hooks.
	// This preserves the production allowlist and the output assertion.
	mustHookGit(t, c.home, repo, "branch", "-M", "main")

	hooksSrc, err := filepath.Abs(filepath.Join("..", "..", "scripts", "git-hooks"))
	if err != nil {
		t.Fatal(err)
	}
	hookDst := filepath.Join(repo, ".git", "hooks")
	if err := os.MkdirAll(hookDst, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"post-commit", "post-merge"} {
		b, err := os.ReadFile(filepath.Join(hooksSrc, name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(hookDst, name), b, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	if out, stderr, code := c.run("workbench", "new", "claude", "hookland"); code != 0 {
		t.Fatalf("workbench new exited %d: %s%s", code, out, stderr)
	}
	wt := filepath.Join(filepath.Dir(repo), "worktrees", "hookland-claude")

	// A Go change in the workbench, so the DRYRUN installer has something to
	// report on landing.
	if err := os.MkdirAll(filepath.Join(wt, "internal", "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wt, "internal", "x", "x.go"), []byte("package x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, a := range [][]string{{"add", "-A"}, {"commit", "-q", "-m", "go change"}} {
		if o, err := exec.Command("git", append([]string{"-C", wt}, a...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", a, err, o)
		}
	}

	out, stderr, code := c.runEnv([]string{"COMMANDEM_HOOK_DRYRUN=1"}, "workbench", "land", "claude", "hookland")
	if code != 0 {
		t.Fatalf("land exited %d: %s%s", code, out, stderr)
	}
	if !strings.Contains(out, "would run: make install") {
		t.Fatalf("land did not relay the post-merge installer's DRYRUN output:\n%s", out)
	}
}

// TestWorkbenchRefusesDirtyLand pins the rule that we never move an agent's
// uncommitted work: a dirty workbench is refused, not stashed.
func TestWorkbenchRefusesDirtyLand(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	repo := c.gitRepo("beta")
	if _, stderr, code := c.run("workbench", "new", "gemini", "beta"); code != 0 {
		t.Fatalf("new exited %d: %s", code, stderr)
	}
	wt := filepath.Join(filepath.Dir(repo), "worktrees", "beta-gemini")
	writeF(t, filepath.Join(wt, "scratch.txt"), "uncommitted\n")

	_, stderr, code := c.run("workbench", "land", "gemini", "beta")
	if code == 0 {
		t.Fatal("landing a dirty workbench must be refused")
	}
	if !strings.Contains(stderr, "never stashes") {
		t.Fatalf("refusal must explain why, got: %s", stderr)
	}
	// The uncommitted file must still be there, untouched.
	if b, err := os.ReadFile(filepath.Join(wt, "scratch.txt")); err != nil || string(b) != "uncommitted\n" {
		t.Fatalf("refused land disturbed the agent's work: %v %q", err, b)
	}
}

// TestWorkbenchLandRmSucceedsWhenRegistryEntryAlreadyAbsent pins a real false
// failure: `land --rm` re-observes the workbench fresh after a successful (or
// already-in-sync) land and removes it through removeWorkbenchState -- the
// same path `workbench rm` uses, which finishes by un-tracking the registry
// entry via registry.Remove. If that entry is ALREADY gone by the time
// removeWorkbenchState runs -- e.g. a concurrent `commandem remove` or a
// doctor sweep raced it -- the worktree/branch removal still succeeded and
// the registry already holds exactly the state --rm wants (no entry), so
// this must report SUCCESS, not exit 1. Before the fix, registry.Remove's
// "no registry entry for ..." error propagated straight through
// removeWorkbenchState's wrapping error and land --rm exited 1 even though
// the land (and the worktree/branch cleanup) both genuinely succeeded.
func TestWorkbenchLandRmSucceedsWhenRegistryEntryAlreadyAbsent(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	repo := c.gitRepo("gamma")
	if out, stderr, code := c.run("workbench", "new", "codex", "gamma"); code != 0 {
		t.Fatalf("workbench new exited %d: %s%s", code, out, stderr)
	}
	wt := filepath.Join(filepath.Dir(repo), "worktrees", "gamma-codex")
	if _, err := os.Stat(wt); err != nil {
		t.Fatalf("worktree not created at %s: %v", wt, err)
	}

	// Simulate the race: the workbench's registry entry is gone (e.g. a
	// concurrent `commandem remove`) while the worktree itself is still
	// there, clean, and in sync with trunk.
	if out, stderr, code := c.run("remove", "gamma-codex"); code != 0 {
		t.Fatalf("remove exited %d: %s%s", code, out, stderr)
	}

	out, stderr, code := c.run("workbench", "land", "codex", "gamma", "--rm")
	if code != 0 {
		t.Fatalf("land --rm with an already-absent registry entry should still succeed, exited %d: %s%s", code, out, stderr)
	}
	if !strings.Contains(stderr, "already absent") {
		t.Errorf("expected the already-absent case to be logged on stderr, got: %s", stderr)
	}
	// The worktree/branch were still removed through the real git plumbing,
	// independent of the registry race.
	if _, err := os.Stat(wt); !os.IsNotExist(err) {
		t.Fatalf("worktree still present after land --rm")
	}
}

// e2eBackdateCommit rewrites dir's HEAD commit date in place (amend, same
// content) -- used on the BASE repo before any workbench branches off it, so
// an unmodified (landed) workbench still inherits an old HEAD timestamp
// instead of reading as "now".
func e2eBackdateCommit(t *testing.T, dir string, age time.Duration) {
	t.Helper()
	ts := time.Now().Add(-age).Format(time.RFC3339)
	cmd := exec.Command("git", "-C", dir, "commit", "--amend", "--no-edit", "--date="+ts)
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@e.com",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@e.com",
		"GIT_AUTHOR_DATE="+ts, "GIT_COMMITTER_DATE="+ts)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git commit --amend: %v\n%s", err, out)
	}
}

func e2eBackdateDir(t *testing.T, dir string, age time.Duration) {
	t.Helper()
	old := time.Now().Add(-age)
	if err := os.Chtimes(dir, old, old); err != nil {
		t.Fatal(err)
	}
}

// TestWorkbenchPruneRemovesOnlyIdleEligible drives the REAL binary through
// `workbench prune`'s full lifecycle -- the trigger this verb exists for
// (owner, 2026-10-13): 203 Commandem workbenches / 453 GB accumulated
// because `land` deliberately keeps the worktree and nothing ever removed a
// finished one. Dry-run must change nothing; --apply must remove only the
// workbench that is clean, fully landed, and idle past --older-than, never
// one with unlanded commits.
func TestWorkbenchPruneRemovesOnlyIdleEligible(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	repo := c.gitRepo("prunable")
	// Backdate the repo's own base commit BEFORE any workbench branches off
	// it, so a workbench with no commits of its own still inherits an old
	// HEAD timestamp rather than reading as "now".
	e2eBackdateCommit(t, repo, 72*time.Hour)

	wt := func(agent string) string {
		return filepath.Join(filepath.Dir(repo), "worktrees", "prunable-"+agent)
	}

	// idle: landed (no commits of its own) + both activity signals backdated
	// past the default 48h bar -> eligible.
	if _, stderr, code := c.run("workbench", "new", "idle", "prunable"); code != 0 {
		t.Fatalf("new idle: %d %s", code, stderr)
	}
	e2eBackdateDir(t, wt("idle"), 72*time.Hour)

	// unlanded: a real commit that never reached trunk -> must survive both
	// the dry-run and the apply.
	if _, stderr, code := c.run("workbench", "new", "unlanded", "prunable"); code != 0 {
		t.Fatalf("new unlanded: %d %s", code, stderr)
	}
	unlandedDir := wt("unlanded")
	writeF(t, filepath.Join(unlandedDir, "feature.txt"), "agent work\n")
	for _, a := range [][]string{{"add", "-A"}, {"commit", "-q", "-m", "agent work"}} {
		if o, err := exec.Command("git", append([]string{"-C", unlandedDir}, a...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", a, err, o)
		}
	}
	e2eBackdateDir(t, unlandedDir, 72*time.Hour)

	// Dry-run: report the eligible one, but remove NOTHING.
	out, stderr, code := c.run("workbench", "prune", "prunable")
	if code != 0 {
		t.Fatalf("prune dry-run exited %d: %s%s", code, out, stderr)
	}
	if !strings.Contains(out, "prunable-idle") {
		t.Fatalf("dry-run report missing the eligible workbench:\n%s", out)
	}
	if !strings.Contains(out, "not landed") {
		t.Fatalf("dry-run report missing the unlanded skip reason:\n%s", out)
	}
	if strings.Contains(out, "removed workbench") {
		t.Fatalf("dry-run must never remove anything:\n%s", out)
	}
	for _, agent := range []string{"idle", "unlanded"} {
		if _, err := os.Stat(wt(agent)); err != nil {
			t.Fatalf("dry-run disturbed %s's worktree: %v", agent, err)
		}
	}

	// --apply: removes exactly the idle one.
	out, stderr, code = c.run("workbench", "prune", "prunable", "--apply")
	if code != 0 {
		t.Fatalf("prune --apply exited %d: %s%s", code, out, stderr)
	}
	if _, err := os.Stat(wt("idle")); !os.IsNotExist(err) {
		t.Fatalf("eligible workbench survived --apply (err=%v)", err)
	}
	if _, err := os.Stat(unlandedDir); err != nil {
		t.Fatalf("unlanded workbench was wrongly removed: %v", err)
	}
	if b, err := os.ReadFile(filepath.Join(unlandedDir, "feature.txt")); err != nil || string(b) != "agent work\n" {
		t.Fatalf("unlanded workbench's own commit was disturbed: %v %q", err, b)
	}

	projects, _, _ := c.run("projects", "--include-workbenches")
	if strings.Contains(projects, "prunable-idle") {
		t.Fatalf("registry entry for the removed workbench survived:\n%s", projects)
	}
	if !strings.Contains(projects, "prunable-unlanded") {
		t.Fatalf("registry entry for the kept workbench was removed:\n%s", projects)
	}
}

// TestWorkbenchLanesHiddenByDefault pins Mission 800's default-exclusion fix
// (2026-10-14): on the owner's real registry 191 of 264 registered projects
// turned out to be workbench lanes, swamping `status`/`stream`/`projects`/
// the web dashboard. RED before the fix (reverting filterSnapshotProjects's
// workbench branch, or dropping cmdProjects's exclusion, makes every
// assertion below that expects a lane to be ABSENT fail instead): a
// registered lane's own row appeared in every default listing exactly like
// a real project. GREEN after: `projects`/`status --json` hide the lane by
// default, show a per-base count/field instead, and `--include-workbenches`
// brings the lane back in both.
func TestWorkbenchLanesHiddenByDefault(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("gamma")
	if out, stderr, code := c.run("workbench", "new", "codex", "gamma"); code != 0 {
		t.Fatalf("workbench new exited %d: %s%s", code, out, stderr)
	}

	// `projects` (text): the lane's own row is gone, the base shows a count,
	// and a footer names how many lanes are hidden.
	out, _, code := c.run("projects")
	if code != 0 {
		t.Fatalf("projects exited %d", code)
	}
	if strings.Contains(out, "gamma-codex") {
		t.Fatalf("workbench lane row shown by default:\n%s", out)
	}
	if !strings.Contains(out, "gamma") || !strings.Contains(out, "(1 workbench)") {
		t.Fatalf("base project missing its per-lane workbench count:\n%s", out)
	}
	if !strings.Contains(out, "agent-workbench lane(s) hidden") {
		t.Fatalf("missing the hidden-lane footer:\n%s", out)
	}

	// `projects --include-workbenches`: the lane is back.
	out, _, code = c.run("projects", "--include-workbenches")
	if code != 0 {
		t.Fatalf("projects --include-workbenches exited %d", code)
	}
	if !strings.Contains(out, "gamma-codex") {
		t.Fatalf("--include-workbenches did not restore the lane row:\n%s", out)
	}

	// `status --json`: same exclusion, plus the additive workbench_count
	// field on the base project.
	statusOut, _, code := c.run("status", "--json")
	if code != 0 {
		t.Fatalf("status --json exited %d", code)
	}
	var statusReport struct {
		Sources struct {
			Polaris []struct {
				Name           string `json:"name"`
				WorkbenchCount int    `json:"workbench_count"`
			} `json:"polaris"`
		} `json:"sources"`
	}
	if err := json.Unmarshal([]byte(statusOut), &statusReport); err != nil {
		t.Fatalf("status --json: %v\n%s", err, statusOut)
	}
	var sawBase bool
	for _, p := range statusReport.Sources.Polaris {
		if p.Name == "gamma-codex" {
			t.Fatalf("workbench lane present in status --json sources.polaris by default: %+v", p)
		}
		if p.Name == "gamma" {
			sawBase = true
			if p.WorkbenchCount != 1 {
				t.Fatalf("gamma.workbench_count = %d, want 1", p.WorkbenchCount)
			}
		}
	}
	if !sawBase {
		t.Fatalf("base project gamma missing from status --json:\n%s", statusOut)
	}

	// `status --json --include-workbenches`: the lane is back.
	statusOut, _, code = c.run("status", "--json", "--include-workbenches")
	if code != 0 {
		t.Fatalf("status --json --include-workbenches exited %d", code)
	}
	if !strings.Contains(statusOut, `"gamma-codex"`) {
		t.Fatalf("--include-workbenches did not restore the lane from status --json:\n%s", statusOut)
	}
}
