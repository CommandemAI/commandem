package main

// Existing-API admission/delivery controls. These compile before frozen routes
// exist: route expectations are checked at the fake CLI, not through new types.
import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/operation"
	"github.com/CommandemAI/commandem/internal/orchestrate"
	"github.com/CommandemAI/commandem/internal/registry"
	claudesrc "github.com/CommandemAI/commandem/internal/sources/claude"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/swarm"
)

type opRouteWitness struct {
	Args       []string        `json:"args"`
	Home       string          `json:"selected_home"`
	WorkingDir string          `json:"working_dir"`
	Run        agents.AgentRun `json:"run_before_spawn"`
}

// An owned wrapper re-enters this helper instead of a vendor binary. TestMain
// resets HOME/support, so restore only the explicitly supplied private pair.
func TestOpRouteRuntimeAgentProcess(t *testing.T) {
	if os.Getenv("CM_OP_ROUTE_AGENT") != "1" {
		return
	}
	fail := func(code string) { fmt.Fprintln(os.Stderr, code); os.Exit(91) }
	root, home, state := os.Getenv("CM_OP_ROUTE_ROOT"), os.Getenv("CM_OP_ROUTE_HOME"), os.Getenv("CM_OP_ROUTE_SUPPORT")
	canonicalRoot, er := filepath.EvalSymlinks(root)
	canonicalTemp, et := filepath.EvalSymlinks(os.TempDir())
	rel, err := filepath.Rel(canonicalTemp, canonicalRoot)
	if er != nil || et != nil || err != nil || !filepath.IsAbs(root) || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) || home != filepath.Join(root, "home") || state != filepath.Join(root, "support", "commandem") {
		fail("INSTRUMENT_INVALID_PRIVATE_BINDING")
	}
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", state)
	if !sameHome(support.Dir(), state) {
		fail("INSTRUMENT_INVALID_SUPPORT")
	}
	joined := strings.Join(os.Args, "\n")
	label := ""
	for _, candidate := range []string{"op-route-one", "op-route-two", "op-route-plain"} {
		if strings.Contains(joined, candidate) {
			if label != "" {
				fail("INSTRUMENT_INVALID_TASK_AMBIGUITY")
			}
			label = candidate
		}
	}
	if label == "" {
		fail("INSTRUMENT_INVALID_TASK_DELIVERY")
	}
	st, err := agents.LoadStore()
	if err != nil {
		fail("INSTRUMENT_INVALID_RUN_STORE")
	}
	var run *agents.AgentRun
	for _, r := range st.ListRuns() {
		if r.Task == label {
			if run != nil {
				fail("INSTRUMENT_INVALID_DUPLICATE_RUN")
			}
			run = r
		}
	}
	if run == nil || run.RunID == "" || run.Phase != agents.Executing || run.Agent != "claude" || run.SwarmID != "" || run.SwarmWorker != "" {
		fail("INSTRUMENT_INVALID_PRESPAWN_RUN")
	}
	all, err := swarm.Open().List()
	if err != nil || len(all) != 0 {
		fail("INSTRUMENT_INVALID_UNSTAMPED_DISPATCH")
	}
	cwd, err := os.Getwd()
	if err != nil {
		fail("INSTRUMENT_INVALID_CWD")
	}
	w := opRouteWitness{Args: append([]string(nil), os.Args...), Home: os.Getenv("CLAUDE_CONFIG_DIR"), WorkingDir: cwd, Run: *run}
	data, err := json.Marshal(w)
	if err != nil {
		fail("INSTRUMENT_INVALID_WITNESS_JSON")
	}
	f, err := os.OpenFile(filepath.Join(root, "evidence", label+".json"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		fail("INSTRUMENT_INVALID_WITNESS_CREATE")
	}
	_, we := f.Write(data)
	ce := f.Close()
	if we != nil || ce != nil {
		fail("INSTRUMENT_INVALID_WITNESS_WRITE")
	}
	if err := json.NewEncoder(os.Stdout).Encode(map[string]any{"type": "result", "subtype": "success", "result": "AUTOPILOT_DONE", "session_id": "session-" + label, "total_cost_usd": 0.01}); err != nil {
		fail("INSTRUMENT_INVALID_RESULT_WRITE")
	}
	return // Let TestMain remove its own private temporary HOME.
}

