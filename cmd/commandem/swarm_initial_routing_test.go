package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/orchestrate"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/swarm"
)

type initialRouteWitness struct {
	Agent       string   `json:"agent"`
	Args        []string `json:"args"`
	Home        string   `json:"selected_home"`
	WorkingDir  string   `json:"working_dir"`
	Task        string   `json:"task"`
	RunID       string   `json:"run_id"`
	WorkerID    string   `json:"worker_id"`
	QueueBefore bool     `json:"queue_before_spawn"`
	SwarmBefore bool     `json:"swarm_before_spawn"`
}

// The owned CLI wrappers reenter only this helper; no vendor binary is called.
func TestSwarmInitialRoutingAgentProcess(t *testing.T) {
	if os.Getenv("CM_INITIAL_AGENT") != "1" {
		return
	}
	fail := func(text string) { fmt.Fprintln(os.Stderr, text); os.Exit(91) }
	root, home, state := os.Getenv("CM_INITIAL_ROOT"), os.Getenv("CM_INITIAL_HOME"), os.Getenv("CM_INITIAL_SUPPORT")
	rel, err := filepath.Rel(os.Getenv("TMPDIR"), root)
	if !filepath.IsAbs(root) || !filepath.IsAbs(os.Getenv("TMPDIR")) || err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) || home != filepath.Join(root, "home") || state != filepath.Join(root, "support", "commandem") {
		fail("INVALID_INITIAL_PRIVATE_BINDING")
	}
	// TestMain deliberately resets these; restore only the exact private pair.
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", state)
	if support.Dir() != state {
		fail("INVALID_INITIAL_SUPPORT")
	}
	joined := strings.Join(os.Args, "\n")
	label := ""
	for _, candidate := range []string{"initial-one", "initial-two", "initial-three", "initial-plain"} {
		if strings.Contains(joined, candidate) {
			if label != "" {
				fail("INVALID_INITIAL_TASK_AMBIGUITY")
			}
			label = candidate
		}
	}
	if label == "" {
		fail("INVALID_INITIAL_TASK_DELIVERY")
	}
	kind := os.Getenv("CM_INITIAL_KIND")
	selected := os.Getenv("CLAUDE_CONFIG_DIR")
	if kind == "gemini" {
		selected = os.Getenv("GEMINI_CLI_HOME")
	}
	cwd, err := os.Getwd()
	if err != nil {
		fail("INVALID_INITIAL_CWD")
	}
	w := initialRouteWitness{Agent: kind, Args: append([]string(nil), os.Args...), Home: selected, WorkingDir: cwd, Task: label}
	store, err := agents.LoadStore()
	if err != nil {
		fail("INVALID_INITIAL_QUEUE")
	}
	for _, r := range store.ListRuns() {
		if r.Task == label {
			if w.RunID != "" {
				fail("INVALID_INITIAL_DUPLICATE_RUN")
			}
			w.RunID, w.WorkerID = r.RunID, r.SwarmWorker
			w.QueueBefore = r.Phase == agents.Executing && r.SwarmID != "" && r.SwarmWorker != ""
		}
	}
	all, err := swarm.Open().List()
	if err != nil || len(all) != 1 {
		fail("INVALID_INITIAL_SWARM")
	}
	for _, worker := range all[0].Workers {
		if worker.Task == label && worker.ID == w.WorkerID && worker.RunID == w.RunID {
			w.SwarmBefore = worker.State == swarm.WorkerLaunched
		}
	}
	if !w.QueueBefore || !w.SwarmBefore {
		fail("INVALID_INITIAL_PRESPAWN_VISIBILITY")
	}
	data, err := json.Marshal(w)
	if err != nil {
		fail("INVALID_INITIAL_WITNESS")
	}
	path := filepath.Join(root, "evidence", label+".json")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		fail("INVALID_INITIAL_WITNESS_FILE")
	}
	_, we := f.Write(data)
	ce := f.Close()
	if we != nil || ce != nil {
		fail("INVALID_INITIAL_WITNESS_WRITE")
	}
	enc := json.NewEncoder(os.Stdout)
	if kind == "gemini" {
		_ = enc.Encode(map[string]any{"type": "init", "session_id": "session-" + label})
		_ = enc.Encode(map[string]any{"type": "message", "role": "assistant", "content": "AUTOPILOT_DONE"})
		_ = enc.Encode(map[string]any{"type": "result", "status": "success"})
	} else {
		_ = enc.Encode(map[string]any{"type": "result", "subtype": "success", "result": "AUTOPILOT_DONE", "session_id": "session-" + label, "total_cost_usd": 0.01})
	}
}

