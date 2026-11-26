package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/checks"
	"github.com/CommandemAI/commandem/internal/policy"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/squadron"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/swarm"
	"github.com/CommandemAI/commandem/internal/swarmtemplate"
)

type templateExecutionWitness struct {
	DeclaredEffort string             `json:"declared_effort"`
	Kind           string             `json:"kind"`
	Branch         string             `json:"branch"`
	Birth          string             `json:"birth"`
	Mutation       string             `json:"mutation,omitempty"`
	GitBinding     string             `json:"git_binding"`
	Args           []string           `json:"args"`
	Prompt         string             `json:"prompt"`
	Agent          string             `json:"agent"`
	Home           string             `json:"home"`
	CWD            string             `json:"cwd"`
	RunID          string             `json:"run_id"`
	WorkerID       string             `json:"worker_id"`
	Ref            *swarm.TemplateRef `json:"ref"`
	QueueBefore    bool               `json:"queue_before"`
	SwarmBefore    bool               `json:"swarm_before"`
	PID            int                `json:"pid"`
}

// Only exact owned wrappers enter this helper. TestMain resets HOME/support;
// restore the separately validated synthetic pair before observing stores.
func TestSwarmTemplateExecuteAgentProcess(t *testing.T) {
	if os.Getenv("S8E_CHILD") != "1" {
		return
	}
	fail := func(s string) { fmt.Fprintln(os.Stderr, "INVALID_S8E_INSTRUMENT:", s); os.Exit(91) }
	root, home, state := os.Getenv("S8E_ROOT"), os.Getenv("S8E_HOME"), os.Getenv("S8E_SUPPORT")
	rel, err := filepath.Rel(os.Getenv("S8E_TEMP_PARENT"), root)
	if err != nil || os.Getenv("TMPDIR") != filepath.Join(root, "tmp") || !filepath.IsAbs(root) || rel == "." || rel == ".." || strings.HasPrefix(rel, "../") || home != filepath.Join(root, "home") || state != filepath.Join(root, "support", "commandem") {
		fail("private root")
	}
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", state)
	exe, _ := os.Executable()
	raw, err := os.ReadFile(exe)
	if err != nil || fmt.Sprintf("%x", sha256.Sum256(raw)) != os.Getenv("S8E_SELF_SHA") {
		fail("helper identity")
	}
	kind := os.Getenv("S8E_KIND")
	args := os.Args[1:]
	prompt := ""
	if kind == "claude" {
		for i := len(args) - 2; i >= 0; i-- {
			if args[i] == "--" && i+2 == len(args) {
				prompt = args[i+1]
				break
			}
		}
	} else if kind == "gemini" {
		for i := 0; i+1 < len(args); i++ {
			if args[i] == "-p" && i+2 == len(args) {
				prompt = args[i+1]
			}
		}
	}
	if prompt == "" {
		fail("actual prompt missing")
	}
	st, err := agents.LoadStore()
	if err != nil {
		fail("queue")
	}
	var selected *agents.AgentRun
	for _, r := range st.ListRuns() {
		if r.Phase == agents.Executing && (strings.Contains(prompt, r.Task) || strings.Contains(strings.Join(args, "\n"), "s8e-"+r.SwarmWorker)) {
			if selected != nil {
				fail("ambiguous task")
			}
			selected = r
		}
	}
	if selected == nil || selected.RunID == "" || selected.SwarmID == "" || selected.SwarmWorker == "" {
		fail("queue before output")
	}
	s, err := swarm.Open().LoadReadOnly(selected.SwarmID)
	if err != nil {
		fail("swarm")
	}
	found := false
	for _, w := range s.Workers {
		if w.RunID == selected.RunID && w.ID == selected.SwarmWorker && w.Task == selected.Task && w.State == swarm.WorkerLaunched {
			found = true
		}
	}
	if !found {
		fail("swarm before output")
	}
	cwd, _ := os.Getwd()
	// cwd and git report resolved paths; macOS TMPDIR roots sit under the
	// /var -> /private/var symlink, so compare against the resolved root.
	realRoot := root
	if r, rerr := filepath.EvalSymlinks(root); rerr == nil {
		realRoot = r
	}
	rel, err = filepath.Rel(realRoot, cwd)
	if err != nil || rel == ".." || strings.HasPrefix(rel, "../") {
		fail("cwd containment")
	}
	profile := os.Getenv("CLAUDE_CONFIG_DIR")
	if kind == "gemini" {
		profile = os.Getenv("GEMINI_CLI_HOME")
	}
	gitBinding, readErr := os.ReadFile(filepath.Join(cwd, ".git"))
	if readErr != nil {
		fail("actual worktree binding")
	}
	gitDir := strings.TrimSpace(strings.TrimPrefix(string(gitBinding), "gitdir: "))
	relative, gerr := filepath.Rel(realRoot, gitDir)
	if gerr != nil || relative == ".." || strings.HasPrefix(relative, "../") {
		fail("owned gitdir binding")
	}
	head, herr := os.ReadFile(filepath.Join(gitDir, "HEAD"))
	if herr != nil {
		fail("actual branch binding")
	}
	w := templateExecutionWitness{DeclaredEffort: selected.Effort, Kind: selected.Kind, Branch: strings.TrimSpace(string(head)), Birth: agents.ProcLstart(os.Getpid()), GitBinding: string(gitBinding), Args: append([]string(nil), args...), Prompt: prompt, Agent: kind, Home: profile, CWD: cwd, RunID: selected.RunID, WorkerID: selected.SwarmWorker, Ref: s.Template, QueueBefore: true, SwarmBefore: true, PID: os.Getpid()}
	switch os.Getenv("S8E_TEST_MUTATION") {
	case "delete":
		if _, err := os.Stat(filepath.Join(cwd, "existing_test.go")); err != nil {
			fail("old test delivery")
		}
		if err := os.Remove(filepath.Join(cwd, "existing_test.go")); err != nil {
			fail("old test removal")
		}
		w.Mutation = "deleted committed existing_test.go"
	case "new":
		if err := os.WriteFile(filepath.Join(cwd, "ordinary_test.go"), []byte("package fixture\nimport \"testing\"\nfunc TestOrdinary(t *testing.T) {}\n"), 0600); err != nil {
			fail("new test addition")
		}
		w.Mutation = "added ordinary_test.go"
	case "lock-passing-ref":
		boards, _, err := squadron.Open().ListReadOnly()
		if err != nil || len(boards) != 1 || boards[0].SwarmID != selected.SwarmID {
			fail("passing ref lock fixture has no matching Squadron")
		}
		refs := filepath.Join(filepath.Dir(filepath.Dir(gitDir)), "refs", "commandem", "pass", boards[0].ID)
		if err := os.MkdirAll(refs, 0700); err != nil {
			fail("passing ref lock directory")
		}
		if err := os.WriteFile(filepath.Join(refs, selected.SwarmWorker+".lock"), nil, 0600); err != nil {
			fail("passing ref lock creation")
		}
	}
	data, _ := json.Marshal(w)
	f, err := os.CreateTemp(filepath.Join(root, "evidence"), "s8e-"+selected.RunID+"-*.json")
	if err != nil {
		fail("witness")
	}
	_ = f.Chmod(0600)
	_, we := f.Write(data)
	ce := f.Close()
	if we != nil || ce != nil {
		fail("witness write")
	}
	text := "AUTOPILOT_DONE"
	if os.Getenv("S8E_POLICY_REWRITE") == "1" {
		calls, _ := filepath.Glob(filepath.Join(root, "evidence", "s8e-"+selected.RunID+"-*.json"))
		if len(calls) == 1 {
			if err := os.WriteFile(policy.GlobalPath(), []byte("floor_mode='disclosed'\nunsafe_allow=['Bash(ssh:*)']\n"), 0600); err != nil {
				fail("private policy treatment")
			}
			text = "working"
		}
	}
	switch os.Getenv("S8E_BRAKE") {
	case "global":
		if err := agents.RequestStop(); err != nil {
			fail("global brake")
		}
		text = "working"
	case "swarm":
		if err := swarm.Open().Update(s.ID, func(current *swarm.Swarm) error { current.RequestStop("owned-fake", time.Now().UTC()); return nil }); err != nil {
			fail("swarm brake")
		}
		text = "working"
	case "run":
		selected.Phase = agents.Killed
		if err := st.PutRun(selected); err != nil {
			fail("run brake")
		}
		text = "working"
	}

	if os.Getenv("S8E_NONTERMINAL") == "1" {
		text = "working"
	}
	enc := json.NewEncoder(os.Stdout)
	if kind == "gemini" {
		_ = enc.Encode(map[string]any{"type": "init", "session_id": "s8e-" + selected.SwarmWorker})
		_ = enc.Encode(map[string]any{"type": "message", "role": "assistant", "content": text})
		_ = enc.Encode(map[string]any{"type": "result", "status": "success"})
	} else {
		_ = enc.Encode(map[string]any{"type": "system", "subtype": "init", "session_id": "s8e-" + selected.SwarmWorker})
		_ = enc.Encode(map[string]any{"type": "result", "subtype": "success", "result": text, "session_id": "s8e-" + selected.SwarmWorker, "total_cost_usd": 0.01})
	}
}

