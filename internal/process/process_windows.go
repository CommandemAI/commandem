//go:build windows

package process

import (
	"errors"
	"fmt"
	"syscall"

	"golang.org/x/sys/windows"
)

func Signal(pid int, sig syscall.Signal) error {
	return fmt.Errorf("signal process %d (%v): process and process-group kill not supported on Windows yet", pid, sig)
}

// Alive treats access denial and unknown probe failures as alive so pruning
// cannot delete state belonging to a process that could not be inspected.
func Alive(pid int) bool {
	if pid <= 0 {
		return false
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.SYNCHRONIZE, false, uint32(pid))
	if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
		return false
	}
	if err != nil {
		return true
	}
	defer windows.CloseHandle(h)
	result, err := windows.WaitForSingleObject(h, 0)
	return err != nil || result != windows.WAIT_OBJECT_0
}

// StartTime is an opaque process creation identity for PID-reuse checks.
// Filetime bits are stable across probes; no locale or timestamp parsing is needed.
func StartTime(pid int) string {
	if pid <= 0 {
		return ""
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(h)
	var created, exited, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(h, &created, &exited, &kernel, &user); err != nil {
		return ""
	}
	return fmt.Sprintf("%08x:%08x", created.HighDateTime, created.LowDateTime)
}
