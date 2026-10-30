//go:build !windows

package lowpri

import (
	"runtime"
	"syscall"
)

// DemotedForTesting reports the process's current nice level (testing seam).
func DemotedForTesting() int {
	state, err := currentPriority()
	if err != nil {
		return 0
	}
	return state.value
}

func currentPriority() (priorityState, error) {
	n, err := syscall.Getpriority(syscall.PRIO_PROCESS, 0)
	return priorityState{name: "nice", value: unixNiceValue(runtime.GOOS, n)}, err
}

func unixNiceValue(goos string, raw int) int {
	// Linux's raw getpriority syscall returns 20-nice; the other supported
	// Unix syscall wrappers use the libc-compatible nice value directly.
	if goos == "linux" {
		return 20 - raw
	}
	return raw
}

func setPriority() error { return syscall.Setpriority(syscall.PRIO_PROCESS, 0, niceLevel) }