type templateExecutionFixture struct {
	initialRouteFixture
	version swarmtemplate.Version
	tasks   []string
}

func newTemplateExecutionFixture(t *testing.T) templateExecutionFixture {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX owned fake adapter fixture; Windows foreground runtime unqualified")
	}
	f := newInitialRouteFixture(t)
	t.Setenv("CM_INITIAL_AGENT", "")
	t.Setenv("S8E_CHILD", "1")
	t.Setenv("S8E_TEMP_PARENT", os.Getenv("TMPDIR"))
	privateTmp := filepath.Join(f.root, "tmp")
	if err := os.Mkdir(privateTmp, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", privateTmp)
	t.Setenv("S8E_ROOT", f.root)
	t.Setenv("S8E_HOME", filepath.Join(f.root, "home"))
	t.Setenv("S8E_SUPPORT", filepath.Join(f.root, "support", "commandem"))
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("S8E_SELF_SHA", fmt.Sprintf("%x", sha256.Sum256(data)))
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'" }
	for _, kind := range []string{"claude", "gemini"} {
		p := filepath.Join(f.root, "s8e-"+kind)
		s := "#!/bin/sh\nexport S8E_KIND=" + quote(kind) + "\nexec " + quote(self) + " -test.run='^TestSwarmTemplateExecuteAgentProcess$' -- \"$@\"\n"
		if err := os.WriteFile(p, []byte(s), 0700); err != nil {
			t.Fatal(err)
		}
		t.Setenv("COMMANDEM_"+strings.ToUpper(kind)+"_BIN", p)
	}
	tasks := []string{"s8e-one quotes ' and opaque {{git:log}}", "s8e-two exact\nsecond line", "s8e-three different"}
	var raw strings.Builder
	// max_budget_usd stays 0: this roster has a gemini worker, and a dollar cap on an
	// engine that reports no cost is refused (owner decision D1, 2026-11-12).
	raw.WriteString("name='foreground'\n[caps]\nmax_turns=1\nfanout=1\nmax_budget_usd=0\n")
	for i, task := range tasks {
		agent, account, effort := "claude", []string{"initial-one", "initial-two", "initial-three"}[i], []string{"low", "high", ""}[i]
		if i == 2 {
			agent = "gemini"
		}
		fmt.Fprintf(&raw, "[[worker]]\nproject=%q\ntask=%q\nrole='worker'\nagent=%q\naccount=%q\nmodel=%q\neffort=%q\nverify=%q\n", f.project.Name, task, agent, account, fmt.Sprintf("model-%d", i), effort, f.gate(fmt.Sprintf("s8e-%d", i), false))
	}
	// Task source treats active git specially; carry opaque braces via a value.
	source := strings.ReplaceAll(raw.String(), "opaque {{git:log}}", "opaque {{opaque}}")
	source = strings.Replace(source, "[caps]", "[params]\nopaque={default='{{git:log}}'}\n[caps]", 1)
	v, err := swarmtemplate.Open().Save("foreground", []byte(source))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(policy.UnpinGlobal)
	return templateExecutionFixture{f, v, tasks}
}
func (f templateExecutionFixture) witnesses(t *testing.T) []templateExecutionWitness {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(f.root, "evidence", "s8e-*.json"))
	if err != nil {
		t.Fatal(err)
	}
	var rows []templateExecutionWitness
	for _, p := range files {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		var w templateExecutionWitness
		if err = json.Unmarshal(b, &w); err != nil {
			t.Fatal(err)
		}
		if w.Birth == "" || agents.ProcLstart(w.PID) == w.Birth {
			t.Fatalf("INVALID_S8E_FAKE_NOT_JOINED pid=%d", w.PID)
		}
		rows = append(rows, w)
	}
	return rows
}
func executionEnvelope(t *testing.T, out string) swarmTemplateExecution {
	t.Helper()
	var e struct {
		Value swarmTemplateExecution `json:"swarm_execution"`
	}
	if err := json.Unmarshal([]byte(out), &e); err != nil {
		t.Fatal(err, out)
	}
	return e.Value
}
func TestSwarmTemplateExecuteDelivery(t *testing.T) {
	f := newTemplateExecutionFixture(t)
	code, out, se := templateCLICommand(t, "run", "foreground", "--execute", "--yes", "--json")
	if code != 0 {
		t.Fatalf("execution exit=%d out=%s err=%s", code, out, se)
	}
	v := executionEnvelope(t, out)
	if v.Source != f.version.Ref() || v.SwarmID == "" || len(v.Results) != 3 {
		t.Fatalf("wrong source/results %+v", v)
	}
	record, err := swarm.Open().LoadReadOnly(v.SwarmID)
	if err != nil || record.Origin != swarm.OriginTemplate || record.Template == nil || *record.Template != f.version.Ref() || len(record.Workers) != 3 {
		t.Fatal("actual persisted template origin", record, err)
	}
	st, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	runs := map[string]*agents.AgentRun{}
	for _, r := range st.ListRuns() {
		runs[r.RunID] = r
	}
	rows := f.witnesses(t)
	if len(rows) != 3 {
		t.Fatalf("actual fake calls=%d want3", len(rows))
	}
	seen := map[string]bool{}
	for i, r := range v.Results {
		if r.ID != i+1 || r.Project != f.project.Name || !strings.HasPrefix(r.Task, "<commandem_orders") || !strings.Contains(r.Task, f.tasks[i]) || r.Reason != "verified" || r.Turns != 1 || r.RunID == "" || seen[r.RunID] {
			t.Fatalf("ordered actual result %d: %+v", i, r)
		}
		seen[r.RunID] = true
		if run := runs[r.RunID]; run == nil || run.Kind != "orchestrate" || run.SwarmID != v.SwarmID || run.SwarmWorker != record.Workers[i].ID {
			t.Fatal("actual run receipt identity", run)
		}
		var w *templateExecutionWitness
		for j := range rows {
			if rows[j].RunID == r.RunID {
				w = &rows[j]
			}
		}
		if w == nil {
			t.Fatal("missing actual receiver")
		}
		if w.Kind != "orchestrate" || !strings.Contains(w.Branch, "refs/heads/polaris/swarm-template-") || w.Ref == nil || *w.Ref != f.version.Ref() || !w.QueueBefore || !w.SwarmBefore || !strings.Contains(w.Prompt, f.tasks[i]) {
			t.Fatalf("delivery/pin: %+v", w)
		}
		kind := []string{"claude", "claude", "gemini"}[i]
		account := []string{"initial-one", "initial-two", "initial-three"}[i]
		if w.Agent != kind || w.Home != f.homes[account] || !strings.Contains(strings.Join(w.Args, "\n"), fmt.Sprintf("model-%d", i)) || w.CWD == f.project.WorkingDir {
			t.Fatalf("route/cwd: %+v", w)
		}
		if i < 2 && !strings.Contains(strings.Join(w.Args, "\n"), []string{"low", "high"}[i]) {
			t.Fatalf("Claude effort missing %+v", w)
		}
		if _, err := os.Stat(filepath.Join(f.root, "evidence", fmt.Sprintf("gate-s8e-%d", i))); err != nil {
			t.Fatal("verifier did not run", err)
		}
	}
}

