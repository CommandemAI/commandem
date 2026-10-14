//go:build !windows

package collabsync

import (
	"syscall"
	"testing"
)

// mkfifoForTest creates a real named pipe at path for a test fixture (a FIFO
// is a legitimate "not a regular file" case these refusal tests cover
// alongside directories/symlinks/hardlinks). FIFOs have no Windows
// equivalent, so the windows_test.go sibling skips instead.
func mkfifoForTest(t *testing.T, path string) {
	t.Helper()
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
}