type opRouteFixture struct {
	root      string
	homes     map[string]string
	projects  []registry.ProjectConfig
	operation *operation.Operation
}

func opRouteQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'" }

func newOpRouteFixture(t *testing.T) opRouteFixture {
	t.Helper()
	opGateFixtureEnv(t)
	root := t.TempDir()
	home := filepath.Join(root, "home")
	state := filepath.Join(root, "support", "commandem")
	for _, dir := range []string{home, state, filepath.Join(root, "evidence")} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal("INSTRUMENT_INVALID_PRIVATE_DIR:", err)
		}
	}
	for k, v := range map[string]string{"HOME": home, "COMMANDEM_HOME": state, "CM_OP_ROUTE_ROOT": root, "CM_OP_ROUTE_HOME": home, "CM_OP_ROUTE_SUPPORT": state, "CM_OP_ROUTE_AGENT": "1", "COMMANDEM_AGENT_MEM_MB": "0"} {
		t.Setenv(k, v)
	}
	for _, key := range []string{"COMMANDEM_AGENT_RUN", "COMMANDEM_PLUGIN", "COMMANDEM_WORKSPACE", "COMMANDEM_ALL_WORKSPACES", "CLAUDE_CONFIG_DIR", "CODEX_HOME", "GEMINI_CLI_HOME", "CLAUDE_CODE_OAUTH_TOKEN", "ANTHROPIC_API_KEY", "OPENAI_API_KEY", "GEMINI_API_KEY", "GOOGLE_AI_STUDIO_API_KEY", "COMMANDEM_EGRESS_SANDBOX", "COMMANDEM_SANDBOX_WRITABLE"} {
		t.Setenv(key, "")
	}
	f := opRouteFixture{root: root, homes: map[string]string{}}
	catalog := []byte(`{"version":2,"fetchedAt":1791941286198,"catalog":{"surface":"cc","config":{"id":"cc","models":[{"id":"synthetic-haiku","short_name":"Haiku","section":"main","thinking":{"type":"effort","effort_options":[{"id":"low"},{"id":"medium"},{"id":"high"}]}},{"id":"synthetic-sonnet","short_name":"Sonnet","section":"main","thinking":{"type":"effort","effort_options":[{"id":"low"},{"id":"medium"},{"id":"high"}]}},{"id":"synthetic-opus","short_name":"Opus","section":"main","thinking":{"type":"effort","effort_options":[{"id":"low"},{"id":"medium"},{"id":"high"}]}}]}}}`)
	for _, name := range []string{"op-route-base", "op-route-first", "op-route-second", "op-route-drift"} {
		p, err := agentaccount.Add("claude", name)
		if err != nil {
			t.Fatal("INSTRUMENT_INVALID_PROFILE:", err)
		}
		f.homes[p.Name] = p.Home
		dir := filepath.Join(p.Home, "cache", "model-catalog")
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "synthetic-cc.json"), catalog, 0600); err != nil {
			t.Fatal(err)
		}
		got, err := claudesrc.ModelsAt(p.Home)
		if err != nil || strings.Join(got.Models, ",") != "haiku,sonnet,opus" || strings.Join(got.Efforts["sonnet"], ",") != "low,medium,high" {
			t.Fatalf("INSTRUMENT_INVALID_CATALOG: %+v %v", got, err)
		}
	}
	if _, err := agentaccount.Add("gemini", "op-route-gemini"); err != nil {
		t.Fatal(err)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	fake := filepath.Join(root, "fake-claude")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\nexec "+opRouteQuote(self)+" -test.run='^TestOpRouteRuntimeAgentProcess$' -- \"$@\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CLAUDE_BIN", fake)
	other := filepath.Join(root, "fake-other")
	if err := os.WriteFile(other, []byte("#!/bin/sh\nprintf invoked > "+opRouteQuote(filepath.Join(root, "unexpected-provider"))+"\nexit 93\n"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"CODEX", "GEMINI", "ANTIGRAVITY", "GROK"} {
		t.Setenv("COMMANDEM_"+kind+"_BIN", other)
	}
	f.setRole(t, "haiku", "op-route-base")
	o := operation.New("synthetic route delivery", "", time.Now())
	o.Caps = operation.Caps{Fanout: 1, MaxTurns: 1, MaxBudgetUSD: 1}
	lanes := []operation.Lane{}
	for i, name := range []string{"RouteAlpha", "RouteBeta"} {
		mid := fmt.Sprintf("m-0000000%c", 'a'+i)
		task := []string{"op-route-one", "op-route-two"}[i]
		dir := opGateFixtureProject(t, name, mid, task, "")
		gate := opGateFixtureContract(t, dir, name, mid, "route.json", "true")
		p, err := opResolveRegistryProject(name)
		if err != nil || !sameHome(p.WorkingDir, dir) {
			t.Fatalf("INSTRUMENT_INVALID_PROJECT: %+v %v", p, err)
		}
		f.projects = append(f.projects, p)
		lanes = append(lanes, operation.Lane{ID: fmt.Sprintf("s0-l%d", i+1), Project: name, MissionRef: name + "@" + mid, Title: task, Task: task, State: operation.LanePlanned, Agent: "claude", Model: []string{"sonnet", "opus"}[i], Account: []string{"op-route-first", "op-route-second"}[i], GateContract: &gate})
	}
	o.Stages = []operation.Stage{{Index: 0, Name: "Route controls", Status: operation.StagePending, Lanes: lanes}}
	if err := o.Validate(); err != nil {
		t.Fatal("INSTRUMENT_INVALID_OPERATION:", err)
	}
	f.operation = o
	f.setRole(t, "haiku", "op-route-base") // Admit the real role resolver after both registrations exist.
	f.assertNoDispatch(t)
	return f
}

