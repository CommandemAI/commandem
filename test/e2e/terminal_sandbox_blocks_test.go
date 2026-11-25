package e2e

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// `terminal blocks` from inside the sandbox names the sandbox; the same call
// outside reports the ordinary missing tab.
func TestTerminalBlocksSandboxedReportsSandboxed(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS seatbelt")
	}
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("app")
	tab := strings.Repeat("a", 24)
	dir := supportPath(c.home, "terminal-sessions")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, tab+".json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, errOut, code := c.runLoopbackSandboxed("terminal", "blocks", "app", "--tab", tab)
	if code != 1 || out != "" || !strings.Contains(errOut, "not readable from this sandbox") {
		t.Fatalf("sandboxed: %d out=%q err=%q", code, out, errOut)
	}
	_, errOut, code = c.run("terminal", "blocks", "app", "--tab", tab)
	if code != 1 || !strings.Contains(errOut, "no such running terminal") {
		t.Fatalf("control: %d %q", code, errOut)
	}
}
