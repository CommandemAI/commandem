package main

// Public conduct handler controls use the existing provider-resolution seam
// and an exact private fake worker. No production injection seam is added.
import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/claudebin"
	"github.com/CommandemAI/commandem/internal/conductor"
	"github.com/CommandemAI/commandem/internal/llm"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roles"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/swarm"
)

const publicOriginalTask = "PUBLIC_ORIGINAL_TASK_77"
const publicAddedTask = "PUBLIC_ADDED_TASK_88"
const publicSynthesisBoth = "SYNTHESIS_DELIVERED_BOTH"

type publicSynthesisSpy struct {
	prompts   []string
	tokenCaps []int
	routes    []roleRow
}

func (*publicSynthesisSpy) Name() string                  { return "private-synthesis-fixture" }
func (*publicSynthesisSpy) Available() bool               { return true }
func (*publicSynthesisSpy) CostPerMillionTokens() float64 { return 0 }
func (s *publicSynthesisSpy) Query(prompt string, cap int) (string, error) {
	s.prompts = append(s.prompts, prompt)
	s.tokenCaps = append(s.tokenCaps, cap)
	if strings.Contains(prompt, "- original:") && strings.Contains(prompt, "- added:") {
		return publicSynthesisBoth, nil
	}
	return "SYNTHESIS_MISSING_ADDED", nil
}

type publicWorkerWitness struct {
	PID        int      `json:"pid"`
	Executable string   `json:"executable"`
	Home       string   `json:"home"`
	Support    string   `json:"support"`
	Args       []string `json:"args"`
	CWD        string   `json:"cwd"`
	Prompt     string   `json:"prompt"`
}
type publicFixture struct {
	logDir          string
	original, added registry.ProjectConfig
	spy             *publicSynthesisSpy
}

func TestConductPublicAddedWorkerOutputsAndSynthesis(t *testing.T) {
	for _, tc := range []struct {
		name             string
		jsonMode, reject bool
	}{
		{"json_accepted", true, false}, {"json_rejected", true, true}, {"human_branch_directory", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := preparePublicConductFixture(t, false, tc.reject)
			args := publicConductArgs(true, tc.jsonMode)
			code, out, diag := roleVerb(t, args...)
			logPublicConductDiagnostics(t, f, code, out, diag)
			if code != 0 {
				t.Fatalf("INVALID_PUBLIC_HANDLER exit=%d stdout=%s stderr=%s", code, out, diag)
			}
			checkPublicDispatchWitnesses(t, f)
			if len(f.spy.prompts) != 1 || len(f.spy.tokenCaps) != 1 || f.spy.tokenCaps[0] != 600 {
				t.Fatalf("INVALID_SYNTHESIS_DELIVERY calls=%d caps=%v; expected one integration, no decomposition", len(f.spy.prompts), f.spy.tokenCaps)
			}
			if len(f.spy.routes) != 1 || f.spy.routes[0].Role != roles.Super || f.spy.routes[0].Agent != "claude" || f.spy.routes[0].Model != "sonnet" || f.spy.routes[0].Account != "" {
				t.Fatalf("INVALID_SYNTHESIS_ROUTE_DELIVERY: %+v", f.spy.routes)
			}
			prompt := f.spy.prompts[0]
			t.Logf("PUBLIC_SYNTHESIS_ROUTE role=%s agent=%s model=%s account_empty=%t query_calls=%d max_tokens=%d", f.spy.routes[0].Role, f.spy.routes[0].Agent, f.spy.routes[0].Model, f.spy.routes[0].Account == "", len(f.spy.prompts), f.spy.tokenCaps[0])
			t.Logf("PUBLIC_SYNTHESIS_REQUEST actual_prompt=%q", prompt)
			if !strings.Contains(prompt, "CONDUCTOR reviewing") || !strings.Contains(prompt, "- original:") || !strings.Contains(prompt, "- added:") {
				t.Errorf("DELIVERED_SYNTHESIS_OMITTED_WORKER: %q", prompt)
			}
			reason := "verified"
			if tc.reject {
				reason = "max-turns"
			}
			if !strings.Contains(prompt, "- added: "+reason) || !strings.Contains(prompt, "(branch ") {
				t.Errorf("DELIVERED_SYNTHESIS_WRONG_EVIDENCE: %q", prompt)
			}
			if tc.jsonMode {
				var p struct {
					Outcomes []conductor.Outcome `json:"outcomes"`
					Review   string              `json:"review"`
					SwarmID  string              `json:"swarm_id"`
				}
				if err := json.Unmarshal([]byte(out), &p); err != nil {
					t.Fatalf("PUBLIC_JSON_NOT_ONE_OBJECT: %v stdout=%s", err, out)
				}
				if len(p.Outcomes) != 2 {
					t.Errorf("PUBLIC_OUTCOMES_OMITTED_WORKER: %+v", p.Outcomes)
					return
				}
				if p.Outcomes[0].Project != "original" || p.Outcomes[0].Task != publicOriginalTask || p.Outcomes[1].Project != "added" || p.Outcomes[1].Task != publicAddedTask || !strings.HasPrefix(p.Outcomes[1].Reason, reason) || p.Outcomes[1].Branch == "" {
					t.Errorf("PUBLIC_OUTCOMES_WRONG_ASSIGNMENT_OR_EVIDENCE: %+v", p.Outcomes)
				}
				if p.Review != publicSynthesisBoth || p.SwarmID == "" {
					t.Errorf("PUBLIC_REVIEW_BINDING: %+v", p)
				}
			} else {
				// Results.WorkingDir is the registered repository, not the temporary
				// worker cwd. Public merge instructions must name that actual repository.
				if !strings.Contains(out, "added") || !strings.Contains(out, " in "+f.added.WorkingDir) || !strings.Contains(out, publicSynthesisBoth) {
					t.Errorf("PUBLIC_HUMAN_OMITTED_WORKER_OR_WRONG_REPOSITORY: %s", out)
				}
			}
		})
	}
}

