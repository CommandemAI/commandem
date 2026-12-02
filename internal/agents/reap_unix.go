//go:build !windows

package agents

import (
	"context"
	"os/exec"
	"syscall"
	"time"
)

// reapProcessGroup configures cmd so a spawned claude AND any grandchildren
// it starts (e.g. MCP servers) are reaped together rather than leaked on
// teardown. The child gets its own process group (Setpgid); on ctx
// cancellation Cancel SIGTERMs the WHOLE group (negative pid) so the
// grandchildren get the signal too; WaitDelay force-kills a child that
// ignores it (or holds a pipe open) within a bounded window, so cmd.Wait
// can't block forever waiting on a wedged descendant.
func reapProcessGroup(cmd *exec.Cmd) {
	// Setsid puts the child in its OWN new session -- which makes it a
	// session AND process-group leader (pgid == pid), so the negative-pid
	// group reap below still targets the whole tree -- AND severs the
	// controlling terminal, so an unattended agent cannot read /dev/tty to
	// phish a passphrase (CapBroker phase 0, design row 4). Setsid is used
	// ALONE, not with Setpgid: on Darwin, setsid() already makes the child a
	// group leader, so a following setpgid(0,0) EPERMs the whole spawn
	// ("fork/exec: operation not permitted"). This was caught by
	// TestReapProcessGroupKillsChildAndGrandchildWithSetsid, which is exactly
	// why the design flagged the negative-pid path for re-testing.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
	}
	cmd.WaitDelay = 5 * time.Second
}

func startReapedProcess(_ context.Context, cmd *exec.Cmd) error {
	return cmd.Start()
}
