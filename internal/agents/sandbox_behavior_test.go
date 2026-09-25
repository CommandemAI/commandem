package agents

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The runner's planning wall is write-only confinement: normal provider
// networking remains available, but even a Bash wrapper cannot mutate the
// checkout. This reproduces the mechanism behind mission 568 without spending
// a model turn.
func TestTurnScopedPlanningSandboxDeniesCheckoutWrite(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("sandbox-exec is macOS-only")
	}
	project := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv("COMMANDEM_EGRESS_SANDBOX", "")
	t.Setenv("COMMANDEM_SANDBOX_WRITABLE", "")
	target := filepath.Join(project, "must-not-exist")
	ctx := WithWriteConfinement(context.Background())
	name, args, env, closeFn, err := setupEgressSandbox(ctx, "/bin/sh",
		[]string{"-c", "printf escaped > \"$1\"", "probe", target}, project)
	if err != nil {
		t.Fatal(err)
	}
	defer closeFn()
	if len(env) != 0 {
		t.Fatalf("write-only planning wall unexpectedly changed network env: %v", env)
	}
	cmd := exec.Command(name, args...)
	_ = cmd.Run() // denial normally makes the shell non-zero; disk state is authoritative.
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("planning process wrote to the checkout through its wall: %v", err)
	}
}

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
	name, args, env, closeFn, err := setupEgressSandbox(context.Background(), agentBin, nil)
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
