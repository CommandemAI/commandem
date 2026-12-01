package serverteam

import (
	"fmt"
	"testing"
	"time"
)

func pendingFor(t *testing.T, id int, email, addr string, at time.Time) pendingDevice {
	t.Helper()
	d := newSeededDevice(t).DeviceKeys.Public()
	return pendingDevice{device: d, email: email, code: newConfirmCode(), addr: addr, requested: at, expires: at.Add(15 * time.Minute)}
}

// A full table evicts its oldest entry instead of refusing: one subscriber
// spread over many addresses (an IPv6 /56) must not block enrollment.
func TestFullPendingTableEvictsTheOldestEntry(t *testing.T) {
	var p pendingDevices
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	var first pendingDevice
	for i := 0; i < maxPending; i++ {
		d := pendingFor(t, i, fmt.Sprintf("x%d@nowhere.invalid", i), fmt.Sprintf("addr-%d", i), now.Add(time.Duration(i)*time.Millisecond))
		if i == 0 {
			first = d
		}
		if err := p.put(d, now.Add(time.Duration(i)*time.Millisecond)); err != nil {
			t.Fatalf("fill %d: %v", i, err)
		}
	}
	real := pendingFor(t, 0, adminEmail, "198.51.100.7", now.Add(time.Second))
	if err := p.put(real, now.Add(time.Second)); err != nil {
		t.Fatalf("a real enrollment into a full table: %v", err)
	}
	if _, ok := p.lookup(real.code, adminEmail, now.Add(time.Second)); !ok {
		t.Fatal("the new entry is not pending")
	}
	if _, ok := p.lookup(first.code, first.email, now.Add(time.Second)); ok {
		t.Fatal("the oldest entry survived")
	}
	if len(p.m) != maxPending {
		t.Fatalf("table holds %d, want %d", len(p.m), maxPending)
	}
}

// Someone sharing an address with a person must not cancel that person's
// pending code by enrolling for other emails from it.
func TestSharedAddressDoesNotCancelAnotherPersonsPendingCode(t *testing.T) {
	var p pendingDevices
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	victim := pendingFor(t, 0, "victim@example.org", "192.0.2.1", now)
	if err := p.put(victim, now); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= maxPendingPerAddr+3; i++ {
		at := now.Add(time.Duration(i) * time.Second)
		if err := p.put(pendingFor(t, i, fmt.Sprintf("other%d@example.org", i), "192.0.2.1", at), at); err != nil {
			t.Fatal(err)
		}
	}
	if _, ok := p.lookup(victim.code, victim.email, now.Add(10*time.Second)); !ok {
		t.Fatal("another person's enrollments from the same address cancelled the victim's pending code")
	}
	// The same email from the same address is still bounded.
	for i := 0; i < maxPendingPerAddr+3; i++ {
		at := now.Add(time.Minute + time.Duration(i)*time.Second)
		p.put(pendingFor(t, i, "spam@example.org", "192.0.2.1", at), at)
	}
	n := 0
	for _, d := range p.m {
		if d.email == "spam@example.org" {
			n++
		}
	}
	if n > maxPendingPerAddr {
		t.Fatalf("one email from one address holds %d entries, want at most %d", n, maxPendingPerAddr)
	}
}
