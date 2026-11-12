package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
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
