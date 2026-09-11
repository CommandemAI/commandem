package agents

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The phase-347 behavioral proof (the S4 item the spike staged): a REAL
// agent-shaped process run through the REAL setupEgressSandbox wrap, with the
// full-confinement opt-in armed, ATTEMPTS an outside write and a non-loopback
// connection -- both must fail while its worktree write succeeds. This is the
// wall proven against an attempt, not a synthetic profile string.
func TestFullSandboxConfinesAnAgentShapedProcess(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("sandbox-exec is macOS-only")
	}
	if _, err := os.Stat("/usr/bin/sandbox-exec"); err != nil {
		t.Skip("sandbox-exec unavailable")
	}
	wt := t.TempDir()
	home, _ := os.UserHomeDir()
	escape := filepath.Join(home, "commandem-agents-escape-347.txt")
	defer os.Remove(escape)

	// The "agent": tries its legitimate work, then two escapes.
	script := "echo work > " + filepath.Join(wt, "work.txt") + "\n" +
		"echo x > " + escape + " && echo WRITE-ESCAPED\n" +
		"bash -c 'exec 3<>/dev/tcp/1.1.1.1/443' 2>/dev/null && echo NET-ESCAPED\n" +
		"exit 0\n"
	agentBin := filepath.Join(t.TempDir(), "fake-agent.sh")
	if err := os.WriteFile(agentBin, []byte("#!/bin/sh\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}

	t.Setenv("COMMANDEM_SANDBOX_WRITABLE", wt)
	name, args, env, closeFn, err := setupEgressSandbox(agentBin, nil)
	if err != nil {
		t.Fatalf("setupEgressSandbox: %v", err)
	}
	defer closeFn()
	cmd := exec.Command(name, args...)
	cmd.Env = append(os.Environ(), env...)
	out, _ := cmd.CombinedOutput()

	if strings.Contains(string(out), "WRITE-ESCAPED") {
		t.Error("agent-shaped process WROTE outside its worktree through the full sandbox")
	}
	if strings.Contains(string(out), "NET-ESCAPED") {
		t.Error("agent-shaped process reached a non-loopback host through the full sandbox")
	}
	if b, err := os.ReadFile(filepath.Join(wt, "work.txt")); err != nil || strings.TrimSpace(string(b)) != "work" {
		t.Errorf("legitimate worktree write failed under the sandbox: %v %q", err, b)
	}
	if _, err := os.Stat(escape); err == nil {
		t.Error("escape file exists on disk; the wall did not hold")
	}

	// Fail-closed contract: armed but... (sandbox present here, so assert the
	// enabled path took the CONFINED wrap, not the loopback-only one).
	if name != "/usr/bin/sandbox-exec" {
		t.Errorf("wrap did not route through sandbox-exec: %s", name)
	}
}
