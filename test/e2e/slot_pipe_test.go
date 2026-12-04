//go:build !windows

package e2e

// Mission m-e0a9666c "Test harness: no false greens".
// Trigger: 86 of 89 `slot run -- sh -c "... 2>&1 | tail"` runs since 2026-12-02
// recorded exit 0. A pipe returns its last stage's status, so a failing command
// read as green. These cases run the real binary.

import (
	"os/exec"
	"strings"
	"testing"
)

func (l *slotLab) run(args ...string) (string, int) {
	out, err := l.cmd(args...).CombinedOutput()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		l.t.Fatal(err)
	}
	return string(out), code
}

func TestSlotRunRefusesAnUnguardedPipeInAShellScript(t *testing.T) {
	l := newSlotLab(t)
	out, code := l.run("slot", "run", "--label", "pipe", "--", "sh", "-c", "false | tail")
	if code == 0 {
		t.Fatalf("`false | tail` through slot run exited 0 (a false green): %s", out)
	}
	if !strings.Contains(out, "--tail") {
		t.Fatalf("the refusal must name --tail: %s", out)
	}
}

func TestSlotRunAllowsGuardedAndQuotedPipes(t *testing.T) {
	l := newSlotLab(t)
	for _, script := range []string{
		"set -o pipefail; echo ok | cat",
		"echo 'a|b' && true || true",
		`echo "x|y"`,
	} {
		if out, code := l.run("slot", "run", "--", "bash", "-c", script); code != 0 {
			t.Fatalf("%q was refused or failed: %d %s", script, code, out)
		}
	}
	if out, code := l.run("slot", "run", "--", "bash", "-c", "set -o pipefail; false | cat"); code == 0 {
		t.Fatalf("a guarded failing pipeline must exit non-zero: %s", out)
	}
}

func TestSlotRunTailKeepsTheLastLinesAndTheExitCode(t *testing.T) {
	l := newSlotLab(t)
	out, code := l.run("slot", "run", "--tail", "3", "--", "sh", "-c", "for i in 1 2 3 4 5 6; do echo line$i; done; echo err >&2; exit 7")
	if code != 7 {
		t.Fatalf("exit = %d, want 7 (the command's own): %s", code, out)
	}
	if !strings.Contains(out, "line5") || !strings.Contains(out, "line6") || !strings.Contains(out, "err") || strings.Contains(out, "line3") {
		t.Fatalf("expected only the last 3 lines: %s", out)
	}
	if !strings.Contains(out, "trimmed") {
		t.Fatalf("expected a trimmed-lines note: %s", out)
	}
	if out, code := l.run("slot", "run", "--tail", "2", "--", "true"); code != 0 {
		t.Fatalf("a passing command must exit 0: %d %s", code, out)
	}
}
