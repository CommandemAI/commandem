package e2e

import (
	"os"
	"strings"
	"testing"
)

// The terminal router's help is part of the CLI contract.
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

func TestTerminalRoutingRefusesUnknownActions(t *testing.T) {
	skipUnlessDarwin(t, "persistent terminal holders (macOS screen)")
	t.Parallel()
	c := newCLI(t)
	// Agent runs may reach blocks and its normal argument validation.
	_, errOut, code := c.runEnv([]string{"COMMANDEM_AGENT_RUN=1"}, "terminal", "blocks", "demo")
	if code != 2 || !strings.Contains(errOut, "terminal blocks needs --tab") {
		t.Fatalf("agent-run read: code=%d err=%q", code, errOut)
	}
	if _, errOut, code := c.run("terminal", "bogus", "demo"); code != 2 || !strings.Contains(errOut, "unknown terminal action") {
		t.Fatalf("bogus: code=%d err=%q", code, errOut)
	}
}
