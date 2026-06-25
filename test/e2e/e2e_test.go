// Package e2e is polaris's end-to-end harness: it builds the REAL binary once
// and drives actual `polaris <verb>` commands in a fully isolated HOME, then
// asserts on stdout/stderr/exit code. This is the layer the unit tests can't
// reach -- it proves the shipped binary actually parses flags, resolves
// projects, formats output, and exits correctly, rather than assuming the verb
// wiring is sound because the internal logic compiles.
//
// Every run gets its own temp HOME, so the support dir (registry, state),
// ~/.claude sessions, and triggers.toml are all hermetic -- a test can never
// see or mutate your real polaris state. The env is deliberately minimal (HOME
// + PATH only), so provider availability and embed config are deterministic.
//
// It runs in the normal `go test ./...` suite (and thus pre-commit): the binary
// build is cached by `go test` and only re-runs when the source actually
// changes -- which is exactly when an end-to-end check earns its keep.
package e2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var binPath string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "polaris-e2e-bin")
	if err != nil {
		fmt.Fprintln(os.Stderr, "e2e: mktemp:", err)
		os.Exit(1)
	}
	binPath = filepath.Join(dir, "polaris")
	build := exec.Command("go", "build", "-o", binPath, "github.com/example-org/private-repo/cmd/polaris")
	build.Stderr = os.Stderr
	if err := build.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "e2e: build failed:", err)
		os.RemoveAll(dir)
		os.Exit(1)
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// cli is one isolated polaris environment.
type cli struct {
	t    *testing.T
	home string
}

func newCLI(t *testing.T) *cli {
	t.Helper()
	return &cli{t: t, home: t.TempDir()}
}

// run executes the real binary with a minimal, deterministic env (HOME + PATH
// only -- no POLARIS_* / API keys leak in) and returns stdout, stderr, exit code.
func (c *cli) run(args ...string) (string, string, int) {
	c.t.Helper()
	cmd := exec.Command(binPath, args...)
	cmd.Env = []string{"HOME=" + c.home, "PATH=" + os.Getenv("PATH")}
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	err := cmd.Run()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		c.t.Fatalf("run %v: %v", args, err)
	}
	return out.String(), errb.String(), code
}

// gitRepo creates a git repo under ~/Code/<name> with a polaris.toml and a
// source file, then registers it via the real `polaris add`. Returns the path.
func (c *cli) gitRepo(name string) string {
	c.t.Helper()
	dir := filepath.Join(c.home, "Code", name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		c.t.Fatal(err)
	}
	writeF(c.t, filepath.Join(dir, "polaris.toml"), fmt.Sprintf("name = %q\n", name))
	writeF(c.t, filepath.Join(dir, "main.go"),
		"package main\n// the agent single-flight lock serializes concurrent runs with a mutex\nfunc main() {}\n")
	for _, a := range [][]string{
		{"init", "-q"}, {"config", "user.email", "t@e.com"}, {"config", "user.name", "t"},
		{"add", "-A"}, {"commit", "-q", "-m", "init"},
	} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, a...)...).CombinedOutput(); err != nil {
			c.t.Fatalf("git %v: %v\n%s", a, err, out)
		}
	}
	if _, stderr, code := c.run("add", dir); code != 0 {
		c.t.Fatalf("add %s exited %d: %s", name, code, stderr)
	}
	return dir
}

var nonAlnum = regexp.MustCompile(`[^A-Za-z0-9]`)

// seedClaudeSession writes a synthetic claude transcript for workingDir into the
// isolated ~/.claude/projects, so trace/import/sessions have real data to read.
func (c *cli) seedClaudeSession(workingDir, id string) {
	c.t.Helper()
	enc := nonAlnum.ReplaceAllString(workingDir, "-")
	dir := filepath.Join(c.home, ".claude", "projects", enc)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		c.t.Fatal(err)
	}
	lines := []string{
		`{"type":"ai-title","title":"run the tests"}`,
		`{"type":"user","cwd":"` + workingDir + `","timestamp":"2026-06-25T10:00:00Z","uuid":"u1","message":{"role":"user","content":"please run the tests"}}`,
		`{"type":"assistant","timestamp":"2026-06-25T10:00:01Z","uuid":"a1","message":{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"go test ./..."}}]}}`,
		`{"type":"user","timestamp":"2026-06-25T10:00:03Z","uuid":"u2","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","is_error":false}]}}`,
	}
	writeF(c.t, filepath.Join(dir, id+".jsonl"), strings.Join(lines, "\n")+"\n")
}