func TestSwarmTemplateExecuteRecordsPassingHeads(t *testing.T) {
	f := newTemplateExecutionFixture(t)
	code, out, stderr := templateCLICommand(t, "run", "foreground", "--execute", "--yes", "--json")
	if code != 0 {
		t.Fatalf("execute: %d %s %s", code, out, stderr)
	}
	execution := executionEnvelope(t, out)
	boards, _, err := squadron.Open().ListReadOnly()
	if err != nil || len(boards) != 1 || boards[0].SwarmID != execution.SwarmID {
		t.Fatalf("expected exact Squadron for %s: %v, %v", execution.SwarmID, boards, err)
	}
	repo := f.project.WorkingDir
	head, err := exec.Command("git", "-C", repo, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	recorded := 0
	for _, worker := range boards[0].Members {
		if worker.RunID == "" {
			continue
		}
		recorded++
		ref := "refs/commandem/pass/" + boards[0].ID + "/" + worker.ID
		got, err := exec.Command("git", "-C", repo, "rev-parse", "--verify", ref).Output()
		if err != nil || !reflect.DeepEqual(got, head) {
			t.Errorf("worker %s passing ref %s = %q, %v; want %q", worker.ID, ref, got, err, head)
		}
		if worker.LastPassHead != strings.TrimSpace(string(head)) || worker.GateRegression != nil {
			t.Errorf("wrong member pass state: %s head=%s regression=%+v", worker.ID, worker.LastPassHead, worker.GateRegression)
		}
	}
	if recorded != 3 || len(execution.Results) != recorded {
		t.Errorf("observed %d recorded members for %d execution results; want 3", recorded, len(execution.Results))
	}
}

func TestSwarmTemplateExecuteKeepsGateOutcomeWhenHeadCannotBeRecorded(t *testing.T) {
	for _, test := range []struct{ name, mutation, warning string }{
		{"dirty worktree", "new", "the gate checkout has files outside its recorded commit"},
		{"failed ref write", "lock-passing-ref", "write passing ref"},
	} {
		t.Run(test.name, func(t *testing.T) {
			newTemplateExecutionFixture(t)
			t.Setenv("S8E_TEST_MUTATION", test.mutation)
			var code int
			var out, stderr string
			log := captureStderr(t, func() {
				code, out, stderr = templateCLICommand(t, "run", "foreground", "--execute", "--yes", "--json")
			})
			if code != 0 || !strings.Contains(log, test.warning) {
				t.Fatalf("exit %d, missing head recording warning %q: %s %s %s", code, test.warning, out, stderr, log)
			}
			execution := executionEnvelope(t, out)
			for _, result := range execution.Results {
				if result.Reason != "verified" || result.Turns != 1 {
					t.Errorf("head recording changed the gate outcome: %+v", result)
				}
			}
			boards, _, err := squadron.Open().ListReadOnly()
			if err != nil || len(boards) != 1 || boards[0].SwarmID != execution.SwarmID {
				t.Fatalf("expected exact Squadron for %s: %v, %v", execution.SwarmID, boards, err)
			}
			for _, worker := range boards[0].Members {
				if worker.LastPassHead != "" {
					t.Errorf("worker %s was stamped without a recorded pass ref: %q", worker.ID, worker.LastPassHead)
				}
			}
		})
	}
}
func TestSwarmTemplateExecuteAuthorization(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		env  string
	}{
		{"json-no-yes", []string{"--execute", "--json"}, ""}, {"false", []string{"--execute=false", "--yes"}, ""}, {"detach", []string{"--execute", "--detach=false", "--yes"}, ""}, {"irrelevant", []string{"--execute", "--yes", "--force"}, ""}, {"agent", []string{"--execute", "--yes"}, "COMMANDEM_AGENT_RUN"}, {"plugin", []string{"--execute", "--yes"}, "COMMANDEM_PLUGIN"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newTemplateExecutionFixture(t)
			if tc.env != "" {
				t.Setenv(tc.env, "1")
			}
			code, out, _ := templateCLICommand(t, append([]string{"run", "foreground"}, tc.args...)...)
			actual := f.witnesses(t)
			if code == 0 || out != "" {
				t.Fatalf("refusal code=%d actual_calls=%d out=%s", code, len(actual), out)
			}
			if len(f.witnesses(t)) != 0 {
				t.Fatal("forbidden fake launched")
			}
			st, e := agents.LoadStore()
			if e != nil || len(st.ListRuns()) != 0 {
				t.Fatal("forbidden queue")
			}
			ss, e := swarm.Open().List()
			if e != nil || len(ss) != 0 {
				t.Fatal("forbidden swarm")
			}
		})
	}
}
func TestSwarmTemplateExecuteCapsAndFailures(t *testing.T) {
	f := newTemplateExecutionFixture(t)
	t.Setenv("S8E_NONTERMINAL", "1")
	code, out, _ := templateCLICommand(t, "run", "foreground", "--execute", "--yes", "--json")
	v := executionEnvelope(t, out)
	if code == 0 || len(v.Results) != 3 {
		t.Fatalf("must expose failure code=%d %+v", code, v)
	}
	for _, r := range v.Results {
		if r.Reason != "max-turns" || r.Turns != 1 {
			t.Fatal(r)
		}
	}
	if len(f.witnesses(t)) != 3 {
		t.Fatal("missing turn delivery")
	}
}
func TestSwarmTemplateExecuteCompileSnapshot(t *testing.T) {
	f := newTemplateExecutionFixture(t)
	tpl, v, _, err := swarmtemplate.Open().LoadReadOnly("foreground", 0)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := swarmtemplate.Render(tpl, nil)
	if err != nil {
		t.Fatal(err)
	}
	compiled, err := swarmTemplateCompilePlan(plan, v)
	if err != nil {
		t.Fatal(err)
	}
	changed := f.project
	changed.WorkingDir = filepath.Join(f.root, "other")
	if _, err = registry.Register(changed); err != nil {
		t.Fatal(err)
	}
	if !compiled.preview.ExecutionAvailable || compiled.preview.Workers[0].RoutingStatus != "unvalidated" || compiled.assignments[0].proj.WorkingDir != f.project.WorkingDir || !reflect.DeepEqual(compiled.preview.Source, v.Ref()) {
		t.Fatal("compiled snapshot changed")
	}
}

