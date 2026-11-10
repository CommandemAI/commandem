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
	"github.com/CommandemAI/commandem/internal/policy"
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
	// Provider homes are process-wide dispatch inputs. Keep role fixtures
	// independent of whichever named Profile launched the test process.
	t.Setenv("CODEX_HOME", "")
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("GEMINI_CLI_HOME", "")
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
	// Run verbs pin the process-global policy; production exits afterwards.
	t.Cleanup(policy.UnpinGlobal)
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
	code, out, diag := roleVerb(t, "conduct", "refactor the concurrency architecture", "--projects", "role-fixture", "--force", "--json")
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
	plan := func(ctx context.Context, dir, task, model, effort string, mem int) (string, float64, error) {
		called = true
		if !agents.WriteConfinementRequested(ctx) {
			t.Fatal("Claude planning was not handed the turn-scoped write boundary")
		}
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
	explicit := runnerRole(registry.ProjectConfig{}, &agents.AgentRun{
		Role: string(roles.Worker), Agent: "codex", Model: "gpt-route", Effort: "xhigh",
	}, true)
	if explicit.Agent != "codex" || explicit.Model != "gpt-route" || explicit.Effort != "xhigh" {
		t.Fatalf("runner changed reviewed route: %+v", explicit)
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

func TestRoleRuntimeDemotes(t *testing.T) {
	dir := roleFixture(t, "[roles.tasks]\nimplement = \"super\"\n")
	cfg := registry.ProjectConfig{Name: "role-fixture", WorkingDir: dir}
	diag, err := os.CreateTemp(t.TempDir(), "diagnostic")
	if err != nil {
		t.Fatal(err)
	}
	defer diag.Close()
	old := os.Stderr
	os.Stderr = diag
	defer func() { os.Stderr = old }()
	row := resolveTaskRunRole(cfg, "implement", "fix the typo in README", "", "", "")
	if row.Role != roles.Trivial || row.Effort != "low" {
		t.Fatal(row)
	}
	b, _ := os.ReadFile(diag.Name())
	if !strings.Contains(string(b), "role super demoted to trivial (trivial:") || !strings.Contains(string(b), "pass --role super to insist") {
		t.Fatal(string(b))
	}
	for _, flags := range [][3]string{{"codex", "", ""}, {"", "opus", ""}, {"", "", "super"}} {
		r := resolveTaskRunRole(cfg, "implement", "fix the typo in README", flags[0], flags[1], flags[2])
		if r.Role != roles.Super {
			t.Fatal(r)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, registry.ManifestName), []byte("name = \"role-fixture\"\n[roles]\nsuper_floor = \"off\"\n[roles.tasks]\nimplement = \"super\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if r := resolveTaskRunRole(cfg, "implement", "fix the typo in README", "", "", ""); r.Role != roles.Super {
		t.Fatal(r)
	}
}

func TestConductSkipsDecomposeForSimpleGoal(t *testing.T) {
	roleFixture(t, "")
	old := routeRoleProvider
	defer func() { routeRoleProvider = old }()
	routeRoleProvider = func(roleRow) (llm.Provider, error) { t.Fatal("simple goal called decomposer"); return nil, nil }
	code, out, diag := roleVerb(t, "conduct", "add a label", "--projects", "role-fixture", "--force", "--json")
	if code != 0 || !strings.Contains(diag, "skips decomposition") {
		t.Fatalf("%d %s %s", code, out, diag)
	}
	var payload struct {
		Plan []struct{ Project, Task, Role string }
	}
	if err := json.Unmarshal([]byte(out), &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Plan) != 1 || payload.Plan[0].Role != "worker" || payload.Plan[0].Task != "add a label" {
		t.Fatal(out)
	}
}

func TestRoleSuperFloorRoundTrip(t *testing.T) {
	roleFixture(t, "")
	if code, _, _ := roleVerb(t, "prefs", "--set", "roles.super_floor", "easy"); code == 0 {
		t.Fatal("invalid floor accepted")
	}
	for _, args := range [][]string{
		{"prefs", "--set", "roles.super_floor", "moderate"},
		{"prefs", "--set", "roles.super_floor", "off", "role-fixture"},
	} {
		if code, out, diag := roleVerb(t, args...); code != 0 {
			t.Fatalf("%d %s %s", code, out, diag)
		}
	}
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"roles", "--json"}, `"super_floor": "moderate"`},
		{[]string{"roles", "--json", "role-fixture"}, `"super_floor": "off"`},
	} {
		code, out, diag := roleVerb(t, tc.args...)
		if code != 0 || !strings.Contains(out, tc.want) {
			t.Fatalf("%d %s %s", code, out, diag)
		}
	}
}