func (f opRouteFixture) setRole(t *testing.T, model, account string) {
	t.Helper()
	args := []string{"roles", "set", "worker", "claude/" + model + "@low"}
	if account != "" {
		args = append(args, "--account", account)
	}
	if code, out := execVerb(t, args...); code != 0 {
		t.Fatalf("INSTRUMENT_INVALID_ROLE: %d %s", code, out)
	}
	// Read the same role/Profile seam dispatch consumes; don't assume the CLI edit delivered.
	if len(f.projects) > 0 {
		row, err := bindDispatchAccount(resolveTaskRunRole(f.projects[0], "implement", "op-route-one", "", "", ""), "")
		if err != nil || row.Model != model || (account != "" && row.Account != account) {
			t.Fatalf("INSTRUMENT_INVALID_ROLE_DELIVERY: %+v %v", row, err)
		}
	}
}

func (f opRouteFixture) assertNoDispatch(t *testing.T) {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(f.root, "evidence"))
	if err != nil || len(entries) != 0 {
		t.Fatalf("INSTRUMENT_INVALID_PREVIEW_SPAWN: %d %v", len(entries), err)
	}
	st, err := agents.LoadStore()
	if err != nil || len(st.ListRuns()) != 0 {
		t.Fatalf("unexpected pre-dispatch run records: %v", err)
	}
	rows, err := swarm.Open().List()
	if err != nil || len(rows) != 0 {
		t.Fatalf("unexpected Swarm records: %v", err)
	}
	if _, err := os.Stat(filepath.Join(f.root, "unexpected-provider")); !os.IsNotExist(err) {
		t.Fatalf("unexpected vendor wrapper call: %v", err)
	}
}

func (f opRouteFixture) authorize(t *testing.T) *operation.Operation {
	t.Helper()
	if err := operation.Open().Create(f.operation); err != nil {
		t.Fatal("INSTRUMENT_INVALID_DRAFT_CREATE:", err)
	}
	if code, out := execVerb(t, "op", "start", f.operation.ID, "--yes", "--json"); code != 0 {
		t.Fatalf("authorization rejected valid synthetic fixture: %d %s", code, out)
	}
	f.assertNoDispatch(t)
	o, err := operation.Open().Load(f.operation.ID)
	if err != nil || o.Status != operation.StatusScheduled {
		t.Fatalf("INSTRUMENT_INVALID_AUTHORIZATION: %+v %v", o, err)
	}
	return o
}

func (f opRouteFixture) dispatch(t *testing.T, o *operation.Operation) []orchestrate.SubResult {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	lanes, results, err := opDispatchStage(ctx, o, 0)
	if err != nil || len(lanes) != len(o.Stages[0].Lanes) || len(results) != len(lanes) {
		t.Fatalf("route dispatch rejected admitted fixture: lanes=%d results=%+v err=%v", len(lanes), results, err)
	}
	for _, r := range results {
		if r.RunID == "" || r.Turns != 1 || r.Reason != "sentinel" || r.Err != "" {
			t.Fatalf("INSTRUMENT_INVALID_FAKE_DELIVERY: %+v", r)
		}
	}
	return results
}

