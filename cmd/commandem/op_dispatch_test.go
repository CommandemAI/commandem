package main

// op_dispatch_test.go exercises P3 (Mission 850, task t-b7732e5f) end to
// end: `op start --execute` actually dispatching lanes through the real
// guarded runtime (runAcrossProjects) with a FAKE claude binary pinned via
// COMMANDEM_CLAUDE_BIN (the TestOpPlanDispatchesNothing / role_runtime_test.go
// precedent -- never a real provider call, never real spend), and the
// integrator running over real temporary git repositories.

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/operation"
	"github.com/CommandemAI/commandem/internal/registry"
)

// opDispatchFixtureEnv isolates the process env the way the project's other
// real-worktree dispatch tests do (swarm_conduct_public_test.go's
// preparePublicConductFixture): a private HOME/COMMANDEM_HOME, no inherited
// provider homes, and git config isolation so a host machine's global
// commit.gpgsign (or any other global git config) can never make a fixture
// commit hang or fail.
func opDispatchFixtureEnv(t *testing.T) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	for _, key := range []string{"POLARIS_HOME", "COMMANDEM_WORKSPACE", "COMMANDEM_AGENT_RUN", "COMMANDEM_PLUGIN",
		"CLAUDE_CONFIG_DIR", "CODEX_HOME", "GEMINI_CLI_HOME", "COMMANDEM_EGRESS_SANDBOX", "COMMANDEM_SANDBOX_WRITABLE"} {
		t.Setenv(key, "")
	}
	t.Setenv("COMMANDEM_AGENT_MEM_MB", "0")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
}

// opGitProject creates a real git repo (branch "main", one commit) holding
// the given commandem.toml body (name/working_dir are written for the
// caller), and registers it.
func opGitProject(t *testing.T, name, manifestBody string) string {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		c := exec.Command("git", append([]string{"-C", dir}, args...)...)
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git fixture %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-q", "-b", "main")
	run("config", "user.name", "fixture")
	run("config", "user.email", "fixture@users.noreply.github.com")
	run("config", "commit.gpgsign", "false")
	manifest := "name = \"" + name + "\"\nworking_dir = \"" + dir + "\"\n" + manifestBody
	if err := os.WriteFile(filepath.Join(dir, registry.ManifestName), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", registry.ManifestName)
	run("commit", "-qm", "init")
	if _, err := registry.Register(registry.ProjectConfig{Name: name, WorkingDir: dir}); err != nil {
		t.Fatal(err)
	}
	return dir
}

// opFakeClaudeThatWorks writes a fake claude binary that, for every turn:
// touches whichever "file-X.txt" name it finds among its OWN ARGUMENTS (the
// lane's task text is passed as a `claude -p "<prompt>" ...` argument, not on
// stdin -- confirmed empirically against TestAutopilotDefaultsToWorkerRole's
// own fake script, which captures "$@" the same way; see opGitProject
// callers' Mission titles), then emits ONE stream-json result line ending
// the turn with the AUTOPILOT_DONE sentinel. Extends that proven shape by
// also touching a file so the dispatch leaves a real branch for the
// integrator to evaluate.
func opFakeClaudeThatWorks(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "fake-claude-works")
	script := "#!/bin/sh\n" +
		`fname=$(printf '%s\n' "$@" | grep -o 'file-[a-zA-Z0-9]*\.txt' | head -1)` + "\n" +
		`[ -n "$fname" ] && touch "$fname"` + "\n" +
		`printf '%s\n' '{"type":"result","subtype":"success","result":"AUTOPILOT_DONE","session_id":"fake-op-session","total_cost_usd":0.01}'` + "\n"
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return bin
}

// opFakeClaudeNeverCalled is the "must never run" sentinel fake
// (TestOpPlanDispatchesNothing's own pattern): it touches marker and fails,
// so any dispatch it is accidentally invoked for turns into a loud,
// unambiguous test failure.
func opFakeClaudeNeverCalled(t *testing.T) (bin, marker string) {
	t.Helper()
	marker = filepath.Join(t.TempDir(), "fake-claude-was-called")
	bin = filepath.Join(t.TempDir(), "fake-claude-refuses")
	script := "#!/bin/sh\ntouch " + marker + "\nexit 1\n"
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return bin, marker
}

