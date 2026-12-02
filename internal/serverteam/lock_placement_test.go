package serverteam

import (
	"fmt"
	"net/http"
	"testing"
	"time"
)

// A grant revoke that lands after a confirm's role check but before its
// device is added must leave no active device. That holds only while the
// grant is checked again inside the objects lock the revoke also takes: the
// hook runs where a check made outside the lock would already be over.
func TestConfirmGrantRecheckIsInsideTheObjectsLock(t *testing.T) {
	e := newEnv(t)
	admin := e.signIn(adminEmail)
	alice := e.member(admin, "alice@example.org", RoleCollaborator)
	d := newSeededDevice(t).DeviceKeys
	code := e.startEnroll(d, "alice@example.org")
	addDeviceEntryHook = func() {
		addDeviceEntryHook = nil
		if _, err := e.srv.grants.revoke("alice@example.org"); err != nil {
			t.Error(err)
		}
		if _, err := e.srv.objects.revokeAllFor("alice@example.org", e.clock.Now()); err != nil {
			t.Error(err)
		}
	}
	defer func() { addDeviceEntryHook = nil }()
	e.clock.Advance(time.Second)
	w := e.do(call{method: "POST", path: "/v1/devices", body: fmt.Sprintf(`{"code":%q}`, code), as: alice})
	if w.Code != http.StatusForbidden {
		t.Fatalf("confirm after a revoke landed before the add: %d %s, want 403", w.Code, w.Body)
	}
	if rec, ok := e.srv.objects.device(d.ID()); ok && rec.State == deviceActive {
		t.Fatal("a device became active after the grant was revoked: the grant re-check is outside the objects lock")
	}
}

// A refused enroll changes nothing: the holder retrying the same device from
// a full shared address gets a 429 and the code they hold still confirms.
func TestRefusedRetryKeepsTheHeldCode(t *testing.T) {
	var p pendingDevices
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	holder := pendingFor(t, 0, "victim@example.org", "192.0.2.1", now)
	if err := p.put(holder, now); err != nil {
		t.Fatal(err)
	}
	for i := 1; i < maxPendingPerAddr; i++ {
		if err := p.put(pendingFor(t, i, "victim@example.org", "192.0.2.1", now), now); err != nil {
			t.Fatal(err)
		}
	}
	retry := holder
	retry.code = newConfirmCode()
	if err := p.put(retry, now.Add(time.Second)); err == nil {
		t.Fatal("a retry from a full address was accepted")
	}
	if _, ok := p.lookup(holder.code, holder.email, now.Add(2*time.Second)); !ok {
		t.Fatal("a refused retry destroyed the code the person already held")
	}
}
