//go:build windows

package process

import (
	"os"
	"strings"
	"syscall"
	"testing"
)

func TestWindowsSignalRefusesProcessGroupKill(t *testing.T) {
	err := Signal(-os.Getpid(), syscall.SIGTERM)
	if err == nil || !strings.Contains(err.Error(), "not supported on Windows yet") {
		t.Fatalf("Signal = %v", err)
	}
}
func TestWindowsAliveCurrentAndInvalidPID(t *testing.T) {
	if identity := StartTime(os.Getpid()); identity == "" || identity != StartTime(os.Getpid()) {
		t.Fatal("current process creation identity unavailable or unstable")
	}
	if !Alive(os.Getpid()) {
		t.Fatal("current process reported dead")
	}
	for _, pid := range []int{0, -1} {
		if Alive(pid) {
			t.Fatalf("invalid pid %d reported alive", pid)
		}
	}
}