func TestRoleDemotionModeRoundTrip(t *testing.T) {
	roleFixture(t, "")
	// Defaults before anything is set.
	if code, out, diag := roleVerb(t, "roles", "--json"); code != 0 ||
		!strings.Contains(out, `"demotion_mode": "auto"`) ||
		!strings.Contains(out, `"demotion_countdown_seconds": 8`) {
		t.Fatalf("%d %s %s", code, out, diag)
	}
	for _, args := range [][]string{
		{"prefs", "--set", "roles.demotion_mode", "sometimes"},
		{"prefs", "--set", "roles.demotion_countdown_seconds", "2"},
		{"prefs", "--set", "roles.demotion_countdown_seconds", "31"},
		{"prefs", "--set", "roles.demotion_countdown_seconds", "abc"},
	} {
		if code, _, _ := roleVerb(t, args...); code == 0 {
			t.Fatalf("invalid value accepted: %v", args)
		}
	}
	for _, args := range [][]string{
		{"prefs", "--set", "roles.demotion_mode", "ask"},
		{"prefs", "--set", "roles.demotion_countdown_seconds", "15"},
	} {
		if code, out, diag := roleVerb(t, args...); code != 0 {
			t.Fatalf("%d %s %s", code, out, diag)
		}
	}
	code, out, diag := roleVerb(t, "roles", "--json")
	if code != 0 || !strings.Contains(out, `"demotion_mode": "ask"`) ||
		!strings.Contains(out, `"demotion_countdown_seconds": 15`) {
		t.Fatalf("%d %s %s", code, out, diag)
	}
	// Underscore-key alias behaves identically.
	if code, out, diag := roleVerb(t, "prefs", "--set", "roles_demotion_mode", "never"); code != 0 {
		t.Fatalf("%d %s %s", code, out, diag)
	}
	if code, out, diag := roleVerb(t, "prefs", "roles_demotion_mode"); code != 0 || strings.TrimSpace(out) != "never" {
		t.Fatalf("%d %s %s", code, out, diag)
	}
}

func TestRoleDemotionModeClear(t *testing.T) {
	roleFixture(t, "")
	for _, args := range [][]string{
		{"prefs", "--set", "roles.demotion_mode", "never"},
		{"prefs", "--set", "roles.demotion_countdown_seconds", "20"},
	} {
		if code, out, diag := roleVerb(t, args...); code != 0 {
			t.Fatal(code, out, diag)
		}
	}
	for _, key := range []string{"roles.demotion_mode", "roles.demotion_countdown_seconds"} {
		if code, out, diag := roleVerb(t, "prefs", "--clear", key); code != 0 {
			t.Fatal(code, out, diag)
		}
	}
	code, out, diag := roleVerb(t, "roles", "--json")
	if code != 0 || !strings.Contains(out, `"demotion_mode": "auto"`) ||
		!strings.Contains(out, `"demotion_countdown_seconds": 8`) {
		t.Fatal(code, out, diag)
	}
}

