package e2e

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/sandbox"
)

// runLoopbackSandboxed runs the binary under the loopback-only seatbelt
// profile with the agent read-denials for protected terminal state, the way a
// sandboxed agent launch does (internal/agents terminalSandboxReadDenials).
func (c *cli) runLoopbackSandboxed(args ...string) (string, string, int) {
	c.t.Helper()
	var deny []string
	for _, leaf := range []string{"terminal-sessions", "terminal-evidence", "terminal-scrollback",
		"terminal-share.json", "terminal-access.jsonl", "terminal-requests"} {
		deny = append(deny, supportPath(c.home, leaf))
	}
	name, wrapped, ok := sandbox.WrapLoopbackOnly(binPath, args, deny...)
	if !ok {
		c.t.Skip("sandbox-exec is not available")
	}
	cmd := exec.Command(name, wrapped...)
	cmd.Env = baseEnv(c.home)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	code := 0
	if err := cmd.Run(); err != nil {
		ee, isExit := err.(*exec.ExitError)
		if !isExit {
			c.t.Fatal(err)
		}
		code = ee.ExitCode()
	}
	return out.String(), errb.String(), code
}

// A read of a tab from inside the sandbox says the terminal state is not
// readable, where the same call outside says the tab is gone.
func TestTerminalReadSandboxedReportsSandboxed(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS seatbelt")
	}
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("app")
	tab := strings.Repeat("a", 24)
	// The owner's holder store exists, as it does once any terminal was opened.
	dir := supportPath(c.home, "terminal-sessions")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, tab+".json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, errOut, code := c.run("terminal", "read", "app", "--tab", tab)
	if code != 1 || !strings.Contains(errOut, "no such running terminal") {
		t.Fatalf("control (unsandboxed): %d %q", code, errOut)
	}
	out, errOut, code := c.runLoopbackSandboxed("terminal", "read", "app", "--tab", tab)
	if code != 1 || out != "" || !strings.Contains(errOut, "not readable from this sandbox") {
		t.Fatalf("sandboxed: %d out=%q err=%q", code, out, errOut)
	}
}
