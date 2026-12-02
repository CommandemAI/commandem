//go:build windows

package screenlock

import "testing"

// On Windows acquire is a deliberate no-op: the lock only serializes macOS
// screen-holder tests, and every caller (Hold in terminal tests) turns an
// error into t.Fatalf, so an error here would fail those tests outright
// instead of reporting anything about screen locking. This pins the no-op.
func TestAcquireIsNoopOnWindows(t *testing.T) {
	release, err := acquire("unused")
	if err != nil || release == nil {
		t.Fatalf("acquire = %v, %v; want a no-op release and nil error", release != nil, err)
	}
	release()
}
