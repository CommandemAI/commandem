//go:build !windows

package agents

import (
	"errors"
	"syscall"
)

// pidAlive reports whether a process with pid is currently running.
// signal 0 performs error-checking without delivering a signal: nil
// means alive, ESRCH means gone, EPERM means alive-but-not-ours.
func pidAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}
