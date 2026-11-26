// Package screenlock serializes the tests that drive real screen holders.
//
// Every package's tests run in their own process, and `go test ./...` runs
// those processes side by side. Terminal tests start screen servers, ptys and
// launchers and then poll them against short deadlines, so several at once
// under a loaded suite made otherwise correct tests miss their windows (pushes
// 14 to 21, 2026-11-25). Hold takes a machine-wide advisory lock so only one
// such test runs at a time; no test is skipped or retried.
package screenlock

import (
	"os"
	"path/filepath"
	"sync"
)

// TB is the part of testing.TB Hold needs.
type TB interface {
	Helper()
	Cleanup(func())
	Fatalf(format string, args ...any)
}

var held sync.Map // TB -> struct{}: a test that calls Hold twice locks once

// Hold blocks until no other terminal test holds the lock and keeps it until
// the test's cleanups finish. Calling it again in the same test is a no-op.
func Hold(t TB) {
	t.Helper()
	if _, again := held.LoadOrStore(t, struct{}{}); again {
		return
	}
	release, err := acquire(filepath.Join(os.TempDir(), "commandem-terminal-tests.lock"))
	if err != nil {
		held.Delete(t)
		t.Fatalf("terminal test lock: %v", err)
		return
	}
	t.Cleanup(func() {
		release()
		held.Delete(t)
	})
}
