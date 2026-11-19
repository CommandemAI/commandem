package main

// One actual resume-per-turn Codex adapter dispatch against an owned re-exec
// binary. This qualifies routing/native sandbox argv and the real gate floor;
// it does not invoke a provider or expand into operation integration.
import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/gatecontract"
	"github.com/CommandemAI/commandem/internal/operation"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/swarm"
)

type opRouteCodexWitness struct {
	Args       []string        `json:"args"`
	Home       string          `json:"selected_home"`
	WorkingDir string          `json:"working_dir"`
	Run        agents.AgentRun `json:"run_before_spawn"`
}

func TestOpRouteCodexFrozenAgentProcess(t *testing.T) {
	if os.Getenv("CM_OP_ROUTE_CODEX_CHILD") != "1" {
		return
	}
	fail := func(cause string) {
		fmt.Fprintln(os.Stderr, cause)
		t.Fatal(cause) // TestMain still removes its own temporary HOME on exit.
	}
	root, home, state := os.Getenv("CM_OP_ROUTE_ROOT"), os.Getenv("CM_OP_ROUTE_HOME"), os.Getenv("CM_OP_ROUTE_SUPPORT")
	physicalRoot, er := filepath.EvalSymlinks(root)
	physicalTemp, et := filepath.EvalSymlinks(os.TempDir())
	rel, err := filepath.Rel(physicalTemp, physicalRoot)
	if er != nil || et != nil || err != nil || !filepath.IsAbs(root) || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) || home != filepath.Join(root, "home") || state != filepath.Join(root, "support", "commandem") {
		fail("INSTRUMENT_INVALID_CODEX_PRIVATE_BINDING")
	}
	// The command package's TestMain scrubs these before helper entry. Restore
	// only the exact owned roots; CODEX_HOME remains the actual spawn value.
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", state)
	if !sameHome(support.Dir(), state) {
		fail("INSTRUMENT_INVALID_CODEX_SUPPORT")
	}
	if !strings.Contains(strings.Join(os.Args, "\n"), "op-route-one") {
		fail("INSTRUMENT_INVALID_CODEX_TASK_DELIVERY")
	}
	store, err := agents.LoadStore()
	if err != nil {
		fail("INSTRUMENT_INVALID_CODEX_RUN_STORE")
	}
	var run *agents.AgentRun
	for _, candidate := range store.ListRuns() {
		if candidate.Task == "op-route-one" {
			if run != nil {
				fail("INSTRUMENT_INVALID_CODEX_DUPLICATE_RUN")
			}
			run = candidate
		}
	}
	if run == nil || run.RunID == "" || run.Phase != agents.Executing || run.SwarmID != "" || run.SwarmWorker != "" {
		fail("INSTRUMENT_INVALID_CODEX_PRESPAWN_VISIBILITY")
	}
	all, err := swarm.Open().List()
	if err != nil || len(all) != 0 {
		fail("INSTRUMENT_INVALID_CODEX_UNSTAMPED_OPERATION")
	}
	cwd, err := os.Getwd()
	if err != nil {
		fail("INSTRUMENT_INVALID_CODEX_CWD")
	}
	witness := opRouteCodexWitness{Args: append([]string(nil), os.Args...), Home: os.Getenv("CODEX_HOME"), WorkingDir: cwd, Run: *run}
	data, err := json.Marshal(witness)
	if err != nil {
		fail("INSTRUMENT_INVALID_CODEX_WITNESS_JSON")
	}
	f, err := os.OpenFile(filepath.Join(root, "evidence", "codex-delivery.json"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		fail("INSTRUMENT_INVALID_CODEX_WITNESS_CREATE")
	}
	_, writeErr := f.Write(data)
	closeErr := f.Close()
	if writeErr != nil || closeErr != nil {
		fail("INSTRUMENT_INVALID_CODEX_WITNESS_WRITE")
	}
	for _, event := range []any{
		map[string]any{"type": "thread.started", "thread_id": "fixture-codex-frozen-session"},
		map[string]any{"type": "item.completed", "item": map[string]any{"type": "agent_message", "text": "AUTOPILOT_DONE"}},
		map[string]any{"type": "turn.completed", "usage": map[string]any{"input_tokens": 10, "output_tokens": 2}},
	} {
		if err := json.NewEncoder(os.Stdout).Encode(event); err != nil {
			fail("INSTRUMENT_INVALID_CODEX_EVENT_WRITE")
		}
	}
}

