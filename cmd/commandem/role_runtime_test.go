package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/llm"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roles"
)

func roleFixture(t *testing.T, roleConfig string) string {
	t.Helper()
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_WORKSPACE", "")
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_PLUGIN", "")
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, registry.ManifestName), []byte("name = \"role-fixture\"\n"+roleConfig), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: "role-fixture", WorkingDir: dir}); err != nil {
		t.Fatal(err)
	}
	return dir
}
func roleVerb(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	out, err := os.CreateTemp(t.TempDir(), "stdout")
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	diag, err := os.CreateTemp(t.TempDir(), "stderr")
	if err != nil {
		t.Fatal(err)
	}
	defer diag.Close()
	oldOut, oldErr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = out, diag
	defer func() { os.Stdout, os.Stderr = oldOut, oldErr }()
	root := newRootCmd()
	root.SetArgs(args)
	runErr := root.Execute()
	code := 0
	var ee *exitErr
	if errors.As(runErr, &ee) {
		code = ee.code
	} else if runErr != nil {
		code = 1
	}
	ob, _ := os.ReadFile(out.Name())
	eb, _ := os.ReadFile(diag.Name())
	return code, string(ob), string(eb)
}

type roleQuerier struct {
	t     *testing.T
	calls *int
}

func (q roleQuerier) Name() string                  { return "fixture" }
func (q roleQuerier) Available() bool               { return true }
func (q roleQuerier) CostPerMillionTokens() float64 { return 0 }
func (q roleQuerier) Query(prompt string, maxTokens int) (string, error) {
	*q.calls++
	if !strings.Contains(prompt, "role-fixture") {
		q.t.Fatal("decompose lacks target")
	}
	return `[{"project":"role-fixture","task":"implement bounded change"}]`, nil
}
func TestConductDryRunNamesRoles(t *testing.T) {
	roleFixture(t, "[roles]\nsuper = \"claude/opus\"\nworker = \"codex/gpt-worker\"\n")
	calls := 0
	old := routeRoleProvider
	defer func() { routeRoleProvider = old }()
	routeRoleProvider = func(r roleRow) (llm.Provider, error) {
		if r.Role != roles.Super || r.Agent != "claude" || r.Model != "opus" || r.Source != "manifest" {
			t.Fatalf("decompose binding: %+v", r)
		}
		return roleQuerier{t, &calls}, nil
	}
	code, out, diag := roleVerb(t, "conduct", "implement bounded change", "--projects", "role-fixture", "--force", "--json")
	if code != 0 {
		t.Fatalf("exit %d: %s %s", code, out, diag)
	}
	var payload struct {
		Plan      []struct{ Project, Task, Role, Agent, Model string }
		Decompose roleRow
		DryRun    bool `json:"dry_run"`
	}
	if err := json.Unmarshal([]byte(out), &payload); err != nil {
		t.Fatal(err, out)
	}
	if calls != 1 || !payload.DryRun || len(payload.Plan) != 1 {
		t.Fatalf("payload=%+v calls=%d", payload, calls)
	}
	p := payload.Plan[0]
	if p.Role != "worker" || p.Agent != "codex" || p.Model != "gpt-worker" || payload.Decompose.Role != roles.Super {
		t.Fatal(payload)
	}
	if !strings.Contains(diag, "commandem: role super -> claude/opus (manifest)") {
		t.Fatal(diag)
	}
}
func TestRunnerResolvesPlanOnlyToResearch(t *testing.T) {
	roleFixture(t, "[roles]\nresearch = \"claude/research-model\"\n")
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	run := &agents.AgentRun{RunID: "plan-role", Project: "role-fixture", Task: "inspect", Phase: agents.Planning}
	called := false
	plan := func(_ context.Context, dir, task, model, effort string, mem int) (string, float64, error) {
		called = true
		if model != "research-model" {
			t.Fatal(model)
		}
		return "a plan", 0, nil
	}
	execute := func(context.Context, string, string, string, string, string, int) (string, string, float64, error) {
		t.Fatal("plan-only executed")
		return "", "", 0, nil
	}
	if !runnerExecuteClaimedWithTurns(context.Background(), store, run, t.Logf, false, false, "", plan, execute) {
		t.Fatal("not accounted")
	}
	if !called || run.Role != "research" || run.Agent != "claude" || run.Phase != agents.AwaitingApproval {
		t.Fatalf("%+v", run)
	}
}
func TestAutopilotDefaultsToWorkerRole(t *testing.T) {
	dir := roleFixture(t, "")
	// Process identity is a fixture, not an OS probe: this test exercises role
	// routing and the real Claude subprocess/receipt path, not ps integration.
	binDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(binDir, "ps"), []byte("#!/bin/sh\nprintf 'fixture-process-start\\n'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("COMMANDEM_EGRESS_SANDBOX", "")
	t.Setenv("COMMANDEM_SANDBOX_WRITABLE", "")
	t.Setenv("COMMANDEM_AGENT_MEM_MB", "0")
	argsPath := filepath.Join(dir, "agent-args")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > '" + argsPath + "'\nprintf '%s\\n' '{\"type\":\"result\",\"subtype\":\"success\",\"result\":\"AUTOPILOT_DONE\",\"session_id\":\"role-session\",\"total_cost_usd\":0.125}'\n"
	bin := filepath.Join(binDir, "claude-fixture")
	if err := os.WriteFile(bin, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CLAUDE_BIN", bin)
	code, out, diag := roleVerb(t, "autopilot", "role-fixture", "inspect only", "--yes", "--force", "--seed=false", "--max-turns", "1")
	if code != 0 {
		t.Fatalf("exit %d: %s %s", code, out, diag)
	}
	if !strings.Contains(diag, "commandem: role worker -> claude/sonnet (default)") {
		t.Fatal(diag)
	}
	argv, err := os.ReadFile(argsPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(argv), "--model\nsonnet\n") {
		t.Fatalf("model not sent to Claude: %s", argv)
	}
	rs, err := agents.RecentReceipts(0)
	if err != nil {
		t.Fatal(err)
	}
	if len(rs) != 1 || rs[0].Role != "worker" || rs[0].Model != "sonnet" || rs[0].Reason != "sentinel" {
		t.Fatalf("%+v", rs)
	}
}
func TestUsageFleetByRole(t *testing.T) {
	now := time.Date(2026, 9, 18, 12, 0, 0, 0, time.UTC)
	rs := []agents.Receipt{
		{Role: "worker", CostUSD: 2, FinishedAt: now}, {Role: "worker", CostUSD: 3, FinishedAt: now.Add(-time.Hour)},
		{Role: "super", CostUSD: 7, FinishedAt: now.AddDate(0, 0, -7)}, {Role: "research", FinishedAt: now},
		{Role: "worker", CostUSD: 99, FinishedAt: now.AddDate(0, 0, -8)}, {Role: "super", CostUSD: 99, FinishedAt: now.Add(time.Second)},
		{CostUSD: 99, FinishedAt: now},
	}
	rows := foldRoleSpend(rs, now)
	if len(rows) != 3 || rows[0].Role != "research" || rows[0].CostUSD != 0 || rows[1].Role != "super" || rows[1].CostUSD != 7 || rows[2].Role != "worker" || rows[2].CostUSD != 5 {
		t.Fatalf("%+v", rows)
	}
	b, err := json.Marshal(fleetUsageReport{SchemaVersion: 1, Rows: []fleetUsageRow{}, ByRole: rows})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"by_role":[`) {
		t.Fatal(string(b))
	}
}
func TestRoleExplicitOverridesAndWorkerGate(t *testing.T) {
	roleFixture(t, "")
	cfg := registry.ProjectConfig{Roles: map[string]string{"worker": "codex/gpt-worker"}}
	for _, tc := range []struct{ agent, model, wantAgent, wantModel string }{
		{"", "", "codex", "gpt-worker"}, {"", "custom", "codex", "custom"}, {"claude", "", "claude", ""}, {"claude", "opus", "claude", "opus"},
	} {
		r := resolveRunRole(cfg, roles.Worker, tc.agent, tc.model)
		if r.Agent != tc.wantAgent || r.Model != tc.wantModel {
			t.Fatalf("%+v: %+v", tc, r)
		}
	}
	_, err := runAcrossProjects(context.Background(), []projectAssignment{{proj: cfg, task: "inspect"}}, acrossRunOpts{})
	if err == nil || !strings.Contains(err.Error(), "--verify is required") {
		t.Fatalf("ungated worker accepted: %v", err)
	}
}

func TestRoleQueueFlags(t *testing.T) {
	for _, tc := range []struct {
		verb, want string
		extra      []string
	}{
		{"enqueue", "worker", []string{"--force"}}, {"enqueue", "super", []string{"--force", "--role", "super"}},
		{"assist", "research", nil}, {"assist", "worker", []string{"--role", "worker"}},
		{"handoff", "worker", nil}, {"handoff", "research", []string{"--role", "research"}},
	} {
		t.Run(tc.verb+tc.want, func(t *testing.T) {
			roleFixture(t, "")
			args := append([]string{tc.verb, "role-fixture", "inspect only"}, tc.extra...)
			code, out, diag := roleVerb(t, args...)
			if code != 0 {
				t.Fatalf("%d %s %s", code, out, diag)
			}
			store, err := agents.LoadStore()
			if err != nil {
				t.Fatal(err)
			}
			runs := store.ListRuns()
			if len(runs) != 1 || runs[0].Role != tc.want {
				t.Fatalf("%+v", runs)
			}
		})
	}
}

func TestRoleHelpContracts(t *testing.T) {
	for _, verb := range []string{"ask", "enqueue", "autopilot"} {
		t.Run(verb, func(t *testing.T) {
			code, out := execVerb(t, verb, "--help")
			if code != 0 {
				t.Fatal(code, out)
			}
			path := filepath.Join("testdata", "golden", "help_"+verb+".txt")
			if os.Getenv("COMMANDEM_UPDATE_GOLDEN") == "1" {
				if err := os.WriteFile(path, []byte(out), 0644); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if out != string(want) {
				t.Fatalf("%s help contract changed", verb)
			}
		})
	}
}

func TestResolveRunRoleExplicitSource(t *testing.T) {
	roleFixture(t, "")
	for _, cfg := range []registry.ProjectConfig{{}, {Roles: map[string]string{"worker": "claude/sonnet"}}} {
		source := "default"
		if cfg.Roles != nil {
			source = "manifest"
		}
		for _, tc := range []struct{ agent, model, source string }{
			{"", "custom", "explicit"}, {"claude", "", "explicit"}, {"", "", source},
		} {
			if got := resolveRunRole(cfg, roles.Worker, tc.agent, tc.model); got.Source != tc.source {
				t.Fatalf("%+v: %+v", tc, got)
			}
		}
	}
	if code, out := execVerb(t, "roles", "set", "worker", "claude/sonnet"); code != 0 {
		t.Fatal(code, out)
	}
	if got := resolveRunRole(registry.ProjectConfig{}, roles.Worker, "", ""); got.Source != "global" {
		t.Fatal(got)
	}
}

func TestRunnerRoleUsesTaskPreferences(t *testing.T) {
	roleFixture(t, "")
	for _, args := range [][]string{{"roles", "set-task", "implement", "research"}, {"roles", "set-task", "research", "super"}} {
		if code, out := execVerb(t, args...); code != 0 {
			t.Fatal(code, out)
		}
	}
	for _, tc := range []struct {
		auto  bool
		want  roles.Role
		model string
	}{{true, roles.Research, "haiku"}, {false, roles.Super, "opus"}} {
		got := runnerRole(registry.ProjectConfig{}, &agents.AgentRun{}, tc.auto)
		if got.Role != tc.want || got.Model != tc.model {
			t.Fatalf("auto=%t: %+v", tc.auto, got)
		}
	}
}

func TestDiscloseRoleLabelsTurns(t *testing.T) {
	roleFixture(t, "")
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	diag, err := os.CreateTemp(t.TempDir(), "stderr")
	if err != nil {
		t.Fatal(err)
	}
	defer diag.Close()
	old := os.Stderr
	os.Stderr = diag
	defer func() { os.Stderr = old }()
	run := &agents.AgentRun{RunID: "disclosure", Project: "role-fixture", Task: "inspect", Phase: agents.Planning}
	plans, executions := 0, 0
	plan := func(context.Context, string, string, string, string, int) (string, float64, error) {
		plans++
		return "fixture plan", 0, nil
	}
	execute := func(context.Context, string, string, string, string, string, int) (string, string, float64, error) {
		executions++
		return "fixture result", "", 0, nil
	}
	if !runnerExecuteClaimedWithTurns(context.Background(), store, run, t.Logf, true, false, "", plan, execute) {
		t.Fatal("not accounted")
	}
	if plans != 1 || executions != 1 {
		t.Fatalf("turns: plan=%d execute=%d", plans, executions)
	}
	raw, err := os.ReadFile(diag.Name())
	if err != nil {
		t.Fatal(err)
	}
	for _, label := range []string{" (plan)\n", " (execute)\n"} {
		if strings.Count(string(raw), label) != 1 {
			t.Fatalf("expected one %q: %s", label, raw)
		}
	}
	if strings.Count(string(raw), "commandem: role ") != 2 {
		t.Fatalf("unexpected disclosure count: %s", raw)
	}
}