// opFakeClaudeCrashesCounting writes a fake claude that ALWAYS exits 1 (a
// genuine crash -- no branch, no AUTOPILOT_DONE), recording one marker file
// per invocation (via mktemp, so concurrent/sequential calls never collide)
// in countDir -- so a test can assert EXACTLY how many times it ran, not
// just whether it ran at all (audit finding #1: proving a dependent stage
// never dispatches needs a call COUNT, a single "was it ever called" marker
// can't distinguish "ran once" from "ran twice").
func opFakeClaudeCrashesCounting(t *testing.T) (bin, countDir string) {
	t.Helper()
	countDir = t.TempDir()
	bin = filepath.Join(t.TempDir(), "fake-claude-crashes")
	script := "#!/bin/sh\n" +
		`mktemp "` + countDir + `/call-XXXXXX" >/dev/null` + "\n" +
		"exit 1\n"
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return bin, countDir
}

func opCallCount(t *testing.T, countDir string) int {
	t.Helper()
	entries, err := os.ReadDir(countDir)
	if err != nil {
		t.Fatal(err)
	}
	return len(entries)
}

func opDecodeOperation(t *testing.T, out string) operation.Operation {
	t.Helper()
	var env struct {
		Operation operation.Operation `json:"operation"`
	}
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("decode operation: %v\n%s", err, out)
	}
	return env.Operation
}

// TestOpStartExecuteDispatchesAndAdvancesStages is the GREEN path for task
// t-b7732e5f scope (a): `op start --execute` dispatches stage 0's lane for
// real (through the guarded runAcrossProjects core), auto-merges it once the
// integrator's gate-honesty + full-suite evidence both hold, and ONLY THEN
// advances to stage 1 (a dependent Mission in a SEPARATE project) -- proving
// "advancing stages as dependencies finish" rather than firing every stage
// at once.
func TestOpStartExecuteDispatchesAndAdvancesStages(t *testing.T) {
	opGateFixtureEnv(t)
	opRouteFixturePrivateClaudeCatalog(t)
	dirA := opGitProject(t, "proja", `check_command = "true"

[op]
missions = ["m-0000000a"]

[[mission]]
id = "m-0000000a"
title = "file-a.txt"
status = "now"
`)
	dirB := opGitProject(t, "projb", `check_command = "true"

[op]
missions = ["m-0000000b"]

[[mission]]
id = "m-0000000b"
title = "file-b.txt"
status = "now"
depends_on = ["proja@m-0000000a"]
`)
	// Repository health is independent of each Mission outcome gate.
	opGateFixtureContract(t, dirA, "proja", "m-0000000a", "outcome.json", "test -f file-a.txt")
	opGateFixtureContract(t, dirB, "projb", "m-0000000b", "outcome.json", "test -f file-b.txt")
	t.Setenv("COMMANDEM_CLAUDE_BIN", opFakeClaudeThatWorks(t))

	code, out := execVerb(t, "op", "plan", "--stage", "--json")
	if code != 0 {
		t.Fatalf("op plan --stage: %d %s", code, out)
	}
	var planEnv struct {
		Plan struct {
			Operation operation.Operation `json:"operation"`
		} `json:"plan"`
	}
	if err := json.Unmarshal([]byte(out), &planEnv); err != nil {
		t.Fatalf("decode plan: %v\n%s", err, out)
	}
	id := planEnv.Plan.Operation.ID
	if id == "" {
		t.Fatalf("no operation id staged: %s", out)
	}
	if n := len(opShowOperation(t, id).Stages); n != 2 {
		t.Fatalf("want 2 stages (dependency-ordered), got %d: %+v", n, opShowOperation(t, id))
	}

	code, out = execVerbStdout(t, "op", "start", id, "--execute", "--yes", "--json")
	if code != 0 {
		t.Fatalf("op start --execute: %d %s\nproja log:\n%s\nprojb log:\n%s", code, out, gitLog(t, dirA), gitLog(t, dirB))
	}
	final := opDecodeOperation(t, out)
	if final.Status != operation.StatusFinished {
		t.Fatalf("status = %s, want finished: %+v", final.Status, final)
	}
	for i, st := range final.Stages {
		if st.Integration == nil || st.Integration.Status != "passed" {
			t.Fatalf("stage %d integration = %+v, want passed", i, st.Integration)
		}
		for _, l := range st.Lanes {
			if l.State != operation.LaneIntegrated {
				t.Fatalf("stage %d lane %s state = %s, want integrated", i, l.ID, l.State)
			}
		}
	}
	if _, err := os.Stat(filepath.Join(dirA, "file-a.txt")); err != nil {
		t.Errorf("file-a.txt not on proja's trunk after auto-merge: %v\nlog:\n%s", err, gitLog(t, dirA))
	}
	if _, err := os.Stat(filepath.Join(dirB, "file-b.txt")); err != nil {
		t.Errorf("file-b.txt not on projb's trunk after auto-merge: %v\nlog:\n%s", err, gitLog(t, dirB))
	}
}

