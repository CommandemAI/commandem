package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/checks"
	"github.com/CommandemAI/commandem/internal/quick"
	"github.com/CommandemAI/commandem/internal/recipe"
	"github.com/CommandemAI/commandem/internal/registry"
)

// quickManifest is the shared commandem.toml body a quick_test.go fixture
// writes both into the registry (support dir) copy AND the in-repo file, so
// `registry.Load()` (check/run/deploy) and `registry.LoadManifest` ([[script]])
// agree, like a real `commandem add`-registered project would.
func quickManifest(name, workingDir string) string {
	return fmt.Sprintf(`name = %q
working_dir = %q
check_command = "echo '[{\"name\":\"lint\",\"ok\":true}]'"
run_command = "echo running"
deploy_command = "echo deploying"

[[script]]
name = "greet"
command = "echo hello from greet"
description = "A declared quick-action script."
`, name, workingDir)
}

// registerQuickProject writes a real registered project (registry copy +
// in-repo manifest + an initialized git repo) under the test's redirected
// HOME, so cmdQuick's full read path (registry.Load, registry.LoadManifest,
// git diff/status) runs against real files, not mocks.
func registerQuickProject(t *testing.T, name string) *registry.ProjectConfig {
	t.Helper()
	workingDir := t.TempDir()
	toml := quickManifest(name, workingDir)
	if err := os.WriteFile(filepath.Join(workingDir, "commandem.toml"), []byte(toml), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"init", "-q"}, {"config", "user.email", "t@e.com"}, {"config", "user.name", "t"},
	} {
		if out, err := exec.Command("git", append([]string{"-C", workingDir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	if err := os.WriteFile(filepath.Join(workingDir, "main.go"), []byte("package main\nfunc main(){}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "-C", workingDir, "add", "-A").CombinedOutput(); err != nil {
		t.Fatalf("git add: %v\n%s", err, out)
	}
	if out, err := exec.Command("git", "-C", workingDir, "commit", "-q", "-m", "init").CombinedOutput(); err != nil {
		t.Fatalf("git commit: %v\n%s", err, out)
	}

	regDir := registry.Dir()
	if regDir == "" {
		t.Fatal("registry.Dir() empty (HOME not redirected?)")
	}
	if err := os.MkdirAll(regDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(regDir, registry.Slug(name)+".toml"), []byte(toml), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg, err := registry.LoadManifest(workingDir)
	if err != nil {
		t.Fatalf("LoadManifest: %v", err)
	}
	return &cfg
}

func TestQuickJSONHasAllFourSections(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	cfg := registerQuickProject(t, "quickproj1")

	code, out := execVerb(t, "quick", cfg.Name, "--json")
	if code != 0 {
		t.Fatalf("quick --json exited %d: %s", code, out)
	}
	var decoded struct {
		Quick quick.Quick `json:"quick"`
	}
	if err := json.Unmarshal([]byte(out), &decoded); err != nil {
		t.Fatalf("decode: %v\n%s", err, out)
	}
	q := decoded.Quick
	if q.Project != cfg.Name {
		t.Errorf("project = %q, want %q", q.Project, cfg.Name)
	}

	// Frequent: no claude sessions were seeded for this project -> empty,
	// not unavailable (polarisignore.Load should succeed against a real dir).
	if q.Frequent.Status != quick.StatusEmpty {
		t.Errorf("frequent.status = %q (reason %q), want empty", q.Frequent.Status, q.Frequent.Reason)
	}

	// Scripts: check/run/deploy + the declared [[script]] all show up, with
	// stable ids and deploy marked outward.
	if q.Scripts.Status != quick.StatusOK {
		t.Fatalf("scripts.status = %q, want ok", q.Scripts.Status)
	}
	byID := map[string]quick.ScriptItem{}
	for _, it := range q.Scripts.Items {
		byID[it.ID] = it
	}
	for _, want := range []string{"check", "run", "deploy", "script:greet"} {
		if _, ok := byID[want]; !ok {
			t.Errorf("scripts missing id %q; got %+v", want, byID)
		}
	}
	if !byID["deploy"].Outward {
		t.Error("deploy script should be marked outward")
	}
	if byID["check"].Outward || byID["run"].Outward || byID["script:greet"].Outward {
		t.Error("only deploy should be marked outward")
	}

	// Context: an untracked file makes `git status` nonempty even though
	// there's no uncommitted DIFF yet (nothing tracked changed).
	if err := os.WriteFile(filepath.Join(cfg.WorkingDir, "untracked.txt"), []byte("x"), 0o644); err == nil {
		// re-run now that there's something to show
		code, out = execVerb(t, "quick", cfg.Name, "--json")
		if code != 0 {
			t.Fatalf("quick --json (2nd) exited %d: %s", code, out)
		}
		var decoded2 struct {
			Quick quick.Quick `json:"quick"`
		}
		if err := json.Unmarshal([]byte(out), &decoded2); err != nil {
			t.Fatalf("decode 2nd: %v\n%s", err, out)
		}
		if decoded2.Quick.Context.Status != quick.StatusOK {
			t.Errorf("context.status = %q, want ok once a file is untracked", decoded2.Quick.Context.Status)
		}
		foundStatus := false
		for _, it := range decoded2.Quick.Context.Items {
			if it.Key == "status" {
				foundStatus = true
			}
		}
		if !foundStatus {
			t.Error("expected a git-status context item")
		}
	}

	// Saved: no recipes were authored for this test's isolated HOME ->
	// empty is acceptable (builtins may or may not pass the analysis-only
	// filter depending on the embedded library; just check the section
	// never panics and reports a real status).
	if q.Saved.Status != quick.StatusOK && q.Saved.Status != quick.StatusEmpty {
		t.Errorf("saved.status = %q, want ok or empty", q.Saved.Status)
	}
}

func TestQuickFrequentSurfacesPriorPrompts(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	cfg := registerQuickProject(t, "quickproj8")

	// gatherConversationInventory's claude reader (agentaccount.StorageProfiles)
	// always resolves the DEFAULT profile to the physical $HOME/.claude --
	// unlike claude.SessionsAt's own CLAUDE_CONFIG_DIR override used elsewhere
	// in this package -- so the fixture goes under the real redirected HOME.
	claudeHome := filepath.Join(home, ".claude")
	writeClaudeSessionFixtureLines(t, claudeHome, cfg.WorkingDir, "s1", []string{
		claudeLine("user", "run the full test suite before committing"),
		claudeLine("assistant", "done, all green"),
	})

	code, out := execVerb(t, "quick", cfg.Name, "--json")
	if code != 0 {
		t.Fatalf("quick --json exited %d: %s", code, out)
	}
	var decoded struct {
		Quick quick.Quick `json:"quick"`
	}
	if err := json.Unmarshal([]byte(out), &decoded); err != nil {
		t.Fatalf("decode: %v\n%s", err, out)
	}
	if decoded.Quick.Frequent.Status != quick.StatusOK {
		t.Fatalf("frequent.status = %q (reason %q), want ok", decoded.Quick.Frequent.Status, decoded.Quick.Frequent.Reason)
	}
	var found bool
	for _, it := range decoded.Quick.Frequent.Items {
		if strings.Contains(it.Text, "run the full test suite") {
			found = true
		}
	}
	if !found {
		t.Errorf("expected the harvested prompt among frequent items: %+v", decoded.Quick.Frequent.Items)
	}
}

func TestQuickContextSurfacesFailingChecks(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	cfg := registerQuickProject(t, "quickproj2")

	store, err := checks.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Set(cfg.Name, &checks.Report{
		ProjectName: cfg.Name,
		Results:     []checks.Result{{Name: "build", OK: false, Msg: "compile error"}},
	}); err != nil {
		t.Fatal(err)
	}

	code, out := execVerb(t, "quick", cfg.Name, "--json")
	if code != 0 {
		t.Fatalf("quick --json exited %d: %s", code, out)
	}
	var decoded struct {
		Quick quick.Quick `json:"quick"`
	}
	if err := json.Unmarshal([]byte(out), &decoded); err != nil {
		t.Fatalf("decode: %v\n%s", err, out)
	}
	var found bool
	for _, it := range decoded.Quick.Context.Items {
		if it.Key == "failing_checks" {
			found = true
			if !strings.Contains(it.Preview, "build") || !strings.Contains(it.Preview, "compile error") {
				t.Errorf("failing_checks preview = %q, want it to name the failing check", it.Preview)
			}
		}
	}
	if !found {
		t.Error("expected a failing_checks context item")
	}
}

func TestQuickRenderFillsInputRange(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	cfg := registerQuickProject(t, "quickproj3")

	// Seed a user recipe directly via internal/recipe (equivalent to what
	// `quick --save` does; the stdin-driven round trip is exercised
	// end-to-end separately in TestQuickSaveViaStdin below).
	if err := recipe.Save("greet-user", "", "Say hi to {{input}} in {{project}}."); err != nil {
		t.Fatal(err)
	}

	code, out := execVerb(t, "quick", cfg.Name, "--render", "greet-user", "--input", "Ada", "--json")
	if code != 0 {
		t.Fatalf("quick --render exited %d: %s", code, out)
	}
	var decoded struct {
		Rendered   string `json:"rendered"`
		NeedsInput bool   `json:"needs_input"`
		InputRange struct {
			Start int `json:"start"`
			End   int `json:"end"`
		} `json:"input_range"`
	}
	if err := json.Unmarshal([]byte(out), &decoded); err != nil {
		t.Fatalf("decode: %v\n%s", err, out)
	}
	if !decoded.NeedsInput {
		t.Fatal("expected needs_input=true for a template referencing {{input}}")
	}
	if !strings.Contains(decoded.Rendered, "Say hi to Ada in "+cfg.Name) {
		t.Errorf("rendered = %q, want it to contain the filled input and project", decoded.Rendered)
	}
	got := decoded.Rendered[decoded.InputRange.Start:decoded.InputRange.End]
	if got != "Ada" {
		t.Errorf("input_range sliced %q, want %q", got, "Ada")
	}
}

func TestQuickRunExecutesDeclaredScriptOnly(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	cfg := registerQuickProject(t, "quickproj4")

	code, out := execVerb(t, "quick", cfg.Name, "--run", "script:greet", "--json")
	if code != 0 {
		t.Fatalf("quick --run script:greet exited %d: %s", code, out)
	}
	var decoded struct {
		Result quick.ScriptRunResult `json:"result"`
	}
	if err := json.Unmarshal([]byte(out), &decoded); err != nil {
		t.Fatalf("decode: %v\n%s", err, out)
	}
	if decoded.Result.ExitCode != 0 || !strings.Contains(decoded.Result.Output, "hello from greet") {
		t.Errorf("result = %+v, want exit 0 and the echoed output", decoded.Result)
	}
}

func TestQuickRunRefusesUndeclaredID(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	cfg := registerQuickProject(t, "quickproj5")

	code, _ := execVerb(t, "quick", cfg.Name, "--run", "rm -rf /", "--json")
	if code == 0 {
		t.Fatal("an undeclared --run id must be refused, never shelled")
	}
}

func TestQuickRunDeployNeedsYes(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	cfg := registerQuickProject(t, "quickproj6")

	code, out := execVerb(t, "quick", cfg.Name, "--run", "deploy")
	if code == 0 {
		t.Fatalf("deploy without --yes should be refused: %s", out)
	}
	code, out = execVerb(t, "quick", cfg.Name, "--run", "deploy", "--yes", "--json")
	if code != 0 {
		t.Fatalf("deploy with --yes should run: exit %d: %s", code, out)
	}
}

func TestQuickSaveViaStdin(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	cfg := registerQuickProject(t, "quickproj7")

	stdinR, stdinW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := stdinW.WriteString("Review {{diff}} for correctness."); err != nil {
		t.Fatal(err)
	}
	stdinW.Close()
	oldStdin := os.Stdin
	os.Stdin = stdinR
	defer func() { os.Stdin = oldStdin }()

	code, out := execVerb(t, "quick", cfg.Name, "--save", "review-it", "--json")
	if code != 0 {
		t.Fatalf("quick --save exited %d: %s", code, out)
	}

	code, out = execVerb(t, "quick", cfg.Name, "--json")
	if code != 0 {
		t.Fatalf("quick --json exited %d: %s", code, out)
	}
	if !strings.Contains(out, "review-it") {
		t.Errorf("saved recipe %q should appear in the saved section: %s", "review-it", out)
	}
}
