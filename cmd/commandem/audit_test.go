package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
)

// The judge's own first finding, honored: the verb layer gets tests too.
func TestAuditMaterialPrefersUncommittedThenLastCommit(t *testing.T) {
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		c := exec.Command("git", append([]string{"-C", dir}, args...)...)
		c.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t",
			"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	run("init")
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "-A")
	run("commit", "-m", "feat: first")
	m, kind := auditMaterial(dir)
	if kind != "last commit" || !strings.Contains(m, "first") {
		t.Fatalf("clean tree: kind=%q", kind)
	}
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("two\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m, kind = auditMaterial(dir)
	if kind != "uncommitted diff" || !strings.Contains(m, "two") {
		t.Fatalf("dirty tree: kind=%q material=%q", kind, m)
	}
}

// Dry-run is the default and spends nothing: a hermetic HOME has no judges
// available, and the dry run still reports the panel honestly.
func TestAuditDryRunSpendsNothing(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", home)
	t.Setenv("PATH", "/usr/bin:/bin") // no provider CLIs
	dir := t.TempDir()
	c := exec.Command("git", "-C", dir, "init")
	_ = c.Run()
	if _, err := registry.Register(registry.ProjectConfig{Name: "audme", WorkingDir: dir}); err != nil {
		t.Fatal(err)
	}
	code, out := execVerb(t, "audit", "audme", "--judges", "gemini")
	// An empty repo has no material (exit 1 with the honest message), which
	// is itself the contract: nothing to audit is an error, not a run.
	if code != 1 || !strings.Contains(out, "nothing to audit") {
		t.Fatalf("code=%d out=%q", code, out)
	}
	if code, _ := execVerb(t, "audit", "audme", "--judges", "bogus"); code != 2 {
		t.Fatalf("unknown judge must exit 2, got %d", code)
	}
}

func TestAuditDryRunReportsEffectiveSeatConfiguration(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", home)
	t.Setenv("PATH", "/usr/bin:/bin")
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		c := exec.Command("git", append([]string{"-C", dir}, args...)...)
		c.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t",
			"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	run("init")
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("audit me\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "-A")
	run("commit", "-m", "feat: audit fixture")
	if _, err := registry.Register(registry.ProjectConfig{Name: "audcfg", WorkingDir: dir}); err != nil {
		t.Fatal(err)
	}
	code, out := execVerb(t, "audit", "audcfg", "--agents", "claude,codex",
		"--model", "claude=haiku,codex=gpt-6-astra",
		"--effort", "claude=low,codex=xhigh",
		"--thinking", "claude=on,codex=detailed")
	if code != 0 {
		t.Fatalf("configured dry run code=%d out=%q", code, out)
	}
	for _, want := range []string{
		"agent claude", "model=haiku effort=low thinking=on",
		"agent codex", "model=gpt-6-astra effort=xhigh thinking=detailed",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("configured dry run lacks %q:\n%s", want, out)
		}
	}
	code, out = execVerb(t, "audit", "audcfg", "--agents", "gemini", "--effort", "high")
	if code != 2 || !strings.Contains(out, "does not expose portable effort or thinking controls") {
		t.Fatalf("unsupported setting code=%d out=%q", code, out)
	}
}

func TestAuditAgentLabels(t *testing.T) {
	got, err := auditAgentLabels(" Claude, openai, antigravity ")
	if err != nil || strings.Join(got, ",") != "claude,codex,antigravity" {
		t.Fatalf("auditAgentLabels = %v, %v", got, err)
	}
	for _, raw := range []string{"", "bogus", "claude,claude", "codex,openai"} {
		if _, err := auditAgentLabels(raw); err == nil {
			t.Errorf("auditAgentLabels(%q) should fail", raw)
		}
	}
}

func TestAuditOptionMap(t *testing.T) {
	one := []string{"codex"}
	got, err := auditOptionMap("gpt-6-astra", one, "model")
	if err != nil || got["codex"] != "gpt-6-astra" {
		t.Fatalf("single-seat option = %v, %v", got, err)
	}
	panel := []string{"claude", "codex"}
	got, err = auditOptionMap("claude=haiku,openai=gpt-6-astra", panel, "model")
	if err != nil || got["claude"] != "haiku" || got["codex"] != "gpt-6-astra" {
		t.Fatalf("panel option = %v, %v", got, err)
	}
	for _, raw := range []string{"high", "gemini=flash", "claude=low,claude=high", "claude="} {
		if _, err := auditOptionMap(raw, panel, "effort"); err == nil {
			t.Errorf("auditOptionMap(%q) should fail", raw)
		}
	}
}