func TestRoleSuperFloorClear(t *testing.T) {
	roleFixture(t, "")
	for _, key := range []string{"roles.super_floor", "roles_super_floor"} {
		if code, out, diag := roleVerb(t, "prefs", "--set", key, "off"); code != 0 {
			t.Fatal(code, out, diag)
		}
		if code, out, diag := roleVerb(t, "prefs", "--clear", key); code != 0 {
			t.Fatal(code, out, diag)
		}
		code, out, diag := roleVerb(t, "roles", "--json")
		if code != 0 || !strings.Contains(out, `"super_floor": "hard"`) {
			t.Fatal(code, out, diag)
		}
	}
}

func TestReviewRoleChangedLineBoundary(t *testing.T) {
	roleFixture(t, "")
	cfg := registry.ProjectConfig{}
	small := "--- a/f\n+++ b/f\n@@ -1 +1 @@\n-old\n+new\n"
	if got := reviewRole(cfg, small, ""); got.Role == roles.Super {
		t.Fatal("tiny diff retained super", got)
	}
	if got := reviewRole(cfg, small, "super"); got.Role != roles.Super {
		t.Fatal("explicit role demoted", got)
	}
	if got := reviewRole(cfg, "--- a/f\n+++ b/f\n"+strings.Repeat("+line\n", 20), ""); got.Role != roles.Super {
		t.Fatal("20-line diff demoted", got)
	}
	if got := reviewRole(cfg, "context only", ""); got.Role != roles.Super {
		t.Fatal("unknown patch shape demoted", got)
	}
}

func TestRoleRuntimeTrivialToolFallback(t *testing.T) {
	row := executionRole(roleRow{Role: roles.Trivial, Agent: "apple", Effort: "low", Source: "default"})
	if row.Role != roles.Trivial || row.Agent != "claude" || row.Model != "haiku" || row.Effort != "low" {
		t.Fatal(row)
	}
	explicit := roleRow{Role: roles.Trivial, Agent: "codex", Model: "custom", Effort: "high"}
	if got := executionRole(explicit); got != explicit {
		t.Fatalf("explicit binding changed: %+v", got)
	}
}

func TestRunnerEscalatesPlanOnce(t *testing.T) {
	roleFixture(t, "[roles]\nworker = \"claude/sonnet@high\"\nsuper = \"claude/opus@medium\"\n")
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	run := &agents.AgentRun{RunID: "escalate-plan", Project: "role-fixture", Task: "plan the change", Role: "worker", Phase: agents.Planning}
	if err := store.PutRun(run); err != nil {
		t.Fatal(err)
	}
	var models []string
	plan := func(_ context.Context, dir, task, model, effort string, mem int) (string, float64, error) {
		models = append(models, model)
		switch len(models) {
		case 1:
			if effort != "high" {
				t.Fatal(effort)
			}
			return "ESCALATE: choose a boundary", 0, nil
		case 2:
			if model != "opus" || effort != "medium" || !strings.Contains(task, "choose a boundary") {
				t.Fatal(model, effort, task)
			}
			return "use the existing interface", 0, nil
		case 3:
			if !strings.Contains(task, "use the existing interface") {
				t.Fatal(task)
			}
			return "bounded worker plan", 0, nil
		default:
			t.Fatal("repeated escalation")
			return "", 0, nil
		}
	}
	execute := func(context.Context, string, string, string, string, string, int) (string, string, float64, error) {
		t.Fatal("plan-only run executed")
		return "", "", 0, nil
	}
	if !runnerExecuteClaimedWithTurns(context.Background(), store, run, func(string, ...any) {}, false, false, "", plan, execute) {
		t.Fatal("runner did not account for plan")
	}
	if strings.Join(models, ",") != "sonnet,opus,sonnet" || run.Phase != agents.AwaitingApproval {
		t.Fatal(models, run.Phase)
	}
	_, escalations := agents.RoleRoutingCounts(time.Now(), "role-fixture")
	if escalations != 1 {
		t.Fatal(escalations)
	}
}
