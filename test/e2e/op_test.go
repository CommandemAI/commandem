package e2e

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/gatecontract"
)

// TestOpPlanDispatchesNothingAndStartAuthorizesOnly is the P2 e2e case for
// Mission 850's `op` verb (the operation runner design note (internal)): it drives the
// REAL compiled binary (not an in-process cobra.Command, the cmd/commandem
// unit tests' TestOpPlanDispatchesNothing already covers that) through
// plan -> stage -> start -> status over a real registered project with a
// real commandem.toml `[op]` eligibility table, proving the explicit P2
// acceptance requirement: `op plan` spends nothing and dispatches nothing.
//
// The proof: COMMANDEM_CLAUDE_BIN points at a fake "claude" that writes a
// marker file and exits 1 if ever invoked -- a runner that FAILS IF CALLED.
// `op plan --stage` and `op start --yes` both succeed and the marker never
// appears, so nothing in either command path ever shelled out to an agent.
func TestOpPlanDispatchesNothingAndStartAuthorizesOnly(t *testing.T) {
	t.Parallel()
	c := newCLI(t)

	repo := filepath.Join(c.home, "Code", "op-e2e")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	writeF(t, filepath.Join(repo, "commandem.toml"),
		"name = \"op-e2e\"\n\n[op]\nmissions = [\"m-0000000a\"]\n\n"+
			"[[mission]]\nid = \"m-0000000a\"\ntitle = \"Ship the e2e thing\"\nstatus = \"now\"\n")
	writeF(t, filepath.Join(repo, "README.md"), "scratch op e2e repo\n")
	for _, a := range [][]string{
		{"init", "-q", "-b", "main"}, {"config", "user.email", "t@e.com"}, {"config", "user.name", "t"},
		{"add", "-A"}, {"commit", "-q", "-m", "init"},
	} {
		if out, err := exec.Command("git", append([]string{"-C", repo}, a...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", a, err, out)
		}
	}
	if _, stderr, code := c.run("add", repo); code != 0 {
		t.Fatalf("add: exit %d: %s", code, stderr)
	}

	marker := filepath.Join(c.home, "fake-claude-was-called")
	fake := filepath.Join(c.home, "fake-claude")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\ntouch '"+marker+"'\nexit 1\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	env := []string{"COMMANDEM_CLAUDE_BIN=" + fake, "CLAUDE_CONFIG_DIR=" + opE2EPrivateRouteCatalog(t, c)}

	planOut, planErr, code := c.runEnv(env, "op", "plan", "--stage", "--json")
	if code != 0 {
		t.Fatalf("op plan --stage: exit %d: %s %s", code, planOut, planErr)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("op plan invoked the fake claude binary -- it must dispatch NOTHING")
	}
	var planEnv struct {
		Plan struct {
			Operation struct {
				ID     string `json:"id"`
				Status string `json:"status"`
				Stages []struct {
					Lanes []struct {
						Project string `json:"project"`
						Title   string `json:"title"`
					} `json:"lanes"`
				} `json:"stages"`
			} `json:"operation"`
		} `json:"plan"`
	}
	if err := json.Unmarshal([]byte(planOut), &planEnv); err != nil {
		t.Fatalf("decode op plan --json: %v\n%s", err, planOut)
	}
	op := planEnv.Plan.Operation
	if op.Status != "draft" {
		t.Fatalf("staged operation status = %q, want draft", op.Status)
	}
	if len(op.Stages) != 1 || len(op.Stages[0].Lanes) != 1 || op.Stages[0].Lanes[0].Project != "op-e2e" || op.Stages[0].Lanes[0].Title != "Ship the e2e thing" {
		t.Fatalf("staged operation did not pick up the real eligible Mission: %+v", op)
	}

	startOut, startErr, code := c.runEnv(env, "op", "start", op.ID, "--yes")
	if code != 0 {
		t.Fatalf("op start: exit %d: %s %s", code, startOut, startErr)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("op start invoked the fake claude binary -- P2 validates and persists only, it must never dispatch")
	}
	if !strings.Contains(startOut, "authorized") {
		t.Fatalf("op start output = %q, want it to confirm authorization", startOut)
	}

	statusOut, statusErr, code := c.runEnv(env, "op", "status", op.ID, "--json")
	if code != 0 {
		t.Fatalf("op status: exit %d: %s %s", code, statusOut, statusErr)
	}
	var statusEnv struct {
		Status struct {
			Status string `json:"status"`
		} `json:"status"`
	}
	if err := json.Unmarshal([]byte(statusOut), &statusEnv); err != nil {
		t.Fatalf("decode op status --json: %v\n%s", err, statusOut)
	}
	if statusEnv.Status.Status != "scheduled" {
		t.Fatalf("op status after start = %q, want scheduled", statusEnv.Status.Status)
	}

	// Final structural confirmation: nothing in this whole flow ever touched
	// the fleet's EXECUTION queue -- `queue --json` (the agents.Store) stays
	// empty, because op plan/start only ever write the operation's own
	// draft/scheduled store, never an AgentRun.
	queueOut, queueErr, code := c.run("queue", "--json")
	if code != 0 {
		t.Fatalf("queue --json: exit %d: %s %s", code, queueOut, queueErr)
	}
	var queueEnv struct {
		Runs []any `json:"runs"`
	}
	if err := json.Unmarshal([]byte(queueOut), &queueEnv); err != nil {
		t.Fatalf("decode queue --json: %v\n%s", err, queueOut)
	}
	if len(queueEnv.Runs) != 0 {
		t.Fatalf("queue --json after op plan+start has %d run(s), want 0 (nothing dispatched): %s", len(queueEnv.Runs), queueOut)
	}
}

// TestOpPlanTheaterScopesCandidatesAndDispatchesNothing is the P4 e2e case
// (task t-34453b15, owner decision 5): `op plan --theater <name>` over the
// REAL compiled binary and two real registered projects, one whose own
// Campaign declares the target theater and one that does not -- proving
// the shipped binary scopes to exactly the theater-matching project, AND
// (the TestOpPlanDispatchesNothingAndStartAuthorizesOnly proof, reapplied)
// that a theater-scoped `op plan --stage` still spends and dispatches
// nothing: COMMANDEM_CLAUDE_BIN points at a fake claude that writes a
// marker and exits 1 if ever invoked.
func TestOpPlanTheaterScopesCandidatesAndDispatchesNothing(t *testing.T) {
	t.Parallel()
	c := newCLI(t)

	writeOpRepo := func(name, campaignTOML string) string {
		repo := filepath.Join(c.home, "Code", name)
		if err := os.MkdirAll(repo, 0o755); err != nil {
			t.Fatal(err)
		}
		writeF(t, filepath.Join(repo, "commandem.toml"),
			"name = \""+name+"\"\n\n[op]\nmissions = [\"m-0000000a\"]\n\n"+
				campaignTOML+
				"[[mission]]\nid = \"m-0000000a\"\ntitle = \"Ship "+name+"\"\nstatus = \"now\"\ncampaign = \"App\"\n")
		writeF(t, filepath.Join(repo, "README.md"), "scratch op theater e2e repo\n")
		for _, a := range [][]string{
			{"init", "-q", "-b", "main"}, {"config", "user.email", "t@e.com"}, {"config", "user.name", "t"},
			{"add", "-A"}, {"commit", "-q", "-m", "init"},
		} {
			if out, err := exec.Command("git", append([]string{"-C", repo}, a...)...).CombinedOutput(); err != nil {
				t.Fatalf("git %v: %v\n%s", a, err, out)
			}
		}
		if _, stderr, code := c.run("add", repo); code != 0 {
			t.Fatalf("add %s: exit %d: %s", name, code, stderr)
		}
		return repo
	}
	writeOpRepo("op-e2e-clients", "[[campaign]]\ntitle = \"App\"\ntheater = \"clients\"\n\n")
	writeOpRepo("op-e2e-other", "[[campaign]]\ntitle = \"App\"\ntheater = \"internal-only\"\n\n")

	marker := filepath.Join(c.home, "fake-claude-was-called-theater")
	fake := filepath.Join(c.home, "fake-claude-theater")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\ntouch '"+marker+"'\nexit 1\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	env := []string{"COMMANDEM_CLAUDE_BIN=" + fake}

	planOut, planErr, code := c.runEnv(env, "op", "plan", "--theater", "clients", "--stage", "--json")
	if code != 0 {
		t.Fatalf("op plan --theater clients --stage: exit %d: %s %s", code, planOut, planErr)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("op plan --theater invoked the fake claude binary -- it must dispatch NOTHING")
	}
	var planEnv struct {
		Plan struct {
			Theater   string `json:"theater"`
			Operation struct {
				Theater string `json:"theater"`
				Stages  []struct {
					Lanes []struct {
						Project string `json:"project"`
					} `json:"lanes"`
				} `json:"stages"`
			} `json:"operation"`
		} `json:"plan"`
	}
	if err := json.Unmarshal([]byte(planOut), &planEnv); err != nil {
		t.Fatalf("decode op plan --json: %v\n%s", err, planOut)
	}
	if planEnv.Plan.Theater != "clients" || planEnv.Plan.Operation.Theater != "clients" {
		t.Fatalf("theater metadata = plan:%q operation:%q, want %q both", planEnv.Plan.Theater, planEnv.Plan.Operation.Theater, "clients")
	}
	var projects []string
	for _, s := range planEnv.Plan.Operation.Stages {
		for _, l := range s.Lanes {
			projects = append(projects, l.Project)
		}
	}
	if len(projects) != 1 || projects[0] != "op-e2e-clients" {
		t.Fatalf("--theater clients candidates = %v, want exactly [op-e2e-clients]", projects)
	}

	// An unknown theater is an actionable error, not an empty plan.
	_, badErr, code := c.runEnv(env, "op", "plan", "--theater", "nonexistent-theater")
	if code == 0 {
		t.Fatalf("op plan --theater nonexistent-theater unexpectedly succeeded")
	}
	if !strings.Contains(badErr, "nonexistent-theater") || !strings.Contains(badErr, "clients") {
		t.Fatalf("op plan --theater nonexistent-theater error = %q, want it to name the bad value and an existing theater", badErr)
	}
}

// TestOpStartExecuteDispatchesThroughTheRealBinary is the P3 e2e case (task
// t-b7732e5f): drives the REAL compiled binary through plan -> stage ->
// start --execute over a real registered git project, with a FAKE claude
// that actually does work (touches a file, ends the turn via the
// AUTOPILOT_DONE sentinel) -- proving the shipped binary's flag parsing and
// output contract for the new --execute dispatch path, not just the
// in-process cmd/commandem unit coverage
// (TestOpStartExecuteDispatchesAndAdvancesStages already covers the fuller
// dependency-ordered, cross-project, multi-stage scenario in-process; this
// is the single-stage real-binary contract check).
func TestOpStartExecuteDispatchesThroughTheRealBinary(t *testing.T) {
	t.Parallel()
	c := newCLI(t)

	repo := filepath.Join(c.home, "Code", "op-e2e-exec")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	writeF(t, filepath.Join(repo, "commandem.toml"),
		"name = \"op-e2e-exec\"\ncheck_command = \"true\"\n\n[op]\nmissions = [\"m-0000000a\"]\n\n"+
			"[[mission]]\nid = \"m-0000000a\"\ntitle = \"done.txt\"\nstatus = \"now\"\n")
	writeF(t, filepath.Join(repo, "README.md"), "scratch op e2e repo\n")
	for _, a := range [][]string{
		{"init", "-q", "-b", "main"}, {"config", "user.email", "fixture@users.noreply.github.com"}, {"config", "user.name", "fixture"},
		{"config", "commit.gpgsign", "false"},
		{"config", "core.hooksPath", filepath.Join(c.home, "empty-hooks")},
		{"add", "-A"}, {"commit", "-q", "-m", "init"},
	} {
		opE2EGateGit(t, c.home, repo, a...)

	}
	if _, stderr, code := c.run("add", repo); code != 0 {
		t.Fatalf("add: exit %d: %s", code, stderr)
	}

	// Mirrors TestAutopilotDefaultsToWorkerRole's proven fake-claude shape
	// (cmd/commandem/role_runtime_test.go): the task text (which embeds the
	// Mission title, "done.txt") is passed as a command-line argument, not on
	// stdin, so the script greps "$@" for the filename to touch.
	fake := filepath.Join(c.home, "fake-claude-works")
	script := "#!/bin/sh\n" +
		`fname=$(printf '%s\n' "$@" | grep -o 'done\.txt' | head -1)` + "\n" +
		`[ -n "$fname" ] && touch "$fname"` + "\n" +
		`printf '%s\n' '{"type":"result","subtype":"success","result":"AUTOPILOT_DONE","session_id":"e2e-op-session","total_cost_usd":0.01}'` + "\n"
	if err := os.WriteFile(fake, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	env := []string{"COMMANDEM_CLAUDE_BIN=" + fake, "CLAUDE_CONFIG_DIR=" + opE2EPrivateRouteCatalog(t, c), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull}

	// Repo health is deliberately green on unchanged trunk. Mission proof
	// comes only from the separately authored, reviewed and preflighted gate.
	contract := opE2EReviewedMissionGate(t, repo)
	preflightOut, preflightErr, code := c.runEnv(env, "gate", "preflight", "op-e2e-exec", "--id", contract.ID, "--apply", "--json")
	if code != 0 {
		t.Fatalf("gate preflight --apply: exit %d: %s %s", code, preflightOut, preflightErr)
	}
	stored, err := gatecontract.Load(filepath.Join(repo, ".commandem", "gates", contract.ID+".json"))
	if err != nil || stored.Readiness(time.Now(), 24*time.Hour) != gatecontract.ReadinessPreflighted {
		t.Fatalf("Mission gate was not persisted preflighted: %v: %s", err, preflightOut)
	}
	opE2EGateGit(t, c.home, repo, "add", ".commandem")
	opE2EGateGit(t, c.home, repo, "commit", "-q", "-m", "test: author e2e Mission outcome gate")
	beforeHead := opE2EGateGit(t, c.home, repo, "rev-parse", "HEAD")

	planOut, planErr, code := c.runEnv(env, "op", "plan", "--stage", "--json")
	if code != 0 {
		t.Fatalf("op plan --stage: exit %d: %s %s", code, planOut, planErr)
	}
	var planEnv struct {
		Plan struct {
			Operation struct {
				ID     string `json:"id"`
				Stages []struct {
					Lanes []struct {
						GateContract *gatecontract.GateContract `json:"gate_contract"`
					} `json:"lanes"`
				} `json:"stages"`
			} `json:"operation"`
		} `json:"plan"`
	}
	if err := json.Unmarshal([]byte(planOut), &planEnv); err != nil {
		t.Fatalf("decode op plan --json: %v\n%s", err, planOut)
	}
	id := planEnv.Plan.Operation.ID
	if id == "" {
		t.Fatalf("no operation id staged: %s", planOut)
	}
	stages := planEnv.Plan.Operation.Stages
	if len(stages) != 1 || len(stages[0].Lanes) != 1 || stages[0].Lanes[0].GateContract == nil ||
		stages[0].Lanes[0].GateContract.ID != contract.ID || stages[0].Lanes[0].GateContract.Revision != contract.Revision {
		t.Fatalf("real binary did not freeze the authored Mission gate: %s", planOut)
	}

	startOut, startErr, code := c.runEnv(env, "op", "start", id, "--execute", "--yes", "--json")
	if code != 0 {
		t.Fatalf("op start --execute: exit %d: %s %s", code, startOut, startErr)
	}
	var startEnv struct {
		Operation struct {
			Status string `json:"status"`
			Stages []struct {
				Integration *struct {
					Status       string   `json:"status"`
					Landed       []string `json:"landed"`
					LaneVerdicts []struct {
						Base   *gatecontract.GateResult `json:"base_gate"`
						Branch *gatecontract.GateResult `json:"branch_gate"`
					} `json:"lane_verdicts"`
					SuiteRuns []struct {
						Command string `json:"command"`
						Passed  bool   `json:"passed"`
					} `json:"suite_runs"`
				} `json:"integration"`
			} `json:"stages"`
		} `json:"operation"`
	}
	if err := json.Unmarshal([]byte(startOut), &startEnv); err != nil {
		t.Fatalf("decode op start --execute --json: %v\n%s", err, startOut)
	}
	if startEnv.Operation.Status != "finished" {
		t.Fatalf("operation status = %q, want finished: %s", startEnv.Operation.Status, startOut)
	}
	if len(startEnv.Operation.Stages) != 1 || startEnv.Operation.Stages[0].Integration == nil ||
		startEnv.Operation.Stages[0].Integration.Status != "passed" || len(startEnv.Operation.Stages[0].Integration.Landed) != 1 {
		t.Fatalf("stage 0 integration = %+v, want one passed/landed lane", startEnv.Operation.Stages)
	}
	if _, err := os.Stat(filepath.Join(repo, "done.txt")); err != nil {
		t.Fatalf("done.txt not on trunk after auto-merge: %v", err)
	}
	integration := startEnv.Operation.Stages[0].Integration
	if len(integration.LaneVerdicts) != 1 || integration.LaneVerdicts[0].Base == nil || integration.LaneVerdicts[0].Branch == nil {
		t.Fatalf("missing structured Mission evidence: %s", startOut)
	}
	verdict := integration.LaneVerdicts[0]
	if verdict.Base.Status != gatecontract.ResultRejected || verdict.Branch.Status != gatecontract.ResultPassed ||
		verdict.Base.ContractRevision != contract.Revision || verdict.Branch.ContractRevision != contract.Revision {
		t.Fatalf("Mission gate did not prove baseline RED/branch GREEN at its frozen revision: %s", startOut)
	}
	if len(integration.SuiteRuns) != 1 || integration.SuiteRuns[0].Command != "true" || !integration.SuiteRuns[0].Passed {
		t.Fatalf("repo health must remain an independent passing suite: %s", startOut)
	}
	if afterHead := opE2EGateGit(t, c.home, repo, "rev-parse", "HEAD"); afterHead == beforeHead {
		t.Fatal("reported real-binary integration did not advance primary HEAD")
	}

	// Dispatch went through runAcrossProjects, so the fleet queue now shows
	// the finished worker run -- the opposite of the P2 assertion above.
	queueOut, queueErr, code := c.run("queue", "--json")
	if code != 0 {
		t.Fatalf("queue --json: exit %d: %s %s", code, queueOut, queueErr)
	}
	var queueEnv struct {
		Runs []any `json:"runs"`
	}
	if err := json.Unmarshal([]byte(queueOut), &queueEnv); err != nil {
		t.Fatalf("decode queue --json: %v\n%s", err, queueOut)
	}
	if len(queueEnv.Runs) != 1 {
		t.Fatalf("queue --json after op start --execute has %d run(s), want 1 (queue-visible AgentRun): %s", len(queueEnv.Runs), queueOut)
	}
}

// opE2EReviewedMissionGate writes an authored gate; the REAL compiled CLI
// executes its controls and persists preflight evidence before op plan runs.
// During execution the same check asserts the fake worker's actual deliverable.
func opE2EReviewedMissionGate(t *testing.T, repo string) gatecontract.GateContract {
	t.Helper()
	fixture := []byte("e2e Mission gate controls\n")
	sum := sha256.Sum256(fixture)
	fixtureRel := ".commandem/gates/fixtures/op-control.txt"
	if err := os.MkdirAll(filepath.Join(repo, ".commandem", "gates", "fixtures"), 0755); err != nil {
		t.Fatal(err)
	}
	writeF(t, filepath.Join(repo, filepath.FromSlash(fixtureRel)), string(fixture))
	exit := 0
	contract := gatecontract.GateContract{
		Format: gatecontract.ContractFormat, SchemaVersion: gatecontract.SchemaVersion,
		ID: "mission-outcome", Title: "E2E Mission outcome", Project: "op-e2e-exec",
		MissionRef: "op-e2e-exec@m-0000000a", Goal: "The dispatched worker creates done.txt.",
		Aggregation: gatecontract.AggregateAll, FailurePolicy: gatecontract.FailureStop,
		MutationPolicy: gatecontract.MutationPolicy{Add: []string{"done.txt"}},
		Provenance:     gatecontract.Provenance{Source: gatecontract.ProvenanceUserAuthored, Reviewed: true},
		Limitations:    []string{"This fake-worker file check does not prove a live provider or user interface."},
		Claims: []gatecontract.CompletionClaim{{
			ID: "deliverable", Statement: "The requested worker deliverable exists",
			Evidence: []gatecontract.EvidenceRequirement{{ID: "proof", Kind: gatecontract.EvidenceTest, Description: "Authored deliverable check exit status"}},
			Checks: []gatecontract.GateCheck{{
				ID: "verify", Kind: gatecontract.CheckCommand, EvidenceIDs: []string{"proof"},
				Command:          "case \"$COMMANDEM_GATE_CONTROL\" in negative) exit 1;; positive) exit 0;; esac\ntest -f done.txt",
				WorkingDirectory: ".", TimeoutSeconds: 10, Expected: gatecontract.CheckExpectation{ExitCode: &exit},
				NegativeControl: &gatecontract.ControlSpec{Fixture: fixtureRel, FixtureSHA256: hex.EncodeToString(sum[:]), Expected: gatecontract.ControlRed},
				PositiveControl: &gatecontract.ControlSpec{Fixture: fixtureRel, FixtureSHA256: hex.EncodeToString(sum[:]), Expected: gatecontract.ControlGreen},
			}},
		}},
	}
	resolved, err := contract.WithRevision()
	if err != nil {
		t.Fatal(err)
	}
	if issues := gatecontract.ValidateContract(resolved); len(issues) != 0 {
		t.Fatalf("invalid authored e2e gate fixture: %v", issues)
	}
	if err := gatecontract.Save(filepath.Join(repo, ".commandem", "gates", resolved.ID+".json"), resolved); err != nil {
		t.Fatal(err)
	}
	return resolved
}

func opE2EGateGit(t *testing.T, home, repo string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
	cmd.Env = append(baseEnv(home), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}