type initialRouteFixture struct {
	root    string
	project registry.ProjectConfig
	homes   map[string]string
	options acrossRunOpts
}

// ownedChildFixtureRoot gives reentrant helpers the same explicit, private
// TMPDIR containment contract on macOS and Linux (where TMPDIR may be unset).
func ownedChildFixtureRoot(t *testing.T) string {
	t.Helper()
	parent := t.TempDir()
	t.Setenv("TMPDIR", parent)
	root := filepath.Join(parent, "fixture")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	return root
}

func newInitialRouteFixture(t *testing.T) initialRouteFixture {
	t.Helper()
	root := ownedChildFixtureRoot(t)
	home := filepath.Join(root, "home")
	state := filepath.Join(root, "support", "commandem")
	for _, dir := range []string{home, state, filepath.Join(root, "evidence")} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for k, v := range map[string]string{"HOME": home, "COMMANDEM_HOME": state, "CM_INITIAL_ROOT": root, "CM_INITIAL_HOME": home, "CM_INITIAL_SUPPORT": state, "CM_INITIAL_AGENT": "1", "COMMANDEM_AGENT_MEM_MB": "0", "GIT_CONFIG_NOSYSTEM": "1", "GIT_CONFIG_GLOBAL": os.DevNull} {
		t.Setenv(k, v)
	}
	for _, key := range []string{"COMMANDEM_AGENT_RUN", "COMMANDEM_PLUGIN", "CLAUDE_CONFIG_DIR", "CODEX_HOME", "GEMINI_CLI_HOME", "COMMANDEM_WORKSPACE", "COMMANDEM_ALL_WORKSPACES", "COMMANDEM_EGRESS_SANDBOX", "COMMANDEM_SANDBOX_WRITABLE", "CLAUDE_CODE_OAUTH_TOKEN", "ANTHROPIC_API_KEY", "GEMINI_API_KEY", "GOOGLE_AI_STUDIO_API_KEY"} {
		t.Setenv(key, "")
	}
	f := initialRouteFixture{root: root, homes: map[string]string{}}
	for _, pair := range [][2]string{{"claude", "initial-base"}, {"claude", "initial-one"}, {"claude", "initial-two"}, {"gemini", "initial-three"}} {
		p, err := agentaccount.Add(pair[0], pair[1])
		if err != nil {
			t.Fatal(err)
		}
		f.homes[p.Name] = p.Home
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'" }
	for _, kind := range []string{"claude", "gemini"} {
		path := filepath.Join(root, "fake-"+kind)
		script := "#!/bin/sh\nexport CM_INITIAL_KIND=" + quote(kind) + "\nexec " + quote(self) + " -test.run='^TestSwarmInitialRoutingAgentProcess$' -- \"$@\"\n"
		if err := os.WriteFile(path, []byte(script), 0700); err != nil {
			t.Fatal(err)
		}
		t.Setenv("COMMANDEM_"+strings.ToUpper(kind)+"_BIN", path)
	}
	dir := filepath.Join(root, "project")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	git := func(args ...string) {
		t.Helper()
		c := exec.Command("git", append([]string{"-C", dir}, args...)...)
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("private git: %v %s", err, out)
		}
	}
	git("init", "-q", "-b", "main")
	if err := os.WriteFile(filepath.Join(dir, "fixture-project"), []byte("duplicate-project"), 0600); err != nil {
		t.Fatal(err)
	}
	git("add", "fixture-project")
	git("-c", "user.name=fixture", "-c", "user.email=fixture@users.noreply.github.com", "-c", "commit.gpgsign=false", "commit", "-qm", "fixture")
	f.project = registry.ProjectConfig{Name: "SharedFixture", WorkingDir: dir}
	if _, err := registry.Register(f.project); err != nil {
		t.Fatal(err)
	}
	f.options = acrossRunOpts{swarm: newSwarmSpec(swarm.OriginConduct, "initial-routing", "", "private routing fixture"), agent: "claude", account: "initial-base", model: "base-model", effort: "medium", role: "worker", fanout: 1, maxTurns: 1, maxBudget: 1, kind: "conduct", branchTag: "initial-fixture", verifyCmd: f.gate("global", false)}
	return f
}

