package e2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func envGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// envRepo makes a registered repo with a [workbench] section and an ignored
// .env in the primary checkout. Markers go to c.home, outside the worktree,
// so they never make a slot dirty.
func envRepo(t *testing.T, c *cli, name, setup, teardown string) string {
	t.Helper()
	dir := c.gitRepo(name)
	writeF(t, filepath.Join(dir, ".gitignore"), ".env\n")
	writeF(t, filepath.Join(dir, "commandem.toml"), "name = \""+name+"\"\n[workbench]\nsetup = '"+setup+"'\nteardown = '"+teardown+"'\ncopy = ['.env', 'notes.txt']\nports = 10\ntimeout_seconds = 20\n")
	envGit(t, dir, "add", "-A")
	envGit(t, dir, "commit", "-q", "-m", "workbench env")
	writeF(t, filepath.Join(dir, ".env"), "TOKEN=abc123\n")
	writeF(t, filepath.Join(dir, "notes.txt"), "untracked\n")
	return dir
}

type takeEnv struct {
	Take struct {
		Agent string `json:"agent"`
		Dir   string `json:"dir"`
		Env   struct {
			Ports   struct{ Start, Count int } `json:"ports"`
			Copied  []string                   `json:"copied"`
			Skipped []struct{ Name string }    `json:"skipped"`
			SetupOK bool                       `json:"setup_ok"`
			SetupEr string                     `json:"setup_error"`
		} `json:"env"`
	} `json:"take"`
}

// These tests exercise setup and teardown, not the host's process inventory.
func workbenchEnvRunner(t *testing.T, c *cli, inventory string) func(...string) (string, string, int) {
	t.Helper()
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "lsof"), []byte("#!/bin/sh\n"+inventory+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	env := []string{"PATH=" + bin + string(os.PathListSeparator) + os.Getenv("PATH")}
	return func(args ...string) (string, string, int) { return c.runEnv(env, args...) }
}

const knownEmptyWorkbenchInventory = "printf 'COMMAND PID USER FD TYPE DEVICE SIZE/OFF NODE NAME\\n'"

func TestWorkbenchTakeRefusesFailedInventoryWithoutSetup(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	marker := filepath.Join(c.home, "unexpected-setup")
	envRepo(t, c, "inventoryfail", `touch "`+marker+`"`, "true")
	run := workbenchEnvRunner(t, c, knownEmptyWorkbenchInventory+"; exit 1")
	if _, stderr, code := run("workbench", "take", "claude", "inventoryfail"); code == 0 ||
		!strings.Contains(stderr, "process inventory unavailable") {
		t.Fatalf("expected inventory refusal, got exit %d: %s", code, stderr)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("setup must not run after failed inventory: %v", err)
	}
}