func (f opRouteFixture) witness(t *testing.T, task string) opRouteWitness {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(f.root, "evidence", task+".json"))
	if err != nil {
		t.Fatal("INSTRUMENT_INVALID_MISSING_WITNESS:", err)
	}
	var w opRouteWitness
	if err := json.Unmarshal(b, &w); err != nil || w.Run.Task != task || w.Run.Phase != agents.Executing || w.Run.RunID == "" {
		t.Fatalf("INSTRUMENT_INVALID_WITNESS: %+v %v", w, err)
	}
	return w
}

func opRouteAssertDelivered(t *testing.T, w opRouteWitness, model, account, home, mission string) {
	t.Helper()
	if w.Run.Agent != "claude" || w.Run.Model != model || w.Run.Account != account || w.Run.MissionRef != mission || !sameHome(w.Home, home) {
		t.Errorf("FROZEN_ROUTE_NOT_DELIVERED: agent=%s model=%s account=%s mission=%s selected_home_matches=%t", w.Run.Agent, w.Run.Model, w.Run.Account, w.Run.MissionRef, sameHome(w.Home, home))
	}
	joined := "\n" + strings.Join(w.Args, "\n") + "\n"
	if !strings.Contains(joined, "\n--model\n"+model+"\n") {
		t.Errorf("FROZEN_MODEL_ARG_NOT_DELIVERED: wanted %s", model)
	}
}

func TestOpRouteTwoSavedLanesReachActualProvider(t *testing.T) {
	f := newOpRouteFixture(t)
	o := f.authorize(t)
	results := f.dispatch(t, o)
	for i, lane := range o.Stages[0].Lanes {
		w := f.witness(t, lane.Task)
		if w.Run.RunID != results[i].RunID || w.Run.Project != lane.Project {
			t.Fatal("INSTRUMENT_INVALID_RESULT_JOIN")
		}
		opRouteAssertDelivered(t, w, lane.Model, lane.Account, f.homes[lane.Account], lane.MissionRef)
	}
	if f.witness(t, "op-route-one").Run.RunID == f.witness(t, "op-route-two").Run.RunID {
		t.Fatal("INSTRUMENT_INVALID_DISTINCT_RUNS")
	}
}

func TestOpRouteAuthorizationSurvivesRoleDrift(t *testing.T) {
	f := newOpRouteFixture(t)
	o := f.authorize(t)
	f.setRole(t, "haiku", "op-route-drift")
	f.dispatch(t, o)
	for _, lane := range o.Stages[0].Lanes {
		opRouteAssertDelivered(t, f.witness(t, lane.Task), lane.Model, lane.Account, f.homes[lane.Account], lane.MissionRef)
	}
}