func (f initialRouteFixture) gate(label string, reject bool) string {
	path := filepath.Join(f.root, "evidence", "gate-"+label)
	cmd := "printf applied > '" + path + "'"
	if reject {
		cmd += "; exit 1"
	}
	return cmd
}

func (f initialRouteFixture) run(t *testing.T, assignments []projectAssignment) ([]orchestrate.SubResult, *swarm.Swarm, []*agents.AgentRun) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	results, err := runAcrossProjects(ctx, assignments, f.options)
	if err != nil {
		t.Fatal("INVALID_INITIAL_DISPATCH:", err)
	}
	if len(results) != len(assignments) {
		t.Fatal("INVALID_INITIAL_RESULT_COUNT")
	}
	for _, r := range results {
		if r.RunID == "" || r.Turns != 1 || r.Reason == "error" || r.Err != "" {
			t.Fatalf("INVALID_INITIAL_TURN_DELIVERY: %+v", r)
		}
	}
	record, err := swarm.Open().Load(f.options.swarm.swarmIDOf())
	if err != nil {
		t.Fatal(err)
	}
	st, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	return results, record, st.ListRuns()
}

func initialReadWitness(t *testing.T, f initialRouteFixture, label string) initialRouteWitness {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(f.root, "evidence", label+".json"))
	if err != nil {
		t.Fatal("INVALID_INITIAL_NO_FAKE_WITNESS:", err)
	}
	var w initialRouteWitness
	if err := json.Unmarshal(data, &w); err != nil {
		t.Fatal(err)
	}
	if !w.QueueBefore || !w.SwarmBefore || w.RunID == "" || w.WorkerID == "" {
		t.Fatal("INVALID_INITIAL_WITNESS_BINDING")
	}
	return w
}