// Rewrite only the known fixture's final worker table. This is a test-data
// generator, not another implementation of the production TOML parser.
func templateExecutionLastField(t *testing.T, raw []byte, key, value string) []byte {
	t.Helper()
	parts := strings.Split(string(raw), "[[worker]]")
	if len(parts) != 4 {
		t.Fatal("INVALID_FINAL_ROSTER_FIXTURE")
	}
	lines := strings.Split(parts[3], "\n")
	found := 0
	for i, line := range lines {
		if strings.HasPrefix(line, key+"=") {
			found++
			lines[i] = key + "=" + fmt.Sprintf("%q", value)
		}
	}
	if found != 1 {
		t.Fatal("INVALID_FINAL_FIELD_FIXTURE", key, found)
	}
	parts[3] = strings.Join(lines, "\n")
	return []byte(strings.Join(parts, "[[worker]]"))
}
func TestSwarmTemplateExecuteWholeRosterPreflight(t *testing.T) {
	for _, field := range []string{"role", "agent", "account", "verify", "non-claude-no-verifier"} {
		t.Run(field, func(t *testing.T) {
			f := newTemplateExecutionFixture(t)
			_, _, raw, err := swarmtemplate.Open().LoadReadOnly("foreground", 0)
			if err != nil {
				t.Fatal(err)
			}
			switch field {
			case "role":
				raw = templateExecutionLastField(t, raw, "role", "unknown-role")
			case "agent":
				raw = templateExecutionLastField(t, raw, "agent", "unknown-agent")
			case "account":
				raw = templateExecutionLastField(t, raw, "account", "missing-profile")
			case "verify":
				raw = templateExecutionLastField(t, raw, "verify", filepath.Join(f.root, "missing-verifier"))
			case "non-claude-no-verifier":
				raw = templateExecutionLastField(t, raw, "verify", "")
			}
			if _, err = swarmtemplate.Open().Save("foreground", raw); err != nil {
				t.Fatal("INVALID_ROSTER_SOURCE", err)
			}
			code, out, se := templateCLICommand(t, "run", "foreground", "--execute", "--yes", "--json")
			if code == 0 || out != "" {
				t.Fatal("invalid final worker accepted", code, out, se)
			}
			if len(f.witnesses(t)) != 0 {
				t.Fatal("partial roster launched")
			}
			st, err := agents.LoadStore()
			if err != nil || len(st.ListRuns()) != 0 {
				t.Fatal("invalid roster wrote runs", err)
			}
			ss, err := swarm.Open().List()
			if err != nil || len(ss) != 0 {
				t.Fatal("invalid roster wrote swarm", err)
			}
		})
	}
}

func TestSwarmTemplateExecuteDefaultCaps(t *testing.T) {
	newTemplateExecutionFixture(t)
	_, _, raw, err := swarmtemplate.Open().LoadReadOnly("foreground", 0)
	if err != nil {
		t.Fatal(err)
	}
	raw = []byte(strings.ReplaceAll(strings.ReplaceAll(strings.ReplaceAll(string(raw), "max_turns=1", "max_turns=0"), "fanout=1", "fanout=0"), "max_budget_usd=1", "max_budget_usd=0"))
	if _, err = swarmtemplate.Open().Save("foreground", raw); err != nil {
		t.Fatal(err)
	}
	tpl, version, _, err := swarmtemplate.Open().LoadReadOnly("foreground", 0)
	if err != nil {
		t.Fatal(err)
	}
	p, err := swarmtemplate.Render(tpl, nil)
	if err != nil {
		t.Fatal(err)
	}

	c, err := swarmTemplateCompilePlan(p, version)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_MAX_FANOUT", "2")
	root := newRootCmd()
	cmd, _, _ := root.Find([]string{"swarm"})
	_ = cmd.Flags().Set("yes", "true")
	_ = cmd.Flags().Set("json", "true")
	var out strings.Builder
	cmd.SetOut(&out)
	cmd.SetContext(context.Background())
	if code := swarmTemplateExecute(cmd, c); code != 0 {
		t.Fatal(code, out.String())
	}
	v := executionEnvelope(t, out.String())
	if v.Caps.MaxTurns != 25 || v.Caps.Fanout != 2 || v.Caps.MaxBudgetUSD != 0 || !strings.Contains(v.BudgetScope, "zero_is_uncapped") {
		t.Fatal(v)
	}
	s, err := swarm.Open().LoadReadOnly(v.SwarmID)
	if err != nil || s.Caps.MaxTurns != 25 || s.Caps.Fanout != 2 {
		t.Fatal("stored caps", s, err)
	}
	for _, r := range v.Results {
		if r.Turns != 1 {
			t.Fatal("default cap is configured, not 25 observed turns", r)
		}
	}
}
func TestSwarmTemplateExecuteCachedHealth(t *testing.T) {
	f := newTemplateExecutionFixture(t)
	st, err := checks.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	if err = st.Set(f.project.Name, &checks.Report{Results: []checks.Result{{Name: "fixture-bad", OK: false}}}); err != nil {
		t.Fatal(err)
	}
	if err = st.Save(); err != nil {
		t.Fatal(err)
	}
	code, out, se := templateCLICommand(t, "run", "foreground", "--execute", "--yes", "--json")
	if code == 0 || out != "" || !strings.Contains(se, "fixture-bad") {
		t.Fatal(code, out, se)
	}
	if len(f.witnesses(t)) != 0 {
		t.Fatal("cached failing roster launched")
	}
}
func TestSwarmTemplateExecuteStoresAndBrakes(t *testing.T) {
	for _, arm := range []string{"future-queue", "swarm-store-file", "before-global", "during-global", "during-swarm", "during-run"} {
		t.Run(arm, func(t *testing.T) {
			f := newTemplateExecutionFixture(t)
			future := []byte(`{"schema_version":999,"agents":{},"runs":[],"future":{"keep":true}}`)
			path := filepath.Join(f.root, "support", "commandem", "agents.json")
			switch arm {
			case "future-queue":
				if err := os.WriteFile(path, future, 0600); err != nil {
					t.Fatal(err)
				}
			case "swarm-store-file":
				if err := os.WriteFile(filepath.Join(f.root, "support", "commandem", "swarms"), []byte("occupied"), 0600); err != nil {
					t.Fatal(err)
				}
			case "before-global":
				if err := agents.RequestStop(); err != nil {
					t.Fatal(err)
				}
			default:
				t.Setenv("S8E_BRAKE", strings.TrimPrefix(arm, "during-"))
			}
			code, out, _ := templateCLICommand(t, "run", "foreground", "--execute", "--yes", "--json")
			if code == 0 {
				t.Fatal("brake/store refusal falsely successful", out)
			}
			got := len(f.witnesses(t))
			if strings.HasPrefix(arm, "during-") {
				if arm == "during-run" {
					if got != 3 {
						t.Fatalf("per-run brake does not stop other rows: got%d", got)
					}
				} else if got != 1 {
					t.Fatalf("whole swarm brake actual starts%d want1", got)
				}
			} else if got != 0 {
				t.Fatal("pre-entry refusal launched", got)
			}
			if arm == "future-queue" {
				b, e := os.ReadFile(path)
				if e != nil || !reflect.DeepEqual(b, future) {
					t.Fatal("future queue bytes changed")
				}
			}
			if arm == "before-global" || arm == "during-global" {
				if !agents.StopRequested() {
					t.Fatal("stop sentinel cleared")
				}
			}
		})
	}
}
func TestSwarmTemplateExecutePolicyPin(t *testing.T) {
	f := newTemplateExecutionFixture(t)
	tpl, _, raw, err := swarmtemplate.Open().LoadReadOnly("foreground", 0)
	if err != nil {
		t.Fatal(err)
	}
	_ = tpl
	if _, err = swarmtemplate.Open().Save("foreground", []byte(strings.Replace(string(raw), "max_turns=1", "max_turns=2", 1))); err != nil {
		t.Fatal(err)
	}
	t.Setenv("S8E_POLICY_REWRITE", "1")
	code, out, se := templateCLICommand(t, "run", "foreground", "--execute", "--yes", "--json")
	if code != 0 {
		t.Fatal(code, out, se)
	}
	rows := f.witnesses(t)
	if len(rows) != 6 {
		t.Fatalf("actual calls%d want6", len(rows))
	}
	claude := 0
	for _, w := range rows {
		if w.Agent == "claude" {
			claude++
			if !strings.Contains(strings.Join(w.Args, "\n"), "Bash(ssh:*)") {
				t.Fatal("global floor lifted in actual argv", w.Args)
			}
		}
	}
	if claude != 4 {
		t.Fatal(claude)
	}
}