// TestOpStartExecuteCrashedLaneNeverIntegratesAndBlocksDependent is the
// RED-before/GREEN-after test for audit finding #1 (2026-10-15, CONFIRMED by
// a real run with a fake claude that exits 1): opApplyDispatchResults used
// to promote ANY Branch=="" lane straight to LaneIntegrated, with no check
// of res.Err/Reason at all. A genuinely CRASHED lane (the agent's process
// exited nonzero, produced no branch, and never declared done) was
// indistinguishable from an honest no-op -- the whole operation reported
// "finished", and a dependent stage would have dispatched on work that
// never actually ran.
//
// This drives the PRODUCTION path (`op start --execute` over two real git
// projects with a real dependency edge) rather than calling
// opApplyDispatchResults directly, so it proves the fix end to end: stage 0's
// lane crashes (fake claude exits 1 every time, counted via
// opFakeClaudeCrashesCounting), and the assertions are that (a) the crashed
// lane is NEVER promoted to LaneIntegrated, (b) stage 0's Integration is
// "failed" with the crash evidence attached, (c) the OPERATION's derived
// status is "degraded", never "finished", and (d) the fake claude was called
// EXACTLY ONCE -- proving stage 1 (projb, which depends on proja's Mission)
// never dispatched on the unfinished dependency.
func TestOpStartExecuteCrashedLaneNeverIntegratesAndBlocksDependent(t *testing.T) {
	opDispatchFixtureEnv(t)
	opRouteFixturePrivateClaudeCatalog(t)
	opGitProject(t, "proja", `check_command = "test -f file-a.txt"

[op]
missions = ["m-0000000a"]

[[mission]]
id = "m-0000000a"
title = "file-a.txt"
status = "now"
`)
	opGitProject(t, "projb", `check_command = "test -f file-b.txt"

[op]
missions = ["m-0000000b"]

[[mission]]
id = "m-0000000b"
title = "file-b.txt"
status = "now"
depends_on = ["proja@m-0000000a"]
`)
	bin, countDir := opFakeClaudeCrashesCounting(t)
	t.Setenv("COMMANDEM_CLAUDE_BIN", bin)

	code, out := execVerb(t, "op", "plan", "--stage", "--json")
	if code != 0 {
		t.Fatalf("op plan --stage: %d %s", code, out)
	}
	var planEnv struct {
		Plan struct {
			Operation operation.Operation `json:"operation"`
		} `json:"plan"`
	}
	if err := json.Unmarshal([]byte(out), &planEnv); err != nil {
		t.Fatalf("decode plan: %v\n%s", err, out)
	}
	id := planEnv.Plan.Operation.ID
	if id == "" || len(planEnv.Plan.Operation.Stages) != 2 {
		t.Fatalf("expected a 2-stage dependency-ordered plan: %s", out)
	}

	// Preserve the scheduler diagnostic without gating on exit: a crashed
	// provider legitimately returns nonzero, and the state assertions below
	// remain the outcome contract.
	code, out = execVerb(t, "op", "start", id, "--execute", "--yes", "--json")
	t.Logf("scheduler exit %d: %s", code, out)

	final := opShowOperation(t, id)
	if final.Status != operation.StatusDegraded {
		t.Fatalf("operation status = %s, want degraded (a crashed lane must never let the op report finished): %+v", final.Status, final)
	}
	if len(final.Stages) != 2 {
		t.Fatalf("want 2 stages: %+v", final.Stages)
	}
	stage0 := final.Stages[0]
	if len(stage0.Lanes) != 1 {
		t.Fatalf("want 1 lane in stage 0: %+v", stage0)
	}
	lane0 := stage0.Lanes[0]
	if lane0.State == operation.LaneIntegrated {
		t.Fatalf("crashed lane %s was promoted to LaneIntegrated -- it must never be (branch=%q err=%q reason=%q)",
			lane0.ID, lane0.Branch, lane0.Err, lane0.Reason)
	}
	if stage0.Integration == nil || stage0.Integration.Status != "failed" {
		t.Fatalf("stage 0 integration = %+v, want a failed record naming the crashed lane", stage0.Integration)
	}
	// Stage 1 (projb) must never have been dispatched at all: its lane stays
	// LanePlanned, and the fake claude's call count proves it was invoked
	// exactly once (for proja's lane), never for projb's.
	stage1 := final.Stages[1]
	if len(stage1.Lanes) != 1 || stage1.Lanes[0].State != operation.LanePlanned {
		t.Fatalf("stage 1 lane should still be planned (never dispatched): %+v", stage1.Lanes)
	}
	if n := opCallCount(t, countDir); n != 1 {
		t.Fatalf("fake claude was called %d time(s), want exactly 1 (proja only) -- stage 1 must never dispatch on proja's unfinished work", n)
	}
	completionCache, completionCacheErr := operation.Open().Load(id)
	if completionCacheErr != nil || len(completionCache.Stages) != 2 {
		t.Fatal("INVALID_FAILED_COMPLETION_CACHE_READ")
	}
	if completionCache.Status != operation.StatusDegraded || completionCache.Stages[0].Status != operation.StageDegraded || completionCache.Stages[1].Status != operation.StagePending {
		t.Errorf("FAILED_INTEGRATION_CACHE_WAS_NOT_DEGRADED: operation=%s parent=%s child=%s", completionCache.Status, completionCache.Stages[0].Status, completionCache.Stages[1].Status)
	}

}