func TestWorkbenchTakeWithEnvConfig(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	run := workbenchEnvRunner(t, c, knownEmptyWorkbenchInventory)
	marker := filepath.Join(c.home, "setup.log")
	tmark := filepath.Join(c.home, "teardown.log")
	envRepo(t, c, "envp",
		`echo "$COMMANDEM_PORT/$COMMANDEM_PORT_COUNT" >> `+marker,
		`echo "$COMMANDEM_PORT" >> `+tmark)

	js, stderr, code := run("workbench", "take", "claude", "envp", "--json")
	var r takeEnv
	if code != 0 || json.Unmarshal([]byte(js), &r) != nil {
		t.Fatalf("take: %d %s / %s", code, js, stderr)
	}
	e := r.Take.Env
	if e.Ports.Count != 10 || e.Ports.Start < 41000 || !e.SetupOK || len(e.Copied) != 1 || e.Copied[0] != ".env" {
		t.Fatalf("env outcome wrong: %s", js)
	}
	if strings.Contains(js+stderr, "abc123") {
		t.Fatal("secret content leaked into output")
	}
	if b, _ := os.ReadFile(filepath.Join(r.Take.Dir, ".env")); string(b) != "TOKEN=abc123\n" {
		t.Fatalf(".env not copied: %q", b)
	}
	if _, err := os.Stat(filepath.Join(r.Take.Dir, "notes.txt")); err == nil {
		t.Fatal("non-ignored file must not be copied")
	}
	if b, _ := os.ReadFile(marker); strings.TrimSpace(string(b)) != strings.TrimSpace(strings.Join([]string{itoaE(e.Ports.Start) + "/10"}, "")) {
		t.Fatalf("setup did not see the ports: %q", b)
	}

	// ls --json shows the block; a re-take of the same slot keeps it and does
	// not run setup again.
	ls, _, _ := run("workbench", "ls", "envp", "--json")
	if !strings.Contains(ls, `"ports"`) || !strings.Contains(ls, `"start": `+itoaE(e.Ports.Start)) && !strings.Contains(ls, `"start":`+itoaE(e.Ports.Start)) {
		t.Fatalf("ls --json must show ports: %s", ls)
	}
	if _, e2, code := run("workbench", "take", "--release", r.Take.Agent, "envp"); code != 0 {
		t.Fatalf("release: %s", e2)
	}
	js2, _, _ := run("workbench", "take", "claude", "envp", "--json")
	var r2 takeEnv
	if json.Unmarshal([]byte(js2), &r2) != nil || r2.Take.Agent != r.Take.Agent || r2.Take.Env.Ports.Start != e.Ports.Start {
		t.Fatalf("re-take must keep slot and ports: %s", js2)
	}
	if b, _ := os.ReadFile(marker); strings.Count(string(b), "\n") != 1 {
		t.Fatalf("setup must run once, log: %q", b)
	}

	// rm runs teardown (slot is clean and landed).
	if _, e3, code := run("workbench", "rm", r.Take.Agent, "envp"); code != 0 {
		t.Fatalf("rm: %s", e3)
	}
	if b, _ := os.ReadFile(tmark); strings.TrimSpace(string(b)) != itoaE(e.Ports.Start) {
		t.Fatalf("teardown must run on rm with the ports exported: %q", b)
	}
}

func TestWorkbenchTakeReportsSetupFailure(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	run := workbenchEnvRunner(t, c, knownEmptyWorkbenchInventory)
	envRepo(t, c, "envfail", `echo nope; exit 7`, `true`)
	js, stderr, code := run("workbench", "take", "claude", "envfail", "--json")
	var r takeEnv
	if code != 0 || json.Unmarshal([]byte(js), &r) != nil {
		t.Fatalf("take: %d %s / %s", code, js, stderr)
	}
	if r.Take.Env.SetupOK || !strings.Contains(r.Take.Env.SetupEr, "setup failed") {
		t.Fatalf("setup failure must be in the take output: %s", js)
	}
	_, stderr, _ = run("workbench", "take", "--release", r.Take.Agent, "envfail")
	_, stderr, code = run("workbench", "take", "claude", "envfail")
	if code != 0 || !strings.Contains(stderr, "SETUP FAILED") {
		t.Fatalf("human output must show the failure and a retry happened: %d %s", code, stderr)
	}
}

// Unmerged commits block removal, and teardown does not run for a refused rm.
func TestWorkbenchRmRefusesUnmergedAndSkipsTeardown(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	run := workbenchEnvRunner(t, c, knownEmptyWorkbenchInventory)
	tmark := filepath.Join(c.home, "teardown.log")
	envRepo(t, c, "envrm", `true`, `echo ran >> `+tmark)
	js, _, code := run("workbench", "take", "claude", "envrm", "--json")
	var r takeEnv
	if code != 0 || json.Unmarshal([]byte(js), &r) != nil {
		t.Fatalf("take: %s", js)
	}
	writeF(t, filepath.Join(r.Take.Dir, "work.txt"), "w\n")
	envGit(t, r.Take.Dir, "add", "work.txt")
	envGit(t, r.Take.Dir, "-c", "user.name=t", "-c", "user.email=t@e.com", "commit", "-q", "-m", "unmerged")
	_, stderr, code := run("workbench", "rm", r.Take.Agent, "envrm")
	if code == 0 || !strings.Contains(stderr, "not on") {
		t.Fatalf("unmerged work must block rm: %d %s", code, stderr)
	}
	if _, err := os.Stat(tmark); err == nil {
		t.Fatal("teardown must not run when removal is refused")
	}
	if _, err := os.Stat(r.Take.Dir); err != nil {
		t.Fatal("workbench must still exist")
	}
}

func itoaE(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}