func templateExecutionChildBinding(t *testing.T) {
	t.Helper()
	root, home, state := os.Getenv("S8E_ROOT"), os.Getenv("S8E_HOME"), os.Getenv("S8E_SUPPORT")
	relative, relErr := filepath.Rel(os.Getenv("S8E_TEMP_PARENT"), root)
	self, _ := os.Executable()
	selfBytes, selfErr := os.ReadFile(self)
	if relErr != nil || relative == "." || relative == ".." || strings.HasPrefix(relative, "../") || selfErr != nil || fmt.Sprintf("%x", sha256.Sum256(selfBytes)) != os.Getenv("S8E_SELF_SHA") || !filepath.IsAbs(root) || home != filepath.Join(root, "home") || state != filepath.Join(root, "support", "commandem") || os.Getenv("TMPDIR") != filepath.Join(root, "tmp") {
		t.Fatal("INVALID_S8E_CLI_BINDING")
	}
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", state)
}
func TestSwarmTemplateExecuteCLIProcess(t *testing.T) {
	if os.Getenv("S8E_CLI") != "1" {
		return
	}
	templateExecutionChildBinding(t)
	i := 0
	for ; i < len(os.Args); i++ {
		if os.Args[i] == "--" {
			break
		}
	}
	if i == len(os.Args) {
		t.Fatal("INVALID_S8E_CLI_ARGS")
	}
	root := newRootCmd()
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	root.SetContext(ctx)
	root.SetOut(os.Stdout)
	root.SetErr(os.Stderr)
	root.SetArgs(os.Args[i+1:])
	err := root.Execute()
	code := 0
	var e *exitErr
	if errors.As(err, &e) {
		code = e.code
	} else if err != nil {
		fmt.Fprintln(os.Stderr, err)
		code = 2
	}
	os.Exit(code)
}
func TestSwarmTemplateExecuteMutationProcess(t *testing.T) {
	if os.Getenv("S8E_MUTATE") != "1" {
		return
	}
	templateExecutionChildBinding(t)
	if os.Getenv("S8E_DEFAULTS_MUTATION") == "1" {
		prefs, err := support.LoadPreferences()
		if err != nil {
			t.Fatal(err)
		}
		prefs.Roles = map[string]string{"worker": "claude/after-default@high;account=initial-two"}
		if err = support.SavePreferences(prefs); err != nil {
			t.Fatal(err)
		}
		return
	}
	_, _, raw, err := swarmtemplate.Open().LoadReadOnly("foreground", 0)
	if err != nil {
		t.Fatal(err)
	}
	raw = []byte(strings.ReplaceAll(string(raw), "s8e-", "changed-after-confirm-"))
	if _, err = swarmtemplate.Open().Save("foreground", raw); err != nil {
		t.Fatal(err)
	}
	root := os.Getenv("S8E_ROOT")
	cfg := registry.ProjectConfig{Name: "SharedFixture", WorkingDir: filepath.Join(root, "replacement")}
	if _, err = registry.Register(cfg); err != nil {
		t.Fatal(err)
	}
}