func opShowOperation(t *testing.T, id string) operation.Operation {
	t.Helper()
	code, out := execVerb(t, "op", "show", id, "--json")
	if code != 0 {
		t.Fatalf("op show %s: %d %s", id, code, out)
	}
	return opDecodeOperation(t, out)
}

func gitLog(t *testing.T, dir string) string {
	t.Helper()
	out, _ := exec.Command("git", "-C", dir, "log", "--oneline", "--all").CombinedOutput()
	return string(out)
}

// TestOpStartResumeHonorsManualOverride is the RED/GREEN test for audit
// finding #4 (2026-10-15): opStart's NON-DRAFT ("resume") path never called
// resolveAutoIntegrate at all, so `op start <id> --execute --manual` on an
// op already authorized AUTO (the default) silently ignored --manual and
// still auto-merged. This authorizes WITHOUT --execute first (so the op
// reaches "scheduled" with AutoIntegrate=true persisted and nothing yet
// dispatched), then drives the actual buggy code path: a SECOND, SEPARATE
// `op start <id> --execute --manual` call. --manual must be honored (the
// safe, narrowing direction): the record's AutoIntegrate flips to false, and
// the real dispatch that follows lands in awaiting_review, never merged.
func TestOpStartResumeHonorsManualOverride(t *testing.T) {
	opGateFixtureEnv(t)
	opRouteFixturePrivateClaudeCatalog(t)
	dir := opGitProject(t, "demo", `check_command = "true"

[op]
missions = ["m-0000000a"]

[[mission]]
id = "m-0000000a"
title = "file-a.txt"
status = "now"
`)
	// Repository health is independent of the Mission outcome gate.
	opGateFixtureContract(t, dir, "demo", "m-0000000a", "outcome.json", "test -f file-a.txt")
	t.Setenv("COMMANDEM_CLAUDE_BIN", opFakeClaudeThatWorks(t))

	code, out := execVerb(t, "op", "plan", "--stage", "--json")
	if code != 0 {
		t.Fatalf("op plan --stage: %d %s", code, out)
	}
	var planEnv struct {
		Plan struct {
			Operation operation.Operation `json:"operation"`
		} `json:"plan"`
	}
	if err := json.Unmarshal([]byte(out), &planEnv); err != nil {
		t.Fatalf("decode plan: %v\n%s", err, out)
	}
	id := planEnv.Plan.Operation.ID

	// Authorize only (no --execute): status -> scheduled, AutoIntegrate ->
	// true (the built-in default), nothing dispatched yet.
	if code, out := execVerb(t, "op", "start", id, "--yes"); code != 0 {
		t.Fatalf("op start (authorize only): %d %s", code, out)
	}
	authorized := opShowOperation(t, id)
	if !authorized.AutoIntegrate {
		t.Fatalf("expected AutoIntegrate=true right after plain authorization: %+v", authorized)
	}

	// THE buggy path: a SEPARATE `op start --execute --manual` call resuming
	// an already-authorized (auto) op.
	code, out = execVerbStdout(t, "op", "start", id, "--execute", "--manual", "--yes", "--json")
	if code != 0 {
		t.Fatalf("op start --execute --manual (resume): %d %s", code, out)
	}
	final := opDecodeOperation(t, out)
	if final.AutoIntegrate {
		t.Fatal("--manual on the RESUME path must flip AutoIntegrate to false, not silently ignore it")
	}
	if len(final.Stages) != 1 || final.Stages[0].Integration == nil || final.Stages[0].Integration.Status != "awaiting_review" {
		t.Fatalf("stage 0 = %+v, want awaiting_review (manual honored on resume, not merged)", final.Stages[0])
	}
	if _, err := os.Stat(filepath.Join(dir, "file-a.txt")); err == nil {
		t.Fatal("file-a.txt must NOT be on trunk -- --manual on resume was supposed to block the auto-merge")
	}
}

