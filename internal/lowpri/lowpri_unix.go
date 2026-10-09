//go:build !windows

package lowpri

import (
	"syscall"
)

// DemotedForTesting reports the process's current nice level (testing seam).
func DemotedForTesting() int {
	n, _ := syscall.Getpriority(syscall.PRIO_PROCESS, 0)
	return n
}

func setPriority() error { return syscall.Setpriority(syscall.PRIO_PROCESS, 0, niceLevel) }
