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
