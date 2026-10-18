//go:build darwin || linux

package swarmmerge

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
	"time"
)

func guardPlatformSupported() bool { return true }
func configureGuardProcess(cmd *exec.Cmd) bool {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return os.ErrProcessDone
		}
		return terminateGuardGroup(cmd.Process.Pid)
	}
	return true
}
func terminateGuardGroup(pid int) error {
	if pid <= 0 {
		return os.ErrProcessDone
	}
	err := syscall.Kill(-pid, syscall.SIGKILL)
	if errors.Is(err, syscall.ESRCH) {
		return os.ErrProcessDone
	}
	return err
}
func guardGroupState(pid int) string {
	if pid <= 0 {
		return "unknown"
	}
	err := syscall.Kill(-pid, 0)
	if errors.Is(err, syscall.ESRCH) {
		return "absent"
	}
	if err != nil {
		return "unknown"
	}
	return "present"
}

// This observes only the established owned PGID. It does not discover or claim
// escaped descendants, and an unknown/protected group is never called absent.
func awaitGuardGroupAbsent(pid int, bound time.Duration) bool {
	if guardGroupState(pid) == "absent" {
		return true
	}
	timer := time.NewTimer(bound)
	defer timer.Stop()
	tick := time.NewTicker(time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-timer.C:
			return guardGroupState(pid) == "absent"
		case <-tick.C:
			if guardGroupState(pid) == "absent" {
				return true
			}
		}
	}
}