func TestOpRouteCodexFrozenDeliveryUsesSelectedProfileAndReviewedGate(t *testing.T) {
	f := newOpRouteFixture(t)
	profile, err := agentaccount.Add("codex", "op-route-codex")
	if err != nil {
		t.Fatalf("INSTRUMENT_INVALID_CODEX_PROFILE: %v", err)
	}
	opRouteAuthCatalog(t, "codex", profile.Home, "healthy")
	if code, out := execVerb(t, "roles", "set", "worker", "codex/fixture-codex@high", "--account", profile.Name); code != 0 {
		t.Fatalf("INSTRUMENT_INVALID_CODEX_ROLE: %d %s", code, out)
	}
	lane := f.operation.Stages[0].Lanes[0]
	lane.Agent, lane.Model, lane.Account = "codex", "fixture-codex", profile.Name
	if lane.GateContract == nil || !lane.GateContract.Provenance.Reviewed || lane.GateContract.Readiness(time.Now(), opGateMaxAge) != gatecontract.ReadinessPreflighted || len(lane.GateContract.Claims) != 1 || len(lane.GateContract.Claims[0].Checks) != 1 || lane.GateContract.Claims[0].Checks[0].Kind != gatecontract.CheckCommand {
		t.Fatal("INSTRUMENT_INVALID_CODEX_REVIEWED_EXECUTABLE_GATE")
	}
	f.operation.Stages[0].Lanes = []operation.Lane{lane}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(f.root, "fake-codex-frozen")
	script := "#!/bin/sh\nexec " + opRouteQuote(self) + " -test.run='^TestOpRouteCodexFrozenAgentProcess$' -- \"$@\"\n"
	if err := os.WriteFile(bin, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CM_OP_ROUTE_CODEX_CHILD", "1")
	t.Setenv("COMMANDEM_CODEX_BIN", bin)
	beforeHead := opGateGit(t, f.projects[0].WorkingDir, "rev-parse", "HEAD")
	authorized := f.authorize(t)
	// A live-role provider switch is a meaningful opposite: the authorized
	// Codex route must not silently become the new Claude role at dispatch.
	f.setRole(t, "haiku", "op-route-drift")
	results := f.dispatch(t, authorized)
	if len(results) != 1 {
		t.Fatalf("actual single-lane result count=%d", len(results))
	}
	data, err := os.ReadFile(filepath.Join(f.root, "evidence", "codex-delivery.json"))
	if err != nil {
		t.Fatalf("FROZEN_CODEX_NOT_DELIVERED: owned actual Codex witness missing: %v", err)
	}
	var witness opRouteCodexWitness
	if err := json.Unmarshal(data, &witness); err != nil {
		t.Fatalf("INSTRUMENT_INVALID_CODEX_WITNESS: %v", err)
	}
	if witness.Run.Agent != "codex" || witness.Run.Model != lane.Model || witness.Run.Account != profile.Name || witness.Run.Effort != "high" || witness.Run.MissionRef != lane.MissionRef || witness.Run.Project != lane.Project || witness.Run.RunID != results[0].RunID || !sameHome(witness.Home, profile.Home) {
		t.Errorf("FROZEN_CODEX_ROUTE_NOT_DELIVERED: agent=%s model=%s account=%s effort=%s mission=%s home_matches=%t", witness.Run.Agent, witness.Run.Model, witness.Run.Account, witness.Run.Effort, witness.Run.MissionRef, sameHome(witness.Home, profile.Home))
	}
	args := "\n" + strings.Join(witness.Args, "\n") + "\n"
	if strings.Count(args, "\n-m\n") != 1 || !strings.Contains(args, "\n-m\n"+lane.Model+"\n") {
		t.Errorf("actual Codex argv lost the one exact model selector: %v", witness.Args)
	}
	if strings.Count(args, "\n-s\n") != 1 || !strings.Contains(args, "\n-s\nworkspace-write\n") || strings.Contains(args, "danger-full-access") {
		t.Errorf("actual unattended Codex argv lost its native workspace-write floor: %v", witness.Args)
	}
	if !strings.Contains(args, "\nmodel_reasoning_effort=high\n") {
		t.Errorf("actual Codex argv lost frozen high effort: %v", witness.Args)
	}
	if sameHome(witness.WorkingDir, f.projects[0].WorkingDir) {
		t.Error("actual Codex ran in the primary fixture instead of an isolated worktree")
	}
	if witness.Run.GateContract == nil || witness.Run.GateContractID != lane.GateContract.ID || witness.Run.GateContractRevision != lane.GateContract.Revision || witness.Run.GateContract.Revision != lane.GateContract.Revision || !witness.Run.GateContract.Provenance.Reviewed || len(witness.Run.GateContract.Claims) != 1 || len(witness.Run.GateContract.Claims[0].Checks) != 1 || witness.Run.GateContract.Claims[0].Checks[0].Command != lane.GateContract.Claims[0].Checks[0].Command {
		t.Error("actual pre-spawn run lost or substituted the executable reviewed Mission gate")
	}
	receipts, err := agents.RecentReceipts(0)
	if err != nil {
		t.Fatal(err)
	}
	matched := 0
	for _, receipt := range receipts {
		if receipt.RunID != results[0].RunID {
			continue
		}
		matched++
		if receipt.Agent != "codex" || receipt.Model != lane.Model || receipt.Account != profile.Name || receipt.Effort != "high" || receipt.MissionRef != lane.MissionRef || receipt.Project != lane.Project || receipt.Kind != "op" || receipt.Reason != "sentinel" || receipt.Turns != 1 || receipt.SessionID != "fixture-codex-frozen-session" {
			t.Errorf("finished receipt lost the delivered Codex route/session: %+v", receipt)
		}
	}
	if matched != 1 {
		t.Errorf("actual Codex run has %d matching finished receipts, want one", matched)
	}
	if got := opGateGit(t, f.projects[0].WorkingDir, "rev-parse", "HEAD"); got != beforeHead {
		t.Error("bounded dispatch changed fixture primary HEAD without an integration request")
	}
	if status := opGateGit(t, f.projects[0].WorkingDir, "status", "--porcelain"); status != "" {
		t.Errorf("bounded dispatch dirtied fixture primary: %s", status)
	}
	if _, err := os.Stat(filepath.Join(f.root, "unexpected-provider")); !os.IsNotExist(err) {
		t.Errorf("an unrelated provider wrapper was invoked: %v", err)
	}
}
