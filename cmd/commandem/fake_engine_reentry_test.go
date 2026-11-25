//go:build unix

package main

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"
)

// The test binary stands in for the `local` engine when a test reaches
// agents.localAgent (it execs os.Executable() with `local-turn <prompt>`).
// Re-entered that way it must exit at once instead of running the suite and
// spawning itself again. The child runs in its own process group under a short
// timeout, the group is killed in cleanup, and no process of that group may
// outlive the test.
func TestTestBinaryRefusesToActAsLocalTurnEngine(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "local-turn", "t")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	var out strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	pgid := cmd.Process.Pid
	t.Cleanup(func() { _ = syscall.Kill(-pgid, syscall.SIGKILL) })
	start := time.Now()
	err := cmd.Wait()
	if ee, ok := err.(*exec.ExitError); !ok || ee.ExitCode() != 3 {
		t.Fatalf("re-entered test binary must exit 3, got %v\n%s", err, out.String())
	}
	if time.Since(start) > 10*time.Second || strings.Contains(out.String(), "PASS") {
		t.Fatalf("re-entered test binary ran the suite (%s):\n%s", time.Since(start), out.String())
	}
	// No survivor in the child's process group.
	if syscall.Kill(-pgid, 0) == nil {
		t.Fatalf("a process in group %d outlived the test", pgid)
	}
}