// TestOpStartResumeRefusesAutoIntegrateWidening is audit finding #4's other
// required direction: --auto-integrate on the RESUME path must be REFUSED
// outright (widening a merge policy is an authorization-time decision, never
// something a resume can grant itself), proven with a "must never be called"
// fake claude so a refusal that still somehow dispatched would be caught.
func TestOpStartResumeRefusesAutoIntegrateWidening(t *testing.T) {
	opDispatchFixtureEnv(t)
	opRouteFixturePrivateClaudeCatalog(t)
	opGitProject(t, "demo", `check_command = "test -f file-a.txt"

[op]
missions = ["m-0000000a"]

[[mission]]
id = "m-0000000a"
title = "file-a.txt"
status = "now"
`)
	bin, marker := opFakeClaudeNeverCalled(t)
	t.Setenv("COMMANDEM_CLAUDE_BIN", bin)

	code, out := execVerb(t, "op", "plan", "--stage", "--json")
	if code != 0 {
		t.Fatalf("op plan --stage: %d %s", code, out)
	}
	var planEnv struct {
		Plan struct {
			Operation operation.Operation `json:"operation"`
		} `json:"plan"`
	}
	if err := json.Unmarshal([]byte(out), &planEnv); err != nil {
		t.Fatalf("decode plan: %v\n%s", err, out)
	}
	id := planEnv.Plan.Operation.ID

	// Authorize as MANUAL explicitly (no --execute): AutoIntegrate -> false.
	if code, out := execVerb(t, "op", "start", id, "--manual", "--yes"); code != 0 {
		t.Fatalf("op start --manual (authorize only): %d %s", code, out)
	}
	authorized := opShowOperation(t, id)
	if authorized.AutoIntegrate {
		t.Fatalf("expected AutoIntegrate=false right after --manual authorization: %+v", authorized)
	}

	// THE buggy direction: a resume may never WIDEN to auto-integrate.
	if code, out := execVerb(t, "op", "start", id, "--execute", "--auto-integrate", "--yes"); code == 0 {
		t.Fatalf("op start --execute --auto-integrate on a resume unexpectedly succeeded: %s", out)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("the fake claude binary was invoked -- a refused --auto-integrate widening must dispatch NOTHING")
	}
	final := opShowOperation(t, id)
	if final.AutoIntegrate {
		t.Fatal("AutoIntegrate must still be false -- the refused --auto-integrate call must never have taken effect")
	}
}