func TestConductPublicPlanAndConfirmationNeverDispatch(t *testing.T) {
	for _, tc := range []struct {
		name         string
		execute, yes bool
		code         int
	}{
		{"assign_plan_only", false, false, 0}, {"json_execute_without_yes", true, false, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := preparePublicConductFixture(t, false, false)
			args := publicConductArgs(tc.execute, true)
			if !tc.yes {
				for i := 0; i < len(args); i++ {
					if args[i] == "--yes" {
						args = append(args[:i], args[i+1:]...)
						break
					}
				}
			}
			code, out, diag := roleVerb(t, args...)
			logPublicConductDiagnostics(t, f, code, out, diag)
			if code != tc.code {
				t.Fatalf("exit=%d stdout=%s stderr=%s", code, out, diag)
			}
			if tc.execute {
				if out != "" {
					t.Errorf("REFUSAL_STDOUT_NOT_EMPTY: %q", out)
				}
			} else {
				var p struct {
					DryRun bool                `json:"dry_run"`
					Plan   []conductor.SubPlan `json:"plan"`
				}
				if err := json.Unmarshal([]byte(out), &p); err != nil || !p.DryRun || len(p.Plan) != 1 || p.Plan[0].Task != publicOriginalTask {
					t.Errorf("PLAN_WRONG: %+v %v", p, err)
				}
			}
			if len(f.spy.prompts) != 0 || len(f.spy.routes) != 0 {
				t.Errorf("PLAN_OR_REFUSAL_INVOKED_PROVIDER: queries=%d routes=%d", len(f.spy.prompts), len(f.spy.routes))
			}
			for _, name := range []string{"original.json", "added.json", "gate"} {
				if _, err := os.Stat(filepath.Join(f.logDir, name)); !os.IsNotExist(err) {
					t.Errorf("PLAN_OR_REFUSAL_DISPATCHED %s err=%v", name, err)
				}
			}
			st, err := agents.LoadStore()
			if err != nil {
				t.Fatal(err)
			}
			if len(st.ListRuns()) != 0 {
				t.Errorf("PLAN_RUNS_CREATED: %+v", st.ListRuns())
			}
			records, err := swarm.Open().List()
			if err != nil {
				t.Fatal(err)
			}
			if len(records) != 0 {
				t.Errorf("PLAN_SWARM_CREATED: %+v", records)
			}
		})
	}
}