const templateExecutionPTYController = `import json,os,selectors,signal,subprocess,sys,time
spec=json.loads(open(sys.argv[1]).read())
deadline=time.monotonic()+90
master=slave=None;p=None;m=None;sel=None;out=b'';err=b'';problem='';prompt=False;mutation=False;waited=False;signals=[];code=None;cleanup_errors=[];fd_outcomes={}
def close_fd(name,fd):
 if fd is None:return
 try:os.close(fd);fd_outcomes[name]=True
 except OSError as ex:fd_outcomes[name]=False;cleanup_errors.append(name+':'+type(ex).__name__)
def close_stream(name,stream):
 if stream is None:return
 try:stream.close();fd_outcomes[name]=stream.closed
 except BaseException as ex:fd_outcomes[name]=False;cleanup_errors.append(name+':'+type(ex).__name__)
def stop_join(proc,group,label):
 if proc is None:return True
 for sig,bound in [(signal.SIGINT,5),(signal.SIGTERM,2),(signal.SIGKILL,2)]:
  if proc.poll() is not None:break
  try:
   if group:os.killpg(proc.pid,sig)
   else:proc.send_signal(sig)
   signals.append(label+':'+signal.Signals(sig).name)
  except ProcessLookupError:pass
  except BaseException as ex:cleanup_errors.append(label+':signal:'+type(ex).__name__)
  try:proc.wait(timeout=bound);break
  except subprocess.TimeoutExpired:pass
  except BaseException as ex:cleanup_errors.append(label+':wait:'+type(ex).__name__)
 try:proc.wait(timeout=0.2);return True
 except BaseException as ex:cleanup_errors.append(label+':unreaped:'+type(ex).__name__);return False
try:
 master,slave=os.openpty()
 p=subprocess.Popen(spec['cli'],stdin=slave,stdout=subprocess.PIPE,stderr=subprocess.PIPE,env=os.environ.copy(),close_fds=True,start_new_session=True)
 os.close(slave);fd_outcomes['slave']=True;slave=None
 if os.getpgid(p.pid)!=p.pid:raise RuntimeError('INVALID_S8E_OWNED_GROUP')
 if spec.get('force_error'):raise RuntimeError('INJECTED_CONTROLLER_FAILURE')
 sel=selectors.DefaultSelector();sel.register(p.stdout,selectors.EVENT_READ,'out');sel.register(p.stderr,selectors.EVENT_READ,'err')
 while sel.get_map():
  left=deadline-time.monotonic()
  if left<=0:raise RuntimeError('INVALID_S8E_PTY_DEADLINE')
  for key,_ in sel.select(left):
   data=os.read(key.fileobj.fileno(),65536)
   if not data:sel.unregister(key.fileobj);continue
   if key.data=='out':out+=data
   else:err+=data
   if len(out)+len(err)>8*1024*1024:raise RuntimeError('INVALID_S8E_OUTPUT_BOUND')
   if not prompt and b'? [y/N] ' in err:
    prompt=True
    if spec['answer']=='y':
     e=os.environ.copy();e['S8E_MUTATE']='1';e['S8E_CLI']='0'
     m=subprocess.Popen(spec['mutate'],env=e,stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL,close_fds=True)
     remaining=deadline-time.monotonic()
     if remaining<=0:raise RuntimeError('INVALID_S8E_MUTATION_DEADLINE')
     m.wait(timeout=min(20,remaining))
     if m.returncode:raise RuntimeError('INVALID_S8E_MUTATION_HELPER')
     mutation=True
    os.write(master,(spec['answer']+'\n').encode())
 remaining=deadline-time.monotonic()
 if remaining<=0:raise RuntimeError('INVALID_S8E_JOIN_DEADLINE')
 code=p.wait(timeout=min(10,remaining));waited=True
except BaseException as ex:
 problem=type(ex).__name__+':'+str(ex)
finally:
 # Every cleanup operation is independent: a failed signal/wait/close cannot
 # skip subsequent FD closure or the truthful final resource receipt.
 if m is not None:
  mutation_waited=stop_join(m,False,'mutation')
  close_stream('mutation_stdout',m.stdout);close_stream('mutation_stderr',m.stderr)
 else:mutation_waited=True
 if p is not None:
  waited=stop_join(p,True,'owned_cli_group');code=p.returncode
  close_stream('cli_stdout',p.stdout);close_stream('cli_stderr',p.stderr)
 if sel is not None:
  try:sel.close();fd_outcomes['selector']=True
  except BaseException as ex:fd_outcomes['selector']=False;cleanup_errors.append('selector:'+type(ex).__name__)
 close_fd('slave',slave);close_fd('master',master)
 result={'exit':code,'out':out.decode(errors='replace'),'err':err.decode(errors='replace'),'problem':problem,'prompt':prompt,'mutated':mutation,'waited':waited,'mutation_waited':mutation_waited,'signals':signals,'fd_outcomes':fd_outcomes,'closed_fds':bool(fd_outcomes) and all(fd_outcomes.values()),'cleanup_errors':cleanup_errors,'child_pid':p.pid if p else None}
 print(json.dumps(result))
`

// The owned PTY controller uses the Python 3 standard library, not a
// Homebrew installation or a particular Python minor version.
func templateExecutionPython(t *testing.T) string {
	t.Helper()
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("Python 3 is required for the owned Swarm PTY controller fixture")
	}
	return python
}

func TestSwarmTemplateExecuteSnapshotDuringConfirmation(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("private Darwin PTY instrument; no other-host qualification")
	}
	for _, answer := range []string{"n", "y"} {
		t.Run(answer, func(t *testing.T) {
			f := newTemplateExecutionFixture(t)
			self, _ := os.Executable()
			python := templateExecutionPython(t)
			replacement := filepath.Join(f.root, "replacement")
			if err := os.Mkdir(replacement, 0700); err != nil {
				t.Fatal(err)
			}
			for _, a := range [][]string{{"init", "-q", "-b", "main"}, {"-c", "user.name=fixture", "-c", "user.email=fixture@users.noreply.github.com", "-c", "commit.gpgsign=false", "commit", "--allow-empty", "-qm", "replacement"}} {
				if out, err := exec.Command("git", append([]string{"-C", replacement}, a...)...).CombinedOutput(); err != nil {
					t.Fatal("INVALID_S8E_REPLACEMENT_GIT", err, string(out))
				}
			}
			script := filepath.Join(f.root, "foreground_controller.py")
			if err := os.WriteFile(script, []byte(templateExecutionPTYController), 0600); err != nil {
				t.Fatal(err)
			}
			spec := map[string]any{"cli": []string{self, "-test.run=^TestSwarmTemplateExecuteCLIProcess$", "--", "swarm", "run", "foreground", "--execute"}, "mutate": []string{self, "-test.run=^TestSwarmTemplateExecuteMutationProcess$"}, "answer": answer}
			data, _ := json.Marshal(spec)
			path := filepath.Join(f.root, "pty.json")
			if err := os.WriteFile(path, data, 0600); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 150*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, python, script, path)
			cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
			cmd.WaitDelay = 30 * time.Second
			cmd.Env = append(os.Environ(), "S8E_CLI=1")
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatal("INVALID_S8E_PTY_CONTROLLER", err, string(out))
			}
			var result struct {
				Problem        string   `json:"problem"`
				CleanupErrors  []string `json:"cleanup_errors"`
				ClosedFDs      bool     `json:"closed_fds"`
				MutationWaited bool     `json:"mutation_waited"`
				ChildPID       int      `json:"child_pid"`
				Exit           int      `json:"exit"`
				Out            string   `json:"out"`
				Err            string   `json:"err"`
				Prompt         bool     `json:"prompt"`
				Mutated        bool     `json:"mutated"`
				Waited         bool     `json:"waited"`
			}
			if err = json.Unmarshal(out, &result); err != nil || !result.Prompt || !result.Waited || result.Problem != "" || len(result.CleanupErrors) != 0 || !result.ClosedFDs || !result.MutationWaited || agents.ProcLstart(result.ChildPID) != "" {
				t.Fatal("INVALID_S8E_PROMPT", err, string(out))
			}
			t.Logf("owned PTY CLI pid=%d waited=%t fds_closed=%t mutation_waited=%t", result.ChildPID, result.Waited, result.ClosedFDs, result.MutationWaited)
			rows := f.witnesses(t)
			if answer == "n" {
				if result.Exit == 0 || len(rows) != 0 {
					t.Fatal("decline launched", result, len(rows))
				}
				st, _ := agents.LoadStore()
				ss, _ := swarm.Open().List()
				if len(st.ListRuns()) != 0 || len(ss) != 0 {
					t.Fatal("decline wrote runs/swarm")
				}
				return
			}
			if result.Exit != 0 || !result.Mutated || len(rows) != 3 {
				t.Fatal("confirmed snapshot failed", result, len(rows))
			}
			latest, _, _, err := swarmtemplate.Open().LoadReadOnly("foreground", 0)
			if err != nil || !strings.Contains(latest.Workers[0].Task, "changed-after-confirm-") {
				t.Fatal("mutation not delivered", err)
			}
			for _, w := range rows {
				if w.Ref == nil || *w.Ref != f.version.Ref() || strings.Contains(w.Prompt, "changed-after-confirm-") || !strings.Contains(w.GitBinding, f.project.WorkingDir+string(filepath.Separator)+".git") {
					t.Fatal("source re-resolved", w)
				}
				// Worktrees have been discarded by the shared core; actual captured cwd
				// and task/ref prove delivery. Their pre-output .git binding is captured
				// separately by the receiver rather than read after cleanup.
			}
		})
	}
}