// TestOpStartExecuteKillSentinelStopsDispatch is the RED/GREEN pair for the
// operation's own kill/stop sentinel (task t-b7732e5f's required evidence):
// `op stop` before `op start --execute` must mean the lane is NEVER
// dispatched -- proven with a fake claude that fails loudly if ever invoked
// (the TestOpPlanDispatchesNothing pattern), not merely by asserting a
// status string.
func TestOpStartExecuteKillSentinelStopsDispatch(t *testing.T) {
	opDispatchFixtureEnv(t)
	opRouteFixturePrivateClaudeCatalog(t)
	opGitProject(t, "demo", `check_command = "test -f file-a.txt"

[op]
missions = ["m-0000000a"]

[[mission]]
id = "m-0000000a"
title = "file-a.txt"
status = "now"
`)
	bin, marker := opFakeClaudeNeverCalled(t)
	t.Setenv("COMMANDEM_CLAUDE_BIN", bin)

	code, out := execVerb(t, "op", "plan", "--stage", "--json")
	if code != 0 {
		t.Fatalf("op plan --stage: %d %s", code, out)
	}
	var planEnv struct {
		Plan struct {
			Operation operation.Operation `json:"operation"`
		} `json:"plan"`
	}
	if err := json.Unmarshal([]byte(out), &planEnv); err != nil {
		t.Fatalf("decode plan: %v\n%s", err, out)
	}
	id := planEnv.Plan.Operation.ID

	if code, out := execVerb(t, "op", "start", id, "--yes"); code != 0 {
		t.Fatalf("op start (authorize only): %d %s", code, out)
	}
	if code, out := execVerb(t, "op", "stop", id); code != 0 {
		t.Fatalf("op stop: %d %s", code, out)
	}

	// A stopped operation refuses --execute outright (the same "nothing to
	// start" shape a terminal op already gets) -- the point under test is
	// that the fake claude binary, which fails loudly if ever invoked, is
	// never called.
	if code, out := execVerb(t, "op", "start", id, "--execute", "--yes"); code == 0 {
		t.Fatalf("op start --execute after stop unexpectedly succeeded: %s", out)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("the fake claude binary was invoked -- a stop request must dispatch NOTHING")
	}
	final := opShowOperation(t, id)
	if final.Status != operation.StatusStopped {
		t.Fatalf("status = %s, want stopped", final.Status)
	}
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	if n := len(store.ListRuns()); n != 0 {
		t.Fatalf("got %d AgentRun(s); a stopped operation must dispatch zero", n)
	}
}