func TestSwarmInitialRoutingDelivery(t *testing.T) {
	f := newInitialRouteFixture(t)
	routes := []*initialWorkerRoute{{role: "research", agent: "claude", account: "initial-one", model: "sonnet", effort: "low", verify: f.gate("one", false)}, {role: "super", agent: "claude", account: "initial-two", model: "opus", effort: "high", verify: f.gate("two", true)}, {role: "research", agent: "gemini", account: "initial-three", model: "gemini-fixture", verify: f.gate("three", false)}}
	labels := []string{"initial-one", "initial-two", "initial-three"}
	assignments := make([]projectAssignment, len(routes))
	for i, route := range routes {
		assignments[i] = projectAssignment{proj: f.project, task: labels[i], route: route}
	}
	results, record, runs := f.run(t, assignments)
	if len(record.Workers) != 3 || len(runs) != 3 {
		t.Fatal("INVALID_INITIAL_DISTINCT_RECORDS")
	}
	for i, route := range routes {
		t.Run(labels[i], func(t *testing.T) {
			w := initialReadWitness(t, f, labels[i])
			joined := strings.Join(w.Args, "\n")
			t.Logf("INITIAL_DELIVERY task=%s actual_agent=%s queue_before=true swarm_before=true distinct_run=%s", labels[i], w.Agent, w.RunID)
			if w.Agent != route.agent || w.Home != f.homes[route.account] {
				t.Errorf("route/profile not delivered: agent=%s expected=%s home_matches=%t", w.Agent, route.agent, w.Home == f.homes[route.account])
			}
			modelFlag := "--model\n"
			if route.agent == "gemini" {
				modelFlag = "-m\n"
			}
			if !strings.Contains(joined, modelFlag+route.model+"\n") {
				t.Errorf("model not delivered: %s", joined)
			}
			if route.agent == "claude" && !strings.Contains(joined, "--effort\n"+route.effort+"\n") {
				t.Errorf("Claude effort not delivered: %s", joined)
			}
			worker := record.Workers[i]
			if worker.Project != f.project.Name || worker.Task != labels[i] || worker.Agent != route.agent || worker.Model != route.model || worker.Account != route.account || worker.Role != route.role || worker.Verify != route.verify || worker.ID != w.WorkerID || worker.RunID != w.RunID {
				t.Errorf("initial roster route/identity mismatch: %+v", worker)
			}
			found := false
			for _, run := range runs {
				if run.RunID == w.RunID {
					found = true
					if run.Agent != route.agent || run.Model != route.model || run.Account != route.account || (route.agent == "claude" && run.Effort != route.effort) {
						t.Errorf("registered route mismatch: %+v", run)
					}
				}
			}
			if !found {
				t.Fatal("missing exact witnessed run")
			}
			wantReason := "verified"
			if i == 1 {
				wantReason = "max-turns"
			}
			if results[i].Reason != wantReason || results[i].RunID != w.RunID {
				t.Errorf("per-worker gate not delivered: %+v", results[i])
			}
			if _, err := os.Stat(filepath.Join(f.root, "evidence", "gate-"+[]string{"one", "two", "three"}[i])); err != nil {
				t.Error("per-worker verifier effect missing")
			}
		})
	}
	if _, err := os.Stat(filepath.Join(f.root, "evidence", "gate-global")); !os.IsNotExist(err) {
		t.Error("global verifier leaked into overridden workers")
	}
}

func TestSwarmInitialRoutingNilAndEmptyInherit(t *testing.T) {
	for _, empty := range []bool{false, true} {
		t.Run(fmt.Sprint(empty), func(t *testing.T) {
			f := newInitialRouteFixture(t)
			f.options.role = "research"
			var route *initialWorkerRoute
			if empty {
				route = &initialWorkerRoute{}
			}
			results, record, _ := f.run(t, []projectAssignment{{proj: f.project, task: "initial-plain", route: route}})
			w := initialReadWitness(t, f, "initial-plain")
			if w.Agent != "claude" || w.Home != f.homes["initial-base"] || !strings.Contains(strings.Join(w.Args, "\n"), "--model\nbase-model\n") || !strings.Contains(strings.Join(w.Args, "\n"), "--effort\nmedium\n") || results[0].Reason != "verified" || record.Workers[0].Verify != f.options.verifyCmd || record.Workers[0].Role != "research" {
				t.Fatal("nil/empty route changed legacy globals")
			}
			if _, err := os.Stat(filepath.Join(f.root, "evidence", "gate-global")); err != nil {
				t.Fatal("global healthy verifier not delivered")
			}
		})
	}
}

func TestSwarmInitialRoutingInvalidRoleRefusesBeforeWrite(t *testing.T) {
	f := newInitialRouteFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	_, err := runAcrossProjects(ctx, []projectAssignment{{proj: f.project, task: "initial-plain", route: &initialWorkerRoute{role: "not-a-role"}}}, f.options)
	if err == nil || !strings.Contains(err.Error(), "role") {
		t.Errorf("invalid typed role was admitted: %v", err)
	}
	if _, err := os.Stat(filepath.Join(f.root, "evidence", "initial-plain.json")); !os.IsNotExist(err) {
		t.Error("invalid role launched owned fake")
	}
	if rows, err := swarm.Open().List(); err != nil || len(rows) != 0 {
		t.Error("invalid role wrote swarm record")
	}
	st, err := agents.LoadStore()
	if err != nil || len(st.ListRuns()) != 0 {
		t.Error("invalid role wrote run record")
	}
}

