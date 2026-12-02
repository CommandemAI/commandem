//go:build windows

package testleak

import (
	"os"
	"os/exec"
)

// Windows has no POSIX process groups or signals, so nothing here reaches a
// process group. Honest limits of this file:
//   - killProc and killGroup kill only the process with that pid; its
//     descendants are NOT killed.
//   - setGroup does nothing, so Group gives no group to kill.
//   - termGroup does nothing (no SIGTERM equivalent); KillGroup falls through
//     to the direct kill after its grace period.
//   - Find shells out to /bin/ps, which does not exist on Windows, so it
//     returns no processes and Guard cannot detect leaks there.

func killProc(pid int) {
	if p, err := os.FindProcess(pid); err == nil {
		_ = p.Kill()
	}
}

func setGroup(*exec.Cmd) {}

func termGroup(int) {}

func killGroup(pid int) { killProc(pid) }