// TestOpStartExecuteManualPrefThenManualIntegrate is the RED/GREEN pair for
// the owner's manual-override preference (task t-b7732e5f scope): with
// --manual, a stage whose gate evidence and stacked suite are BOTH good
// still does NOT auto-merge -- it lands in awaiting_review, trunk untouched
// -- until the owner explicitly runs `op integrate --execute`.
func TestOpStartExecuteManualPrefThenManualIntegrate(t *testing.T) {
	opGateFixtureEnv(t)
	opRouteFixturePrivateClaudeCatalog(t)
	dir := opGitProject(t, "demo", `check_command = "true"

[op]
missions = ["m-0000000a"]

[[mission]]
id = "m-0000000a"
title = "file-a.txt"
status = "now"
`)
	// Repository health is independent of the Mission outcome gate.
	opGateFixtureContract(t, dir, "demo", "m-0000000a", "outcome.json", "test -f file-a.txt")
	t.Setenv("COMMANDEM_CLAUDE_BIN", opFakeClaudeThatWorks(t))

	code, out := execVerb(t, "op", "plan", "--stage", "--json")
	if code != 0 {
		t.Fatalf("op plan --stage: %d %s", code, out)
	}
	var planEnv struct {
		Plan struct {
			Operation operation.Operation `json:"operation"`
		} `json:"plan"`
	}
	if err := json.Unmarshal([]byte(out), &planEnv); err != nil {
		t.Fatalf("decode plan: %v\n%s", err, out)
	}
	id := planEnv.Plan.Operation.ID

	code, out = execVerbStdout(t, "op", "start", id, "--manual", "--execute", "--yes", "--json")
	if code != 0 {
		t.Fatalf("op start --manual --execute: %d %s", code, out)
	}
	final := opDecodeOperation(t, out)
	if final.AutoIntegrate {
		t.Fatal("--manual must freeze AutoIntegrate=false on the record")
	}
	if len(final.Stages) != 1 || final.Stages[0].Integration == nil || final.Stages[0].Integration.Status != "awaiting_review" {
		t.Fatalf("stage 0 = %+v, want awaiting_review", final.Stages[0])
	}
	if !final.Stages[0].Integration.LaneVerdicts[0].Eligible {
		t.Fatalf("the evidence was honest; refusal must be attributed to the preference, not the gate: %+v", final.Stages[0].Integration.LaneVerdicts[0])
	}
	if _, err := os.Stat(filepath.Join(dir, "file-a.txt")); err == nil {
		t.Fatal("file-a.txt must NOT be on trunk while AutoIntegrate is off")
	}

	completionCache, completionCacheErr := operation.Open().Load(id)
	if completionCacheErr != nil || len(completionCache.Stages) != 1 || completionCache.AutoIntegrate {
		t.Fatal("INVALID_MANUAL_COMPLETION_CACHE_READ")
	}
	if completionCache.Status != operation.StatusDegraded || completionCache.Stages[0].Status != operation.StageAwaitingReview {
		t.Errorf("MANUAL_REVIEW_CACHE_WAS_FORCED_TERMINAL: operation=%s stage=%s", completionCache.Status, completionCache.Stages[0].Status)
	}

	// The manual escape valve: an explicit, owner-typed `op integrate
	// --execute` lands it anyway, because the evidence already supports it.
	code, out = execVerbStdout(t, "op", "integrate", id, "--execute", "--json")
	if code != 0 {
		t.Fatalf("op integrate --execute: %d %s", code, out)
	}
	if _, err := os.Stat(filepath.Join(dir, "file-a.txt")); err != nil {
		t.Fatalf("file-a.txt should be on trunk after manual `op integrate --execute`: %v", err)
	}
	final = opShowOperation(t, id)
	if final.Status != operation.StatusFinished {
		t.Fatalf("status after manual integrate = %s, want finished: %+v", final.Status, final)
	}
	completionCache, completionCacheErr = operation.Open().Load(id)
	if completionCacheErr != nil || len(completionCache.Stages) != 1 || completionCache.AutoIntegrate {
		t.Fatal("INVALID_MANUAL_INTEGRATION_CACHE_READ")
	}
	if completionCache.Status != operation.StatusFinished || completionCache.Stages[0].Status != operation.StageDone {
		t.Errorf("EXPLICIT_MANUAL_INTEGRATION_CACHE_NOT_FINISHED: operation=%s stage=%s", completionCache.Status, completionCache.Stages[0].Status)
	}

}

// TestOpStartAndOpIntegrateRefusedInUnattendedRun extends the existing
// self-gate coverage (TestOpSelfGateRefusesMutatingActionsInsideUnattendedRun)
// to the two new P3 mutating paths: `op start --execute` and
// `op integrate --execute` must both be refused inside an unattended agent
// run or a plugin invocation, exactly like `op start`/`op adjust` already are
// -- a run must never authorize or dispatch its own operation.
func TestOpStartAndOpIntegrateRefusedInUnattendedRun(t *testing.T) {
	opDispatchFixtureEnv(t)
	opGitProject(t, "demo", `check_command = "test -f file-a.txt"

[op]
missions = ["m-0000000a"]

[[mission]]
id = "m-0000000a"
title = "file-a.txt"
status = "now"
`)
	bin, marker := opFakeClaudeNeverCalled(t)
	t.Setenv("COMMANDEM_CLAUDE_BIN", bin)

	code, out := execVerb(t, "op", "plan", "--stage", "--json")
	if code != 0 {
		t.Fatalf("op plan --stage: %d %s", code, out)
	}
	var planEnv struct {
		Plan struct {
			Operation operation.Operation `json:"operation"`
		} `json:"plan"`
	}
	if err := json.Unmarshal([]byte(out), &planEnv); err != nil {
		t.Fatalf("decode plan: %v\n%s", err, out)
	}
	id := planEnv.Plan.Operation.ID

	for _, envVar := range []string{"COMMANDEM_AGENT_RUN", "COMMANDEM_PLUGIN"} {
		t.Run(envVar, func(t *testing.T) {
			t.Setenv(envVar, "1")
			defer t.Setenv(envVar, "")
			if code, out := execVerb(t, "op", "start", id, "--execute", "--yes"); code == 0 || !strings.Contains(out, "refused inside an unattended agent") {
				t.Fatalf("op start --execute under %s: code=%d out=%s", envVar, code, out)
			}
			if code, out := execVerb(t, "op", "integrate", id, "--execute"); code == 0 || !strings.Contains(out, "refused inside an unattended agent") {
				t.Fatalf("op integrate --execute under %s: code=%d out=%s", envVar, code, out)
			}
		})
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("the fake claude binary was invoked from inside a refused unattended/plugin call")
	}
}