func TestSwarmInitialRoutingRefusalPreservesPolicies(t *testing.T) {
	for _, kind := range []string{"unknown-profile", "unknown-agent", "no-verify", "incompatible-floor", "mixed-valid-invalid"} {
		t.Run(kind, func(t *testing.T) {
			f := newInitialRouteFixture(t)
			route := &initialWorkerRoute{agent: "claude", account: "initial-one", model: "sonnet", effort: "low", verify: f.gate("one", false)}
			switch kind {
			case "unknown-profile", "mixed-valid-invalid":
				route.account = "missing-profile"
			case "unknown-agent":
				route.agent = "not-an-adapter"
			case "no-verify":
				route.agent, route.account, route.verify = "gemini", "initial-three", ""
				f.options.verifyCmd = ""
			case "incompatible-floor":
				route.agent, route.account = "gemini", "initial-three"
				f.options.allowWeb = true
			}
			assignments := []projectAssignment{{proj: f.project, task: "initial-plain", route: route}}
			if kind == "mixed-valid-invalid" {
				assignments = append([]projectAssignment{{proj: f.project, task: "initial-one", route: &initialWorkerRoute{account: "initial-one"}}}, assignments...)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()
			_, err := runAcrossProjects(ctx, assignments, f.options)
			if err == nil {
				t.Error("per-worker refusal was bypassed")
			}
			files, err := filepath.Glob(filepath.Join(f.root, "evidence", "*.json"))
			if err != nil || len(files) != 0 {
				t.Error("refused roster started an owned fake")
			}
			rows, err := swarm.Open().List()
			if err != nil || len(rows) != 0 {
				t.Error("invalid roster was published before all routes resolved")
			}
			st, err := agents.LoadStore()
			if err != nil || len(st.ListRuns()) != 0 {
				t.Error("invalid roster registered a run")
			}
		})
	}
}

func TestSwarmInitialRoutingBrakesAndQueueWriteRefusal(t *testing.T) {
	for _, kind := range []string{"global-stop", "queue-write-ceiling"} {
		t.Run(kind, func(t *testing.T) {
			f := newInitialRouteFixture(t)
			var before []byte
			if kind == "global-stop" {
				if err := agents.RequestStop(); err != nil {
					t.Fatal(err)
				}
			} else {
				before = []byte(`{"schema_version":999,"agents":{},"runs":[],"future":"preserve"}`)
				if err := os.WriteFile(agents.StorePath(), before, 0600); err != nil {
					t.Fatal(err)
				}
			}
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()
			results, err := runAcrossProjects(ctx, []projectAssignment{{proj: f.project, task: "initial-plain", route: &initialWorkerRoute{account: "initial-one", verify: f.gate("one", false)}}}, f.options)
			if err != nil || len(results) != 1 {
				t.Fatalf("brake fixture did not reach shared core: %+v %v", results, err)
			}
			if kind == "global-stop" {
				if !results[0].Skipped || results[0].RunID != "" {
					t.Errorf("global stop launched queued assignment: %+v", results[0])
				}
			} else {
				if results[0].Reason != "error" || !strings.Contains(results[0].Err, "newer commandem") {
					t.Errorf("queue write ceiling lost: %+v", results[0])
				}
				after, err := os.ReadFile(agents.StorePath())
				if err != nil || string(after) != string(before) {
					t.Error("refused queue write changed future bytes")
				}
			}
			files, err := filepath.Glob(filepath.Join(f.root, "evidence", "*.json"))
			if err != nil || len(files) != 0 {
				t.Error("stop or queue refusal still launched owned fake")
			}
		})
	}
}