func TestConductPublicStopDoesNotInventAddedExecution(t *testing.T) {
	f := preparePublicConductFixture(t, true, false)
	code, out, diag := roleVerb(t, publicConductArgs(true, true)...)
	logPublicConductDiagnostics(t, f, code, out, diag)
	if code != 0 {
		t.Fatalf("INVALID_STOP_HANDLER exit=%d stdout=%s stderr=%s", code, out, diag)
	}
	if _, err := os.Stat(filepath.Join(f.logDir, "original.json")); err != nil {
		t.Fatalf("INVALID_STOP_ORIGINAL_NOT_DELIVERED: %v", err)
	}
	for _, name := range []string{"added.json", "gate"} {
		if _, err := os.Stat(filepath.Join(f.logDir, name)); !os.IsNotExist(err) {
			t.Errorf("STOP_DISPATCHED_ADDED %s %v", name, err)
		}
	}
	records, err := swarm.Open().List()
	if err != nil || len(records) != 1 {
		t.Fatalf("INVALID_STOP_RECORD %v %+v", err, records)
	}
	r := records[0]
	if r.StopRequested == nil || len(r.Workers) != 2 || r.Workers[1].State != swarm.WorkerPending || r.Workers[1].RunID != "" {
		t.Errorf("STOP_FALSE_EXECUTION: %+v", r)
	}
	var p struct {
		Outcomes []conductor.Outcome `json:"outcomes"`
	}
	if err := json.Unmarshal([]byte(out), &p); err != nil || len(p.Outcomes) != 1 || p.Outcomes[0].Project != "original" {
		t.Errorf("STOP_PUBLIC_OUTCOMES_WRONG %+v %v", p, err)
	}
	if len(f.spy.prompts) != 1 || strings.Contains(f.spy.prompts[0], "- added:") {
		t.Errorf("STOP_SYNTHESIS_INVENTED_ADDED_EXECUTION: %v", f.spy.prompts)
	}
}

func publicConductArgs(execute, jsonMode bool) []string {
	args := []string{"conduct", "refactor the concurrency architecture", "--projects", "original", "--force", "--assign", "original=" + publicOriginalTask, "--agent", "claude", "--model", "sonnet", "--effort", "low", "--role", "super", "--fanout", "1", "--max-turns", "1", "--max-budget-usd", "1"}
	if execute {
		args = append(args, "--execute", "--yes")
	}
	if jsonMode {
		args = append(args, "--json")
	}
	return args
}