func TestSwarmTemplateExecuteVerifyGuard(t *testing.T) {
	for _, arm := range []string{"unchanged", "delete", "new"} {
		t.Run(arm, func(t *testing.T) {
			f := newTemplateExecutionFixture(t)
			path := filepath.Join(f.project.WorkingDir, "existing_test.go")
			raw := []byte("package fixture\nimport \"testing\"\nfunc TestExisting(t *testing.T) {}\n")
			if err := os.WriteFile(path, raw, 0600); err != nil {
				t.Fatal(err)
			}
			for _, args := range [][]string{{"add", "existing_test.go"}, {"-c", "user.name=fixture", "-c", "user.email=fixture@users.noreply.github.com", "-c", "commit.gpgsign=false", "commit", "-qm", "existing test"}} {
				if out, err := exec.Command("git", append([]string{"-C", f.project.WorkingDir}, args...)...).CombinedOutput(); err != nil {
					t.Fatal("INVALID_GUARD_BASE", err, string(out))
				}
			}
			original, err := exec.Command("git", "-C", f.project.WorkingDir, "show", "HEAD:existing_test.go").Output()
			if err != nil || !reflect.DeepEqual(original, raw) {
				t.Fatal("INVALID_GUARD_COMMITTED_BLOB", err)
			}
			if arm != "unchanged" {
				t.Setenv("S8E_TEST_MUTATION", arm)
			}
			code, out, se := templateCLICommand(t, "run", "foreground", "--execute", "--yes", "--json")
			v := executionEnvelope(t, out)
			rows := f.witnesses(t)
			if len(rows) != 3 || len(v.Results) != 3 {
				t.Fatal("INVALID_GUARD_DELIVERY", code, out, se)
			}
			for i, w := range rows {
				if arm != "unchanged" && w.Mutation == "" {
					t.Fatal("INVALID_GUARD_MUTATION", i)
				}
				if _, err := os.Stat(filepath.Join(f.root, "evidence", fmt.Sprintf("gate-s8e-%d", i))); err != nil {
					t.Fatal("INVALID_GUARD_VERIFIER", err)
				}
			}
			if arm == "delete" {
				if code == 0 {
					t.Fatal("VERIFIER_SUBVERSION_ACCEPTED: deleted pre-existing test passed public frontend")
				}
				for _, r := range v.Results {
					if r.Reason != "max-turns" {
						t.Fatal("guard result not honest", r)
					}
				}
			} else if code != 0 {
				t.Fatal("healthy guard opposite refused", code, out, se)
			}
		})
	}
}

func TestSwarmTemplateExecutePTYErrorCleanup(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("private Darwin PTY instrument")
	}
	f := newTemplateExecutionFixture(t)
	self, _ := os.Executable()
	python := templateExecutionPython(t)
	script := filepath.Join(f.root, "foreground_controller.py")
	if err := os.WriteFile(script, []byte(templateExecutionPTYController), 0600); err != nil {
		t.Fatal(err)
	}
	spec := map[string]any{"cli": []string{self, "-test.run=^TestSwarmTemplateExecuteCLIProcess$", "--", "swarm", "run", "foreground", "--execute"}, "force_error": true}
	data, _ := json.Marshal(spec)
	path := filepath.Join(f.root, "error.json")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, python, script, path)
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	cmd.WaitDelay = 30 * time.Second
	cmd.Env = append(os.Environ(), "S8E_CLI=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatal("INVALID_S8E_ERROR_CONTROLLER", err, string(out))
	}
	var result struct {
		Problem        string   `json:"problem"`
		Waited         bool     `json:"waited"`
		MutationWaited bool     `json:"mutation_waited"`
		ClosedFDs      bool     `json:"closed_fds"`
		CleanupErrors  []string `json:"cleanup_errors"`
		ChildPID       int      `json:"child_pid"`
		Signals        []string `json:"signals"`
	}
	if err = json.Unmarshal(out, &result); err != nil || !strings.Contains(result.Problem, "INJECTED_CONTROLLER_FAILURE") || !result.Waited || !result.MutationWaited || !result.ClosedFDs || len(result.CleanupErrors) != 0 || result.ChildPID <= 0 || agents.ProcLstart(result.ChildPID) != "" || len(result.Signals) == 0 {
		t.Fatal("INVALID_S8E_ERROR_CLEANUP", err, string(out))
	}
	if len(f.witnesses(t)) != 0 {
		t.Fatal("forced predispatch failure launched fake")
	}
	st, err := agents.LoadStore()
	if err != nil || len(st.ListRuns()) != 0 {
		t.Fatal("forced failure wrote queue", err)
	}
	t.Log("forced error actual controller receipt:", string(out))
}

func TestSwarmTemplateExecuteUnknownLoadoutRefused(t *testing.T) {
	f := newTemplateExecutionFixture(t)
	_, _, raw, err := swarmtemplate.Open().LoadReadOnly("foreground", 0)
	if err != nil {
		t.Fatal(err)
	}
	raw = append(raw, []byte("[routing]\nloadout='declared-only'\n")...)
	if _, err = swarmtemplate.Open().Save("foreground", raw); err != nil {
		t.Fatal(err)
	}
	code, out, se := templateCLICommand(t, "run", "foreground", "--execute", "--yes", "--json")
	if code == 0 || out != "" || !strings.Contains(se, "unknown Loadout") || len(f.witnesses(t)) != 0 {
		t.Fatal(code, out, se)
	}
	code, out, se = templateCLICommand(t, "run", "foreground", "--json")
	if code == 0 || out != "" || !strings.Contains(se, "unknown Loadout") {
		t.Fatal("preview must refuse an unknown Loadout too", code, out, se)
	}
}
func TestSwarmTemplateExecuteInheritedDefaultsAtDispatch(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("private Darwin PTY instrument")
	}
	f := newTemplateExecutionFixture(t)
	raw := fmt.Sprintf("name='foreground'\n[caps]\nmax_turns=1\nfanout=1\n[targets]\nprojects=[%q]\n[task]\ntext='default-route-task'\n[routing]\nrole='worker'\n", f.project.Name)
	version, err := swarmtemplate.Open().Save("foreground", []byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	prefs, err := support.LoadPreferences()
	if err != nil {
		t.Fatal(err)
	}
	prefs.Roles = map[string]string{"worker": "claude/before-default@low;account=initial-one"}
	if err = support.SavePreferences(prefs); err != nil {
		t.Fatal(err)
	}
	t.Setenv("S8E_DEFAULTS_MUTATION", "1")
	self, _ := os.Executable()
	python := templateExecutionPython(t)
	script := filepath.Join(f.root, "foreground_controller.py")
	if err = os.WriteFile(script, []byte(templateExecutionPTYController), 0600); err != nil {
		t.Fatal(err)
	}
	spec := map[string]any{"cli": []string{self, "-test.run=^TestSwarmTemplateExecuteCLIProcess$", "--", "swarm", "run", "foreground", "--execute"}, "mutate": []string{self, "-test.run=^TestSwarmTemplateExecuteMutationProcess$"}, "answer": "y"}
	data, _ := json.Marshal(spec)
	path := filepath.Join(f.root, "defaults.json")
	if err = os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, python, script, path)
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	cmd.WaitDelay = 30 * time.Second
	cmd.Env = append(os.Environ(), "S8E_CLI=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatal("INVALID_S8E_DEFAULTS_CONTROLLER", err, string(out))
	}
	var r struct {
		Exit           int      `json:"exit"`
		Problem        string   `json:"problem"`
		Prompt         bool     `json:"prompt"`
		Mutated        bool     `json:"mutated"`
		Waited         bool     `json:"waited"`
		MutationWaited bool     `json:"mutation_waited"`
		ClosedFDs      bool     `json:"closed_fds"`
		CleanupErrors  []string `json:"cleanup_errors"`
		ChildPID       int      `json:"child_pid"`
	}
	if err = json.Unmarshal(out, &r); err != nil || r.Exit != 0 || r.Problem != "" || !r.Prompt || !r.Mutated || !r.Waited || !r.MutationWaited || !r.ClosedFDs || len(r.CleanupErrors) != 0 || agents.ProcLstart(r.ChildPID) != "" {
		t.Fatal("INVALID_S8E_DEFAULTS_DELIVERY", err, string(out))
	}
	rows := f.witnesses(t)
	if len(rows) != 1 {
		t.Fatal("actual inherited route calls", len(rows))
	}
	w := rows[0]
	args := strings.Join(w.Args, "\n")
	if w.Ref == nil || *w.Ref != version.Ref() || w.Home != f.homes["initial-two"] || !strings.Contains(args, "after-default") || !strings.Contains(args, "high") || strings.Contains(args, "before-default") {
		t.Fatal("omitted route defaults were silently frozen or lost", w)
	}
	t.Logf("actual omitted defaults resolved AFTER confirmation to explicit private after-default/high/initial-two; CLI pid%d waited and absent", r.ChildPID)
}

