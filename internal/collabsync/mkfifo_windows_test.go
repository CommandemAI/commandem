//go:build windows

package collabsync

import "testing"

// mkfifoForTest has no Windows equivalent (named pipes are a distinct,
// unrelated API there -- CreateNamedPipe, not a filesystem Mkfifo), so a
// FIFO-shaped sub-case skips rather than silently passing or failing to
// compile. This is the only one of this task's Windows build-tag splits
// that cannot be ported cross-platform at all (contrast
// internal/agents/lock_lease_release_test.go, fixed by switching to the
// already-cross-platform internal/filelock instead of a build-tag skip).
func mkfifoForTest(t *testing.T, path string) {
	t.Helper()
	t.Skip("FIFO (named pipe via Mkfifo) has no Windows equivalent")
}