func TestOpRouteEnvironmentRebindRefusesBeforeDispatch(t *testing.T) {
	f := newOpRouteFixture(t)
	f.setRole(t, "haiku", "")
	t.Setenv("CLAUDE_CONFIG_DIR", f.homes["op-route-base"])
	for i := range f.operation.Stages[0].Lanes {
		lane := &f.operation.Stages[0].Lanes[i]
		lane.Agent = ""
		lane.Model = ""
		lane.Account = ""
	}
	// Independent pre-authorization admission proves the inherited Profile.
	row, err := bindDispatchAccount(resolveTaskRunRole(f.projects[0], "implement", "op-route-one", "", "", ""), "")
	if err != nil || row.Account != "op-route-base" || !sameHome(row.accountHome, f.homes["op-route-base"]) {
		t.Fatalf("INSTRUMENT_INVALID_ENV_ADMISSION: %+v %v", row, err)
	}
	o := f.authorize(t)
	t.Setenv("CLAUDE_CONFIG_DIR", f.homes["op-route-drift"])
	row, err = bindDispatchAccount(resolveTaskRunRole(f.projects[0], "implement", "op-route-one", "", "", ""), "")
	if err != nil || row.Account != "op-route-drift" {
		t.Fatalf("INSTRUMENT_INVALID_ENV_CHANGE: %+v %v", row, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	_, _, err = opDispatchStage(ctx, o, 0)
	if err == nil || (!strings.Contains(strings.ToLower(err.Error()), "route") && !strings.Contains(strings.ToLower(err.Error()), "profile") && !strings.Contains(strings.ToLower(err.Error()), "binding")) {
		t.Errorf("REBOUND_DEFAULT_ROUTE_NOT_REFUSED: %v", err)
	}
	entries, re := os.ReadDir(filepath.Join(f.root, "evidence"))
	if re != nil || len(entries) != 0 {
		t.Errorf("REBOUND_DEFAULT_ROUTE_DISPATCHED: witnesses=%d err=%v", len(entries), re)
	}
	st, se := agents.LoadStore()
	if se != nil || len(st.ListRuns()) != 0 {
		t.Errorf("REBOUND_DEFAULT_ROUTE_QUEUED: %v", se)
	}

}

func TestOpRouteLegacyAuthorizedMissingBindingRefuses(t *testing.T) {
	f := newOpRouteFixture(t)
	o := f.operation
	// Marshal the existing v4 shape directly; a future Create implementation must
	// not upgrade this deliberate historical authorized-record control.
	o.SchemaVersion = 4
	o.Status = operation.StatusScheduled
	o.AppendEvent(operation.Event{Kind: operation.EventAuthorized, Actor: "owner", At: time.Now()})
	data, err := json.Marshal(o)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(operation.Open().Dir(), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(operation.Open().Dir(), o.ID+".json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	loaded, err := operation.Open().Load(o.ID)
	if err != nil || loaded.Status != operation.StatusScheduled || loaded.SchemaVersion != 4 {
		t.Fatalf("INSTRUMENT_INVALID_LEGACY_READ: %+v %v", loaded, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	_, _, err = opDispatchStage(ctx, loaded, 0)
	if err == nil || (!strings.Contains(strings.ToLower(err.Error()), "route") && !strings.Contains(strings.ToLower(err.Error()), "binding")) {
		t.Errorf("LEGACY_AUTHORIZED_ROUTE_NOT_REFUSED: %v", err)
	}
	// This is a semantic criterion, not admission: current product launches here.
	entries, re := os.ReadDir(filepath.Join(f.root, "evidence"))
	if re != nil || len(entries) != 0 {
		t.Errorf("LEGACY_ROUTE_DISPATCHED: witnesses=%d err=%v", len(entries), re)
	}
	st, se := agents.LoadStore()
	if se != nil || len(st.ListRuns()) != 0 {
		t.Errorf("LEGACY_ROUTE_QUEUED: %v", se)
	}
}

func TestOpRouteNilBindingKeepsOrdinaryOrchestration(t *testing.T) {
	f := newOpRouteFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	results, err := runAcrossProjects(ctx, []projectAssignment{{proj: f.projects[0], task: "op-route-plain", route: nil}}, acrossRunOpts{role: "worker", agent: "claude", account: "op-route-base", model: "haiku", effort: "low", fanout: 1, maxTurns: 1, maxBudget: 1, kind: "conduct", branchTag: "route-healthy"})
	if err != nil || len(results) != 1 || results[0].Reason != "sentinel" || results[0].Err != "" || results[0].Turns != 1 {
		t.Fatalf("NIL_ROUTE_LEGACY_CHANGED: %+v %v", results, err)
	}
	w := f.witness(t, "op-route-plain")
	opRouteAssertDelivered(t, w, "haiku", "op-route-base", f.homes["op-route-base"], "")
	if w.Run.RunID != results[0].RunID {
		t.Fatal("INSTRUMENT_INVALID_NIL_RESULT_JOIN")
	}
}

func TestOpRouteNonClaudeVerifierFloorStillRefuses(t *testing.T) {
	f := newOpRouteFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	_, err := runAcrossProjects(ctx, []projectAssignment{{proj: f.projects[0], task: "op-route-plain", route: &initialWorkerRoute{agent: "gemini", account: "op-route-gemini", model: "synthetic-gemini"}}}, acrossRunOpts{role: "worker", fanout: 1, maxTurns: 1, maxBudget: 1, kind: "op", branchTag: "route-floor"})
	if err == nil || !strings.Contains(strings.ToLower(err.Error()), "verif") {
		t.Errorf("NON_CLAUDE_VERIFIER_FLOOR_LOST: %v", err)
	}
	f.assertNoDispatch(t)
}
