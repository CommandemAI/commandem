//go:build !windows

package agents

// Isolated behind !windows (mirroring reap_windows_test.go's existing
// //go:build windows counterpart in this same package): this test exercises
// POSIX Setsid/process-group semantics (syscall.SysProcAttr.Setsid), which
// has no field of that name on Windows's SysProcAttr. Found as a THIRD,
// previously-unlisted GOOS=windows vet failure in internal/agents, surfaced
// only once the prior two (lock_lease_release_test.go, memwatch_test.go)
// were fixed -- go vet stops at a package's first unresolvable compile
// error, so each fix revealed the next one.

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"
)

// CapBroker phase 0 flagged Setsid as needing the negative-pid reap re-tested:
// Setsid creates a new SESSION (severing the controlling tty so an unattended
// agent can't read /dev/tty to phish a passphrase) AND a new process group.
// This convicts that the group kill still reaps a child + its grandchild with
// Setsid on -- the property reapProcessGroup exists for.
func TestReapProcessGroupKillsChildAndGrandchildWithSetsid(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	// A shell that spawns a long grandchild then sleeps; both must die when
	// the group is signalled. It prints the grandchild pid so we can check.
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", "sleep 60 & echo $!; wait")
	reapProcessGroup(cmd)
	// Confirm the flags the fix sets are actually present.
	// Setsid ALONE (it makes the child a group leader; adding Setpgid EPERMs
	// the spawn on Darwin -- the bug this test caught).
	if !cmd.SysProcAttr.Setsid {
		t.Fatalf("reapProcessGroup must set Setsid, got %+v", cmd.SysProcAttr)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	// Read the grandchild pid.
	buf := make([]byte, 32)
	n, _ := out.Read(buf)
	var gpid int
	_, _ = fmt.Sscan(string(buf[:n]), &gpid)
	if gpid <= 0 {
		t.Fatalf("could not read grandchild pid from %q", buf[:n])
	}
	// The child is a session leader; its pid == its pgid. Signal the group.
	cancel()
	_ = cmd.Wait()

	// Give the SIGTERM a moment to propagate to the group.
	time.Sleep(300 * time.Millisecond)
	// The grandchild (in the same session/group) must be gone: signal 0 probes
	// existence. ESRCH => reaped.
	if err := syscall.Kill(gpid, 0); err == nil && !processIsZombie(gpid) {
		_ = syscall.Kill(gpid, syscall.SIGKILL) // don't leak it if the test fails
		t.Errorf("grandchild %d survived the group reap under Setsid", gpid)
	}
}

// processIsZombie reports whether pid has terminated but not been reaped. The
// group kill orphans the grandchild to PID 1; a container init that does not
// reap leaves it a zombie, which signal 0 still finds. It is dead, so it
// counts as reaped. Only /proc can tell (Linux); elsewhere this is false and
// the signal-0 probe stands unchanged.
func processIsZombie(pid int) bool {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return false
	}
	// Format: pid (comm) state ...; comm may contain spaces or parens.
	s := string(b)
	i := strings.LastIndexByte(s, ')')
	if i < 0 || i+2 >= len(s) {
		return false
	}
	return s[i+2] == 'Z'
}
