package e2e

import (
	"os"
	"strings"
	"testing"
)

// Slice V: the terminal verb routes, shows its help byte-for-byte as the
// golden pins it, and every action is a stub that exits 1 with the named
// message until its slice lands.
func TestTerminalHelpMatchesGolden(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	want, err := os.ReadFile("../../cmd/commandem/testdata/golden/help_terminal.txt")
	if err != nil {
		t.Fatal(err)
	}
	out, _, code := c.run("terminal", "--help")
	if code != 0 || strings.TrimSpace(out) != strings.TrimSpace(string(want)) {
		t.Fatalf("code=%d help drifted from golden:\n%s", code, out)
	}
}

func TestTerminalActionsAreStubs(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	// ls, read, share, log and evidence are built (terminal_read_test.go).
	for _, action := range []string{"blocks", "check", "run", "type", "commands"} {
		out, errOut, code := c.run("terminal", action, "demo")
		if code != 1 || out != "" || !strings.Contains(errOut, "commandem: terminal "+action+" is not built yet") {
			t.Fatalf("%s: code=%d out=%q err=%q", action, code, out, errOut)
		}
	}
	// Agent runs may reach read and blocks (owner decision 3); the stub must
	// not refuse them early. Plugins are the later slice's refusal.
	_, errOut, code := c.runEnv([]string{"COMMANDEM_AGENT_RUN=1"}, "terminal", "blocks", "demo")
	if code != 1 || !strings.Contains(errOut, "terminal blocks is not built yet") {
		t.Fatalf("agent-run read: code=%d err=%q", code, errOut)
	}
	if _, errOut, code := c.run("terminal", "bogus", "demo"); code != 2 || !strings.Contains(errOut, "unknown terminal action") {
		t.Fatalf("bogus: code=%d err=%q", code, errOut)
	}
}
