package e2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/sandbox"
)

// engineSeamEnv puts recording fake engine CLIs first on PATH. Every refusal
// test asserts the fake was never run and no run record was written.
func engineSeamEnv(t *testing.T, c *cli, names ...string) (env []string, invoked func() bool) {
	t.Helper()
	bin := filepath.Join(c.home, "fakebin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(c.home, "engine-invoked")
	for _, n := range names {
		script := "#!/bin/sh\necho \"" + n + " $*\" >> '" + log + "'\nexit 1\n"
		if err := os.WriteFile(filepath.Join(bin, n), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	env = []string{"PATH=" + bin + string(os.PathListSeparator) + os.Getenv("PATH")}
	return env, func() bool { _, err := os.Stat(log); return err == nil }
}

// noRunRecords asserts the refusal happened before any AgentRun was written.
func noRunRecords(t *testing.T, c *cli) {
	t.Helper()
	b, err := os.ReadFile(supportPath(c.home, "agents.json"))
	if err != nil {
		return // never created: nothing was recorded
	}
	if strings.Contains(string(b), `"run_id"`) {
		t.Errorf("a run record exists after a refusal:\n%s", b)
	}
}

func TestToollessLocalRefusedOnEveryFanoutSeam(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("alpha")
	c.gitRepo("beta")
	env, invoked := engineSeamEnv(t, c, "codex")
	const want = "offer the model no tools"
	cases := map[string][]string{
		"orchestrate": {"orchestrate", "alpha", "--task", "one", "--task", "two", "--agent", "local", "--verify", "true", "--execute", "--yes"},
		"conduct":     {"conduct", "improve", "--all", "--assign", "alpha=do one", "--assign", "beta=do two", "--agent", "local", "--verify", "true", "--execute", "--yes"},
	}
	for name, args := range cases {
		out, se, code := c.runEnv(env, args...)
		if code == 0 || !strings.Contains(se, want) {
			t.Errorf("%s: code %d, stderr %q, stdout %q; want a non-zero exit naming %q", name, code, se, out, want)
		}
	}
	if invoked() {
		t.Error("an engine binary was run")
	}
	noRunRecords(t, c)
}

// The owner confirms a fan-out by reading its prompt, so the prompt must name
// the mechanism that really confines the resolved engine, not the Claude
// deny-list floor.
func TestFanoutConfirmationNamesTheEnginesRealMechanism(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("alpha")
	env, invoked := engineSeamEnv(t, c, "codex")
	// No --yes and no stdin: the prompt prints, then the run aborts. Nothing spawns.
	out, se, code := c.runEnv(env, "orchestrate", "alpha", "--task", "one", "--task", "two",
		"--agent", "codex", "--verify", "true", "--execute")
	if code != 0 {
		t.Fatalf("code %d stderr %q out %q", code, se, out)
	}
	if strings.Contains(out, "denylist floor") || strings.Contains(out, "claude agents") {
		t.Errorf("codex confirmation claims the claude floor:\n%s", out)
	}
	if !strings.Contains(out, "native sandbox") {
		t.Errorf("codex confirmation does not name its native sandbox:\n%s", out)
	}
	// Claude keeps its original wording.
	out, _, _ = c.runEnv(env, "orchestrate", "alpha", "--task", "one", "--task", "two", "--agent", "claude", "--execute")
	if !strings.Contains(out, "denylist floor") {
		t.Errorf("claude confirmation lost its floor wording:\n%s", out)
	}
	if invoked() {
		t.Error("an engine binary was run")
	}
}

// D4: a non-Claude operation lane whose Mission has no gate is refused at
// `op start`, before the operation is authorized or anything dispatches. This
// already held (opPrepareAuthorizationRoutes, reviewed_gate_required); the test
// pins it, since the design review believed the refusal only came at dispatch.
func TestOpStartRefusesNonClaudeLaneWithNoMissionGate(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	repo := filepath.Join(c.home, "Code", "op-d4")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	writeF(t, filepath.Join(repo, "commandem.toml"),
		"name = \"op-d4\"\n\n[op]\nmissions = [\"m-0000000d\"]\n\n"+
			"[[mission]]\nid = \"m-0000000d\"\ntitle = \"Ungated work\"\nstatus = \"now\"\n")
	writeF(t, filepath.Join(repo, "README.md"), "scratch\n")
	for _, a := range [][]string{
		{"init", "-q", "-b", "main"}, {"config", "user.email", "t@e.com"}, {"config", "user.name", "t"},
		{"add", "-A"}, {"commit", "-q", "-m", "init"},
	} {
		if out, err := exec.Command("git", append([]string{"-C", repo}, a...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", a, err, out)
		}
	}
	if _, se, code := c.run("add", repo); code != 0 {
		t.Fatalf("add: %d %s", code, se)
	}
	if _, se, code := c.run("roles", "set", "worker", "codex/gpt-5"); code != 0 {
		t.Fatalf("roles set: %d %s", code, se)
	}
	env, invoked := engineSeamEnv(t, c, "codex")
	env = append(env, "CLAUDE_CONFIG_DIR="+opE2EPrivateRouteCatalog(t, c))
	planOut, planErr, code := c.runEnv(env, "op", "plan", "--stage", "--json")
	if code != 0 {
		t.Fatalf("op plan --stage: %d %s %s", code, planOut, planErr)
	}
	var plan struct {
		Plan struct {
			Operation struct {
				ID string `json:"id"`
			} `json:"operation"`
		} `json:"plan"`
	}
	if err := json.Unmarshal([]byte(planOut), &plan); err != nil || plan.Plan.Operation.ID == "" {
		t.Fatalf("decode plan: %v\n%s", err, planOut)
	}
	out, se, code := c.runEnv(env, "op", "start", plan.Plan.Operation.ID, "--yes")
	if code == 0 || !strings.Contains(out+se, "reviewed_gate_required") {
		t.Fatalf("op start codex lane without a gate: code %d out %q stderr %q; want the existing reviewed_gate_required refusal", code, out, se)
	}
	statusOut, _, _ := c.runEnv(env, "op", "status", plan.Plan.Operation.ID, "--json")
	if !strings.Contains(statusOut, `"draft"`) {
		t.Errorf("a refused start must leave the operation a draft:\n%s", statusOut)
	}
	if invoked() {
		t.Error("an engine binary was run")
	}
	noRunRecords(t, c)
}

// D1: an explicit dollar cap on an engine that reports no cost is refused,
// never accepted and left inert. The control (no cap) reaches the prompt.
func TestDollarCapRefusedForCostlessEngine(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("alpha")
	c.gitRepo("beta")
	env, invoked := engineSeamEnv(t, c, "codex")
	out, se, code := c.runEnv(env, "orchestrate", "alpha", "--task", "one", "--task", "two", "--agent", "codex",
		"--verify", "true", "--max-budget-usd", "3", "--execute", "--yes")
	if code == 0 || !strings.Contains(se, "--max-turns") || !strings.Contains(se, "does not report what it spends") {
		t.Errorf("orchestrate: code %d stderr %q out %q; want a refusal pointing at --max-turns", code, se, out)
	}
	_, se, code = c.runEnv(env, "conduct", "improve", "--all", "--assign", "alpha=one", "--assign", "beta=two",
		"--agent", "codex", "--verify", "true", "--max-budget-usd", "3", "--execute", "--yes")
	if code == 0 || !strings.Contains(se, "does not report what it spends") {
		t.Errorf("conduct: code %d stderr %q; want the dollar-cap refusal", code, se)
	}
	// Control: the same roster without a cap is admitted (it stops at the prompt).
	out, se, code = c.runEnv(env, "orchestrate", "alpha", "--task", "one", "--task", "two", "--agent", "codex",
		"--verify", "true", "--execute")
	if code != 0 || !strings.Contains(out, "Proceed?") {
		t.Errorf("control without a cap was not admitted: code %d stderr %q out %q", code, se, out)
	}
	// Claude reports cost, so its cap stays valid.
	out, _, code = c.runEnv(env, "orchestrate", "alpha", "--task", "one", "--task", "two", "--agent", "claude",
		"--max-budget-usd", "3", "--execute")
	if code != 0 || !strings.Contains(out, "Proceed?") {
		t.Errorf("claude with a cap was refused: code %d out %q", code, out)
	}
	if invoked() {
		t.Error("an engine binary was run")
	}
	noRunRecords(t, c)
}

// Goose has no write wall. Antigravity is only refused where the worker
// cannot be confined by seatbelt.
func TestUnverifiedSandboxEnginesRefusedInFanouts(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("alpha")
	c.gitRepo("beta")
	env, invoked := engineSeamEnv(t, c, "goose", "agy", "antigravity")
	engines := []string{"goose"}
	if !sandbox.Available() {
		engines = append(engines, "antigravity")
	}
	for _, engine := range engines {
		_, se, code := c.runEnv(env, "orchestrate", "alpha", "--task", "one", "--task", "two", "--agent", engine,
			"--verify", "true", "--execute", "--yes")
		if code == 0 || !strings.Contains(se, "is refused in fan-out runs") {
			t.Errorf("orchestrate %s: code %d stderr %q", engine, code, se)
		}
		_, se, code = c.runEnv(env, "conduct", "improve", "--all", "--assign", "alpha=one", "--assign", "beta=two",
			"--agent", engine, "--verify", "true", "--execute", "--yes")
		if code == 0 || !strings.Contains(se, "is refused in fan-out runs") {
			t.Errorf("conduct %s: code %d stderr %q", engine, code, se)
		}
	}
	if invoked() {
		t.Error("an engine binary was run")
	}
	noRunRecords(t, c)
}

func TestAntigravityFanoutDisclosesSeatbeltBeforeConfirmation(t *testing.T) {
	t.Parallel()
	if !sandbox.Available() {
		t.Skip("seatbelt unavailable; covered by fan-out refusal")
	}
	c := newCLI(t)
	c.gitRepo("alpha")
	c.gitRepo("beta")
	env, invoked := seatbeltAntigravityFake(t, c)
	cases := [][]string{
		{"orchestrate", "alpha", "--task", "one", "--task", "two"},
		{"conduct", "improve", "--all", "--assign", "alpha=one", "--assign", "beta=two"},
	}
	for _, args := range cases {
		// No --yes or stdin. The confirmation explains the planned posture,
		// then the candidate run is canceled.
		out, stderr, code := c.runEnv(env, append(args, "--agent", "antigravity", "--verify", "true", "--execute")...)
		if code != 0 || !strings.Contains(out+stderr, "macOS seatbelt") ||
			!strings.Contains(out+stderr, "Network egress is not confined") {
			t.Errorf("%s: code %d, out %q, stderr %q", args[0], code, out, stderr)
		}
	}
	if invoked() {
		t.Error("a provider ran before confirmation")
	}
	noRunRecords(t, c)
}

// D1 and D2 on a swarm template, through the real binary.
func TestSwarmTemplateRefusesCostlessCapAndUnverifiedEngine(t *testing.T) {
	t.Parallel()
	c, env, state, marker := swarmTemplateE2EFixture(t)
	for name, tc := range map[string]struct{ routing, want string }{
		"goose": {"agent='goose'", "is refused in fan-out runs"},
		"codex": {"agent='codex'", "does not report what it spends"},
	} {
		raw := "name='" + name + "'\n[caps]\nmax_turns=1\nfanout=1\nmax_budget_usd=1\n[targets]\nprojects=['Fixture']\n[task]\ntext='do it'\n[routing]\n" + tc.routing + "\nrole='worker'\n"
		src := filepath.Join(c.home, name+".toml")
		writeF(t, src, raw)
		if _, se, code := c.runEnv(env, "swarm", "template", "save", name, "--file", src, "--json"); code != 0 {
			t.Fatalf("save %s: %d %s", name, code, se)
		}
		out, se, code := c.runEnv(env, "swarm", "run", name, "--execute", "--yes", "--json")
		if code == 0 || !strings.Contains(out+se, tc.want) {
			t.Errorf("%s: code %d out %q stderr %q; want %q", name, code, out, se, tc.want)
		}
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("a provider or check was run")
	}
	if entries, _ := os.ReadDir(filepath.Join(state, "swarms")); len(entries) != 0 {
		t.Errorf("a refusal left swarm records: %v", entries)
	}
}

// D3: a human `approve --run` does not waive the verify gate for a non-Claude
// engine, and the refusal leaves no worktree and spawns nothing.
func TestApproveDoesNotWaiveTheVerifyGateForCodex(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	repo := c.gitRepo("alpha")
	env, invoked := engineSeamEnv(t, c, "codex")
	writeF(t, supportPath(c.home, "agents.json"), `{"schema_version":2,"runs":[{"run_id":"run-d3","project":"alpha","task":"t","phase":"awaiting-approval","agent":"codex","mode":"acceptEdits","plan":"p"}]}`)
	_, se, code := c.runEnv(env, "approve", "--run", "run-d3")
	if code == 0 || !strings.Contains(se, "--verify is required") {
		t.Fatalf("approve codex run with no gate: code %d stderr %q; want the verify-gate refusal", code, se)
	}
	out, err := exec.Command("git", "-C", repo, "worktree", "list").Output()
	if err != nil || strings.Count(strings.TrimSpace(string(out)), "\n") != 0 {
		t.Errorf("approve left a worktree: %s %v", out, err)
	}
	if invoked() {
		t.Error("codex was run")
	}
}

// Enqueue refuses engines the runner cannot use before creating a run record.
func TestEnqueueRefusesEnginesTheRunnerAlwaysRefuses(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("alpha")
	env, invoked := engineSeamEnv(t, c, "goose", "agy", "antigravity", "codex")
	cases := map[string]string{
		"goose": "no sandbox",
		"local": "offer the model no tools",
	}
	if !sandbox.Available() {
		cases["antigravity"] = "require macOS seatbelt"
	}
	for agent, want := range cases {
		_, se, code := c.runEnv(env, "enqueue", "alpha", "--agent", agent, "do the thing")
		if code == 0 || !strings.Contains(se, want) {
			t.Errorf("%s: code %d stderr %q; want a non-zero exit naming %q", agent, code, se, want)
		}
		if agent == "local" && strings.Contains(se, "gemini or goose") {
			t.Errorf("local refusal still suggests goose as an unattended option: %q", se)
		}
	}
	if invoked() {
		t.Error("an engine binary was run")
	}
	noRunRecords(t, c)
}

func TestEnqueueStagesAntigravityOnSeatbeltHost(t *testing.T) {
	t.Parallel()
	if !sandbox.Available() {
		t.Skip("seatbelt unavailable; covered by enqueue refusal")
	}
	c := newCLI(t)
	c.gitRepo("alpha")
	env, invoked := seatbeltAntigravityFake(t, c)
	out, stderr, code := c.runEnv(env, "enqueue", "alpha", "--no-mission", "--agent", "antigravity", "do the thing")
	if code != 0 {
		t.Fatalf("enqueue: code %d, out %q, stderr %q", code, out, stderr)
	}
	raw, err := os.ReadFile(supportPath(c.home, "agents.json"))
	if err != nil || !strings.Contains(string(raw), `"agent": "antigravity"`) {
		t.Fatalf("queued Antigravity run missing: %v, %s", err, raw)
	}
	if invoked() {
		t.Error("enqueue started the provider")
	}
}

func seatbeltAntigravityFake(t *testing.T, c *cli) ([]string, func() bool) {
	t.Helper()
	marker := filepath.Join(c.home, ".gemini", "antigravity-invoked")
	if err := os.MkdirAll(filepath.Dir(marker), 0700); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(t.TempDir(), "agy")
	body := "#!/bin/sh\nprintf invoked > \"$HOME/.gemini/antigravity-invoked\"\nexit 1\n"
	if err := os.WriteFile(bin, []byte(body), 0700); err != nil {
		t.Fatal(err)
	}
	return []string{"COMMANDEM_ANTIGRAVITY_BIN=" + bin}, func() bool {
		_, err := os.Stat(marker)
		return err == nil
	}
}
