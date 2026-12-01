package serverteam

import (
	"testing"
	"time"
)

// Revoking everything a person holds must be one step: a confirm that lands
// between choosing the devices and ending them would leave a device active.
// The hook runs where that confirm would land; the objects lock must be
// held there, so the confirm waits and cannot slip in.
func TestRevokeAllForHoldsTheLockAcrossTheSnapshot(t *testing.T) {
	e := newEnv(t)
	e.addDeviceDirect("alice@example.org")
	held := false
	revokeSnapshotHook = func(o *teamObjects) {
		if o.mu.TryLock() {
			o.mu.Unlock()
			return
		}
		held = true
	}
	defer func() { revokeSnapshotHook = nil }()
	if _, err := e.srv.objects.revokeAllFor("alice@example.org", time.Now()); err != nil {
		t.Fatal(err)
	}
	if !held {
		t.Fatal("the objects lock was free between the snapshot and the revocations: a confirm can add a device in that window")
	}
}
