package e2e

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestSlotFixtureLowIdleHoldsWithoutLaunching(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("the resource admission policy is used on macOS")
	}
	c := newCLI(t)
	env := []string{
		"COMMANDEM_BUILD_SLOTS=1",
		"COMMANDEM_E2E_SLOT_CPU_IDLE=12.25",
	}
	status, stderr, code := c.runEnv(env, "slot", "status")
	if code != 0 || !strings.Contains(status, "held: cpu idle 12.2% < 20%") {
		t.Fatalf("injected low idle was not reported: code %d, stdout %q, stderr %q", code, status, stderr)
	}
	marker := filepath.Join(c.home, "child-started")
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binPath, "slot", "run", "--label", "low-idle-fixture", "--", "touch", marker)
	cmd.Env = append(baseEnv(c.home), env...)
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	cmd.WaitDelay = 2 * time.Second
	out, err := cmd.CombinedOutput()
	if err == nil || !errors.Is(ctx.Err(), context.DeadlineExceeded) ||
		!strings.Contains(string(out), "held: cpu idle 12.2% < 20%") {
		t.Fatalf("expected the low-idle hold to prevent launch until canceled: %v, %s", err, out)
	}
	if _, err := os.Stat(marker); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("held slot job started its child: %v", err)
	}
	_, stderr, code = c.runEnv([]string{"COMMANDEM_BUILD_SLOTS=1"}, "slot", "run", "--", "touch", marker)
	if _, err := os.Stat(marker); code != 0 || err != nil {
		t.Fatalf("default high-idle fixture did not admit the child: code %d, marker %v, stderr %q", code, err, stderr)
	}
}