func preparePublicConductFixture(t *testing.T, stop, reject bool) publicFixture {
	t.Helper()
	root := ownedChildFixtureRoot(t)
	for _, name := range []string{"home", "support"} {
		if err := os.Mkdir(filepath.Join(root, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("COMMANDEM_HOME", filepath.Join(root, "support"))
	t.Setenv("HOME", filepath.Join(root, "home"))
	// Numbered testing.TempDir leaves use 0777&umask in this Go toolchain.
	// Make only these exact newly-created fixture roots explicitly private.
	for _, dir := range []string{os.Getenv("HOME"), os.Getenv("COMMANDEM_HOME")} {
		if err := os.Chmod(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, key := range []string{"POLARIS_HOME", "COMMANDEM_WORKSPACE", "COMMANDEM_AGENT_RUN", "COMMANDEM_PLUGIN", "CLAUDE_CONFIG_DIR", "CODEX_HOME", "GEMINI_CLI_HOME", "COMMANDEM_EGRESS_SANDBOX", "COMMANDEM_SANDBOX_WRITABLE"} {
		t.Setenv(key, "")
	}
	t.Setenv("COMMANDEM_AGENT_MEM_MB", "0")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	logDir := t.TempDir()
	t.Setenv("COMMANDEM_PUBLIC_LOG", logDir)
	t.Setenv("COMMANDEM_PUBLIC_SUPPORT", os.Getenv("COMMANDEM_HOME"))
	t.Setenv("COMMANDEM_PUBLIC_HOME", os.Getenv("HOME"))
	t.Setenv("COMMANDEM_PUBLIC_ROOT", filepath.Dir(os.Getenv("HOME")))
	t.Setenv("COMMANDEM_PUBLIC_AGENT", "1")
	if stop {
		t.Setenv("COMMANDEM_PUBLIC_STOP", "1")
	} else {
		t.Setenv("COMMANDEM_PUBLIC_STOP", "0")
	}
	gate := `test -f public-deliverable.txt && printf applied > "$COMMANDEM_PUBLIC_LOG/gate"`
	if reject {
		gate += "; exit 1"
	}
	t.Setenv("COMMANDEM_PUBLIC_VERIFY", gate)
	bin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'" }
	wrapper := filepath.Join(t.TempDir(), "claude-public-fixture")
	if err := os.WriteFile(wrapper, []byte("#!/bin/sh\nexec "+quote(bin)+" -test.run='^TestConductPublicFakeWorkerProcess$' -- \"$@\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(wrapper); err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0100 == 0 {
		t.Fatalf("INVALID_PINNED_FAKE_EXECUTABLE %v", err)
	}
	t.Setenv("COMMANDEM_CLAUDE_BIN", wrapper)
	if claudebin.Path() != wrapper {
		t.Fatal("INVALID_PINNED_CLAUDE_SELECTION")
	}
	project := func(name string) registry.ProjectConfig {
		dir := t.TempDir()
		git := func(args ...string) {
			t.Helper()
			c := exec.Command("git", append([]string{"-C", dir}, args...)...)
			if b, e := c.CombinedOutput(); e != nil {
				t.Fatalf("git fixture %v: %v %s", args, e, b)
			}
		}
		git("init", "-q", "-b", "main")
		git("config", "user.name", "fixture")
		git("config", "user.email", "fixture@users.noreply.github.com")
		git("config", "commit.gpgsign", "false")
		if err := os.WriteFile(filepath.Join(dir, "fixture-project"), []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
		git("add", "fixture-project")
		git("commit", "-qm", "fixture")
		p := registry.ProjectConfig{Name: name, WorkingDir: dir}
		if _, err := registry.Register(p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	f := publicFixture{logDir: logDir, original: project("original"), added: project("added"), spy: &publicSynthesisSpy{}}
	old := routeRoleProvider
	t.Cleanup(func() { routeRoleProvider = old })
	routeRoleProvider = func(row roleRow) (llm.Provider, error) { f.spy.routes = append(f.spy.routes, row); return f.spy, nil }
	return f
}

// Export synthetic handler and durable run/swarm observations before any
// fatal witness assertion. Handler exit zero alone does not prove dispatch.
func logPublicConductDiagnostics(t *testing.T, f publicFixture, code int, out, diag string) {
	t.Helper()
	t.Logf("PUBLIC_HANDLER_CAPTURE code=%d stdout=%q stderr=%q", code, out, diag)
	t.Logf("PUBLIC_LAUNCH_CONFIG private_home=%q private_support=%q selected_binary=%q configured_binary=%q", os.Getenv("HOME"), support.Dir(), claudebin.Path(), os.Getenv("COMMANDEM_CLAUDE_BIN"))
	entries, readErr := os.ReadDir(f.logDir)
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	t.Logf("PUBLIC_DELIVERY_FILES names=%q read_error=%v", names, readErr)
	type runEvidence struct{ RunID, Project, Task, Phase, Reason, Err, WorktreeBranch, SwarmID, SwarmWorker string }
	var runs []runEvidence
	store, storeErr := agents.LoadStore()
	if storeErr == nil {
		for _, r := range store.ListRuns() {
			runs = append(runs, runEvidence{r.RunID, r.Project, r.Task, string(r.Phase), r.Reason, r.Err, r.WorktreeBranch, r.SwarmID, r.SwarmWorker})
		}
	}
	encoded, encodeErr := json.Marshal(runs)
	t.Logf("PUBLIC_DURABLE_RUNS json=%s load_error=%v encode_error=%v", encoded, storeErr, encodeErr)
	type workerEvidence struct{ SwarmID, WorkerID, Project, Task, State, RunID, Branch string }
	var workers []workerEvidence
	records, swarmErr := swarm.Open().List()
	if swarmErr == nil {
		for _, record := range records {
			for _, w := range record.Workers {
				workers = append(workers, workerEvidence{record.ID, w.ID, w.Project, w.Task, string(w.State), w.RunID, w.Branch})
			}
		}
	}
	encoded, encodeErr = json.Marshal(workers)
	t.Logf("PUBLIC_DURABLE_SWARM_WORKERS json=%s load_error=%v encode_error=%v", encoded, swarmErr, encodeErr)
}

func checkPublicDispatchWitnesses(t *testing.T, f publicFixture) {
	t.Helper()
	for _, tc := range []struct{ name, task, model, effort string }{{"original", publicOriginalTask, "sonnet", "low"}, {"added", publicAddedTask, "opus", "high"}} {
		b, err := os.ReadFile(filepath.Join(f.logDir, tc.name+".json"))
		if err != nil {
			t.Fatalf("INVALID_WORKER_NOT_DELIVERED %s %v", tc.name, err)
		}
		var w publicWorkerWitness
		if err := json.Unmarshal(b, &w); err != nil {
			t.Fatal(err)
		}
		executable, executableErr := os.Executable()
		observed, observedErr := os.Stat(w.Executable)
		expected, expectedErr := os.Stat(executable)
		if executableErr != nil || observedErr != nil || expectedErr != nil || !os.SameFile(observed, expected) || w.PID <= 0 || w.Home != os.Getenv("HOME") || w.Support != os.Getenv("COMMANDEM_HOME") {
			t.Fatalf("INVALID_ACTUAL_PRIVATE_EXECUTABLE_BINDING %s pid=%d home_private=%t support_private=%t errors=%v/%v/%v", tc.name, w.PID, w.Home == os.Getenv("HOME"), w.Support == os.Getenv("COMMANDEM_HOME"), executableErr, observedErr, expectedErr)
		}
		if !strings.Contains(w.Prompt, tc.task) {
			t.Errorf("ACTUAL_WORKER_WRONG_TASK %s prompt=%q", tc.name, w.Prompt)
		}
		joined := "\n" + strings.Join(w.Args, "\n") + "\n"
		if !strings.Contains(joined, "\n--model\n"+tc.model+"\n") || !strings.Contains(joined, "\n--effort\n"+tc.effort+"\n") {
			t.Errorf("ACTUAL_WORKER_WRONG_ROUTE %s argv=%q", tc.name, w.Args)
		}
		if w.CWD == "" {
			t.Errorf("INVALID_WORKER_CWD %s", tc.name)
		}
		// The witness was written by the actual fake subprocess, not supplied
		// as expected fixture output or inferred from the queue record.
		t.Logf("PUBLIC_WORKER_DELIVERY project=%s actual_prompt=%q actual_argv=%q actual_cwd=%q", tc.name, w.Prompt, w.Args, w.CWD)

	}
	if b, err := os.ReadFile(filepath.Join(f.logDir, "gate")); err != nil || string(b) != "applied" {
		t.Fatalf("INVALID_GATE_NOT_DELIVERED %q %v", b, err)
	}
	records, err := swarm.Open().List()
	if err != nil || len(records) != 1 || len(records[0].Workers) != 2 {
		t.Fatalf("INVALID_SWARM_BINDING %+v %v", records, err)
	}
	for _, worker := range records[0].Workers {
		if worker.Branch == "" {
			t.Fatalf("INVALID_BRANCH_ARM_NOT_DELIVERED: %+v", worker)
		}
	}
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	runs := store.ListRuns()
	if len(runs) != 2 {
		t.Fatalf("INVALID_RUN_BINDING %+v", runs)
	}
	for _, r := range runs {
		if r.SwarmID != records[0].ID || r.SwarmWorker == "" {
			t.Errorf("RUN_NOT_LINKED %+v", r)
		}
		if r.Project == "added" && (r.Task != publicAddedTask || r.Model != "opus" || r.Effort != "high") {
			t.Errorf("RUN_WRONG_ADDED_BINDING %+v", r)
		}
	}
}

func TestConductPublicFakeWorkerProcess(t *testing.T) {
	if os.Getenv("COMMANDEM_PUBLIC_AGENT") != "1" {
		return
	}
	fail := func(err error) { fmt.Fprintln(os.Stderr, err); os.Exit(1) }
	// TestMain gives every subprocess a new private HOME and clears support.
	// Restore only this parent's explicitly marked private roots together.
	parentRoot := os.Getenv("COMMANDEM_PUBLIC_ROOT")
	parentHome := os.Getenv("COMMANDEM_PUBLIC_HOME")
	parentSupport := os.Getenv("COMMANDEM_PUBLIC_SUPPORT")
	tmp := filepath.Clean(os.Getenv("TMPDIR"))
	rel, relErr := filepath.Rel(tmp, parentRoot)
	if !filepath.IsAbs(tmp) || !filepath.IsAbs(parentRoot) || !filepath.IsAbs(parentHome) || !filepath.IsAbs(parentSupport) || relErr != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.Dir(parentHome) != parentRoot || filepath.Dir(parentSupport) != parentRoot {
		fail(fmt.Errorf("INVALID_CHILD_PRIVATE_ROOT_SOURCE"))
	}
	for _, path := range []string{parentRoot, parentHome, parentSupport} {
		info, err := os.Lstat(path)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0077 != 0 {
			fail(fmt.Errorf("INVALID_CHILD_PRIVATE_ROOT_PERMISSION"))
		}
	}
	t.Setenv("HOME", parentHome)
	t.Setenv("COMMANDEM_HOME", parentSupport)
	if support.Dir() != parentSupport || os.Getenv("HOME") != parentHome {
		fail(fmt.Errorf("INVALID_CHILD_PRIVATE_SUPPORT_BINDING"))
	}
	executable, err := os.Executable()
	if err != nil {
		fail(err)
	}
	b, err := os.ReadFile("fixture-project")
	if err != nil {
		fail(err)
	}
	name := string(b)
	cwd, err := os.Getwd()
	if err != nil {
		fail(err)
	}
	prompt := ""
	if len(os.Args) > 0 {
		prompt = os.Args[len(os.Args)-1]
	}
	witness, _ := json.Marshal(publicWorkerWitness{PID: os.Getpid(), Executable: executable, Home: os.Getenv("HOME"), Support: support.Dir(), Args: os.Args, CWD: cwd, Prompt: prompt})
	if err := os.WriteFile(filepath.Join(os.Getenv("COMMANDEM_PUBLIC_LOG"), name+".json"), witness, 0600); err != nil {
		fail(err)
	}
	if name == "original" {
		st := swarm.Open()
		records, err := st.List()
		if err != nil || len(records) != 1 {
			fail(fmt.Errorf("expected one private swarm: %v count=%d", err, len(records)))
		}
		if err := st.Update(records[0].ID, func(s *swarm.Swarm) error {
			_, err := s.AddWorker(swarm.Worker{Project: "added", Task: publicAddedTask, Agent: "claude", Model: "opus", Effort: "high", Verify: os.Getenv("COMMANDEM_PUBLIC_VERIFY")}, "fixture", time.Now())
			if err != nil {
				return err
			}
			if os.Getenv("COMMANDEM_PUBLIC_STOP") == "1" {
				s.RequestStop("fixture", time.Now())
			}
			return nil
		}); err != nil {
			fail(err)
		}
	}
	if err := os.WriteFile("public-deliverable.txt", []byte("synthetic public fixture\n"), 0600); err != nil {
		fail(err)
	}
	if err := json.NewEncoder(os.Stdout).Encode(map[string]any{"type": "result", "subtype": "success", "result": "AUTOPILOT_DONE", "session_id": "public-fixture-" + name, "total_cost_usd": 0.125}); err != nil {
		fail(err)
	}
}