func writeF(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// --- the actual end-to-end checks ---

func TestHelpAndUnknownVerb(t *testing.T) {
	c := newCLI(t)
	out, _, code := c.run("--help")
	if code != 0 {
		t.Fatalf("--help exit %d", code)
	}
	for _, want := range []string{"Status", "Dispatch", "Agent runtime", "orchestrate", "trace"} {
		if !strings.Contains(out, want) {
			t.Errorf("--help missing %q", want)
		}
	}
	if _, _, code := c.run("definitely-not-a-verb"); code != 2 {
		t.Errorf("unknown verb exit = %d, want 2", code)
	}
}

func TestVersionAndEmptyRegistry(t *testing.T) {
	c := newCLI(t)
	if out, _, code := c.run("version"); code != 0 || !strings.Contains(strings.ToLower(out), "polaris") {
		t.Errorf("version exit %d out=%q", code, out)
	}
	// projects on a fresh HOME: no registry, must not crash.
	if _, _, code := c.run("projects"); code != 0 && code != 1 {
		t.Errorf("empty projects exit = %d, want 0 or 1 (clean)", code)
	}
}

func TestAddAndProjects(t *testing.T) {
	c := newCLI(t)
	c.gitRepo("alpha")
	out, _, code := c.run("projects")
	if code != 0 {
		t.Fatalf("projects exit %d", code)
	}
	if !strings.Contains(out, "alpha") {
		t.Errorf("projects did not list the registered repo:\n%s", out)
	}
}

func TestStatusRuns(t *testing.T) {
	c := newCLI(t)
	c.gitRepo("alpha")
	if _, stderr, code := c.run("status"); code != 0 {
		t.Errorf("status exit %d: %s", code, stderr)
	}
	// --json must be a parseable object.
	out, _, code := c.run("status", "--json")
	if code != 0 {
		t.Fatalf("status --json exit %d", code)
	}
	var v map[string]any
	if err := json.Unmarshal([]byte(out), &v); err != nil {
		t.Errorf("status --json not valid JSON: %v", err)
	}
}

func TestRecipe(t *testing.T) {
	c := newCLI(t)
	repo := c.gitRepo("alpha")
	_ = repo

	out, _, code := c.run("recipe", "ls")
	if code != 0 || !strings.Contains(out, "review-diff") {
		t.Fatalf("recipe ls exit %d, missing builtins:\n%s", code, out)
	}
	// run renders the template with the project name substituted.
	out, _, code = c.run("recipe", "run", "review-diff", "alpha")
	if code != 0 {
		t.Fatalf("recipe run exit %d", code)
	}
	if !strings.Contains(out, "alpha") {
		t.Errorf("recipe run did not substitute the project:\n%s", out)
	}
}

func TestRouteDeterministic(t *testing.T) {
	c := newCLI(t)
	// Minimal env: no API keys -> only claude (on PATH) is available, so the
	// quality-first router must choose claude. No tokens spent (no --run).
	out, _, code := c.run("route", "--json", "review the agent runtime for races")
	if code != 0 {
		t.Fatalf("route --json exit %d:\n%s", code, out)
	}
	var v struct {
		Chosen    string `json:"chosen"`
		Providers []struct {
			Name      string `json:"name"`
			Available bool   `json:"available"`
		} `json:"providers"`
	}
	if err := json.Unmarshal([]byte(out), &v); err != nil {
		t.Fatalf("route --json invalid: %v\n%s", err, out)
	}
	if len(v.Providers) < 1 {
		t.Error("route reported no providers")
	}
	if v.Chosen != "claude" {
		t.Errorf("chosen = %q, want claude (only available provider in the minimal env)", v.Chosen)
	}
}

func TestContextRetrieval(t *testing.T) {
	c := newCLI(t)
	c.gitRepo("alpha") // main.go mentions "single-flight lock ... mutex ... concurrent"
	out, _, code := c.run("context", "alpha", "concurrent mutex lock", "-k", "3")
	if code != 0 {
		t.Fatalf("context exit %d:\n%s", code, out)
	}
	if !strings.Contains(out, "main.go") {
		t.Errorf("context did not retrieve the relevant file:\n%s", out)
	}
}

func TestTraceAndImport(t *testing.T) {
	c := newCLI(t)
	repo := c.gitRepo("alpha")
	c.seedClaudeSession(repo, "sess-alpha")

	// trace the registered project's seeded session.
	out, _, code := c.run("trace", "alpha")
	if code != 0 {
		t.Fatalf("trace exit %d:\n%s", code, out)
	}
	if !strings.Contains(out, "Bash") || !strings.Contains(out, "go test") {
		t.Errorf("trace did not reconstruct the tool timeline:\n%s", out)
	}

	// import: seed a session for an UNREGISTERED dir -> import should offer it.
	unreg := filepath.Join(c.home, "Code", "bravo")
	if err := os.MkdirAll(unreg, 0o755); err != nil {
		t.Fatal(err)
	}
	c.seedClaudeSession(unreg, "sess-bravo")
	out, _, code = c.run("import")
	if code != 0 {
		t.Fatalf("import exit %d:\n%s", code, out)
	}
	if !strings.Contains(out, "bravo") {
		t.Errorf("import did not discover the unregistered project:\n%s", out)
	}
}

func TestTriggersLifecycle(t *testing.T) {
	c := newCLI(t)
	// No config -> a helpful hint, exit 0 (this path needs no project source).
	if out, _, code := c.run("triggers"); code != 0 || !strings.Contains(out, "--init") {
		t.Fatalf("triggers (empty) exit %d:\n%s", code, out)
	}
	if _, _, code := c.run("triggers", "--init"); code != 0 {
		t.Fatal("triggers --init failed")
	}
	// Preview fetches a snapshot, so it needs a registered project (same
	// contract as `status`); with one present it reports the loaded rules.
	c.gitRepo("alpha")
	out, _, code := c.run("triggers")
	if code != 0 || !strings.Contains(out, "rule") {
		t.Errorf("triggers preview after init exit %d:\n%s", code, out)
	}
}

func TestOrchestrateDryRunAndGuards(t *testing.T) {
	c := newCLI(t)
	c.gitRepo("alpha")

	// Dry-run (no --execute): shows the plan, never spawns an agent.
	out, _, code := c.run("orchestrate", "alpha", "--task", "task one", "--task", "task two")
	if code != 0 {
		t.Fatalf("orchestrate dry-run exit %d:\n%s", code, out)
	}
	if !strings.Contains(out, "dry run") || !strings.Contains(out, "task one") {
		t.Errorf("orchestrate dry-run output unexpected:\n%s", out)
	}
	// A single task is rejected (use autopilot).
	if _, _, code := c.run("orchestrate", "alpha", "--task", "only one"); code != 2 {
		t.Errorf("orchestrate with one task exit = %d, want 2", code)
	}
}