func TestSwarmTemplateExecuteTypedNormalStartupArgs(t *testing.T) {
	for _, tc := range []struct {
		name         string
		args, want   []string
		all, handled bool
	}{
		{"ordinary", []string{"swarm", "run", "n", "--execute", "--yes"}, []string{"swarm", "run", "n", "--execute", "--yes"}, false, true},
		{"separator-data", []string{"swarm", "run", "n", "--execute", "--yes", "--", "--all-workspaces"}, []string{"swarm", "run", "n", "--execute", "--yes", "--", "--all-workspaces"}, false, true},
		{"required-operand", []string{"swarm", "run", "n", "--execute", "--yes", "--param", "--all-workspaces", "--json=true"}, []string{"swarm", "run", "n", "--execute", "--yes", "--param", "--all-workspaces", "--json=true"}, false, true},
		{"global-prefix", []string{"--all-workspaces", "swarm", "run", "n", "--execute"}, []string{"swarm", "run", "n", "--execute"}, true, true},
		{"global-middle", []string{"swarm", "--all-workspaces", "run", "n", "--execute"}, []string{"swarm", "run", "n", "--execute"}, true, true},
		{"opaque-value", []string{"swarm", "run", "n", "--execute", "--param=opaque=--all-workspaces"}, []string{"swarm", "run", "n", "--execute", "--param=opaque=--all-workspaces"}, false, true},
		{"preview", []string{"swarm", "run", "n"}, nil, false, false},
		{"false", []string{"swarm", "run", "n", "--execute=false"}, nil, false, false},
		{"other-command", []string{"other", "run", "n", "--execute"}, nil, false, false},
		{"save", []string{"swarm", "template", "save", "n", "--execute"}, nil, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := append([]string(nil), tc.args...)
			env := os.Environ()
			got, all, handled := swarmForegroundArgs(tc.args)
			if !reflect.DeepEqual(got, tc.want) || all != tc.all || handled != tc.handled {
				t.Fatal(got, all, handled)
			}
			if !reflect.DeepEqual(before, tc.args) || !reflect.DeepEqual(env, os.Environ()) {
				t.Fatal("pure typed selector mutated inputs/environment")
			}
		})
	}
}

func TestSwarmTemplateExecuteExplicitClaudeEffort(t *testing.T) {
	for _, effort := range []string{"unsupported-effort", "high", "default", " high "} {
		t.Run(effort, func(t *testing.T) {
			f := newTemplateExecutionFixture(t)
			_, _, raw, err := swarmtemplate.Open().LoadReadOnly("foreground", 0)
			if err != nil {
				t.Fatal(err)
			}
			agent := "claude"
			if effort == " high " {
				agent = " CLAUDE "
			}
			text := strings.Replace(string(raw), "agent=\"gemini\"", "agent="+fmt.Sprintf("%q", agent), 1)
			text = strings.Replace(text, "account=\"initial-three\"", "account=\"initial-two\"", 1)
			text = strings.Replace(text, "effort=\"\"", "effort="+fmt.Sprintf("%q", effort), 1)
			version, err := swarmtemplate.Open().Save("foreground", []byte(text))
			if err != nil {
				t.Fatal("INVALID_EXPLICIT_EFFORT_FIXTURE", err)
			}
			code, out, se := templateCLICommand(t, "run", "foreground", "--execute", "--yes", "--json")
			rows := f.witnesses(t)
			if effort == "unsupported-effort" {
				if code != 0 && out == "" && len(rows) == 0 {
					st, err := agents.LoadStore()
					if err != nil || len(st.ListRuns()) != 0 {
						t.Fatal("effort refusal wrote queue", err)
					}
					ss, err := swarm.Open().List()
					if err != nil || len(ss) != 0 {
						t.Fatal("effort refusal wrote swarm", err)
					}
					return
				}
				if code != 0 || len(rows) != 3 {
					t.Fatal("INVALID_EFFORT_DELIVERY_CONTROL", code, out, se, len(rows))
				}
				var final *templateExecutionWitness
				for i := range rows {
					if strings.Contains(rows[i].Prompt, f.tasks[2]) {
						final = &rows[i]
					}
				}
				if final == nil || final.Agent != "claude" || final.DeclaredEffort != effort || strings.Contains(strings.Join(final.Args, "\n"), effort) || final.Ref == nil || *final.Ref != version.Ref() {
					t.Fatal("INVALID_ACTUAL_EFFORT_DROPOUT", final)
				}
				t.Fatalf("UNSUPPORTED_CLAUDE_EFFORT_DISCARDED actual_calls=%d requested_queue_effort=%s actual_final_args=%v", len(rows), final.DeclaredEffort, final.Args)
			}
			if code != 0 || len(rows) != 3 {
				t.Fatal("healthy canonical effort refused", code, out, se)
			}
			matched := false
			for _, w := range rows {
				if strings.Contains(w.Prompt, f.tasks[2]) {
					matched = true
					argv := strings.Join(w.Args, "\n")
					delivered := strings.Contains(argv, "--effort\n"+strings.TrimSpace(effort))
					if effort == "default" {
						delivered = !strings.Contains(argv, "--effort\n")
					}
					if w.Agent != "claude" || w.DeclaredEffort != effort || !delivered || w.Ref == nil || *w.Ref != version.Ref() {
						t.Fatal("healthy actual effort not delivered", w)
					}
				}
			}
			if !matched {
				t.Fatal("missing healthy final actual fake")
			}
		})
	}
}