// TestOpStartExecuteCarriesLaneMissionRefOntoReceipt is Mission m-fed79cd3's
// op-dispatch case: a lane in `op start --execute` already knows its own
// durable operation.Lane.MissionRef (resolved at `op plan` time from the
// project's declared `[op] missions`), and that reference must ride through
// opDispatchStage -> runAcrossProjects -> registerFleetRun/finishFleetRun
// onto the lane's AgentRun and its finished receipt -- not get dropped on
// the way, the same gap AgentRun/Receipt had everywhere before this Mission.
func TestOpStartExecuteCarriesLaneMissionRefOntoReceipt(t *testing.T) {
	opGateFixtureEnv(t)
	opRouteFixturePrivateClaudeCatalog(t)
	dir := opGitProject(t, "proja", `check_command = "true"

[op]
missions = ["m-0000000a"]

[[mission]]
id = "m-0000000a"
title = "file-a.txt"
status = "now"
`)
	opGateFixtureContract(t, dir, "proja", "m-0000000a", "outcome.json", "test -f file-a.txt")
	t.Setenv("COMMANDEM_CLAUDE_BIN", opFakeClaudeThatWorks(t))

	code, out := execVerb(t, "op", "plan", "--stage", "--json")
	if code != 0 {
		t.Fatalf("op plan --stage: %d %s", code, out)
	}
	var planEnv struct {
		Plan struct {
			Operation operation.Operation `json:"operation"`
		} `json:"plan"`
	}
	if err := json.Unmarshal([]byte(out), &planEnv); err != nil {
		t.Fatalf("decode plan: %v\n%s", err, out)
	}
	planned := planEnv.Plan.Operation
	id := planned.ID
	if id == "" {
		t.Fatalf("no operation id staged: %s", out)
	}
	if len(planned.Stages) != 1 || len(planned.Stages[0].Lanes) != 1 {
		t.Fatalf("want 1 stage with 1 lane, got %+v", planned.Stages)
	}
	wantRef := planned.Stages[0].Lanes[0].MissionRef
	if wantRef != "proja@m-0000000a" {
		t.Fatalf("lane MissionRef = %q, want %q", wantRef, "proja@m-0000000a")
	}

	code, out = execVerbStdout(t, "op", "start", id, "--execute", "--yes", "--json")
	if code != 0 {
		t.Fatalf("op start --execute: %d %s", code, out)
	}
	final := opDecodeOperation(t, out)
	if final.Status != operation.StatusFinished {
		t.Fatalf("status = %s, want finished: %+v", final.Status, final)
	}

	rcode, receiptsOut := execVerbStdout(t, "queue", "--receipts", "--json")
	if rcode != 0 {
		t.Fatalf("queue --receipts --json exit %d", rcode)
	}
	var decoded struct {
		Receipts []struct {
			Project    string `json:"project"`
			Kind       string `json:"kind"`
			MissionRef string `json:"mission_ref"`
		} `json:"receipts"`
	}
	if err := json.Unmarshal([]byte(receiptsOut), &decoded); err != nil {
		t.Fatalf("decode receipts: %v\n%s", err, receiptsOut)
	}
	found := false
	for _, r := range decoded.Receipts {
		if r.Project == "proja" && r.Kind == "op" {
			found = true
			if r.MissionRef != wantRef {
				t.Errorf("receipt mission_ref = %q, want %q (the lane's own)", r.MissionRef, wantRef)
			}
		}
	}
	if !found {
		t.Fatalf("no op receipt found for proja:\n%s", receiptsOut)
	}
}
