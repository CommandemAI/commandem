package main

import (
	"testing"
	"time"

	webpush "github.com/SherClockHolmes/webpush-go"
)

func testSub(ep string) webpush.Subscription {
	return webpush.Subscription{Endpoint: ep, Keys: webpush.Keys{P256dh: "p", Auth: "a"}}
}

func TestPushSubscribeDedupAndReject(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	pm := newPushManager()
	if !pm.Subscribe(testSub("https://push/1")) {
		t.Fatal("a valid subscribe should succeed")
	}
	pm.Subscribe(testSub("https://push/1")) // duplicate endpoint
	if len(pm.subs) != 1 {
		t.Errorf("duplicate endpoint added a second sub: %d", len(pm.subs))
	}
	pm.Subscribe(testSub("https://push/2"))
	if len(pm.subs) != 2 {
		t.Errorf("distinct endpoint not added: %d", len(pm.subs))
	}
	// Missing keys -> rejected, not stored.
	if pm.Subscribe(webpush.Subscription{Endpoint: "https://push/3"}) {
		t.Error("a subscription missing keys should be rejected")
	}
	if len(pm.subs) != 2 {
		t.Errorf("rejected sub was stored: %d", len(pm.subs))
	}
}

func TestPushUnsubscribePersists(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	pm := newPushManager()
	pm.Subscribe(testSub("https://push/1"))
	pm.Subscribe(testSub("https://push/2"))
	pm.Unsubscribe("https://push/1")
	if len(pm.subs) != 1 || pm.subs[0].Endpoint != "https://push/2" {
		t.Fatalf("unsubscribe left wrong set: %+v", pm.subs)
	}
	// A fresh load sees the persisted remaining sub.
	if got := loadSubs(); len(got) != 1 || got[0].Endpoint != "https://push/2" {
		t.Errorf("persisted subs = %+v, want just push/2", got)
	}
}

func TestPushCooldown(t *testing.T) {
	pm := newPushManager()
	now := time.Now()
	if !pm.shouldNotify("Foo", now) {
		t.Error("first notify should be allowed")
	}
	pm.mu.Lock()
	pm.lastSent["Foo"] = now
	pm.mu.Unlock()
	if pm.shouldNotify("Foo", now.Add(pushCooldown/2)) {
		t.Error("within the cooldown window notifications should be suppressed")
	}
	if !pm.shouldNotify("Foo", now.Add(pushCooldown+time.Second)) {
		t.Error("past the cooldown window a notification should be allowed")
	}
}

// TestBuildPushPayloadUsesCurrentBranding pins a real stale-branding bug: the
// push title was hardcoded to the literal string "Polaris" (the pre-rename
// product name) at both call sites in this file -- a SEVENTH site Mission
// 360's "all six sites still said Polaris" sweep never caught, since it
// slipped in after that fix. Every notification this code ever sent to every
// subscribed phone displayed the dead name.
func TestBuildPushPayloadUsesCurrentBranding(t *testing.T) {
	got := buildPushPayload("myproject", "something happened")
	if got.Title != "Commandem" {
		t.Errorf("Title = %q, want %q (stale branding)", got.Title, "Commandem")
	}
	if got.Body != "something happened" || got.Project != "myproject" {
		t.Errorf("payload = %+v, body/project should pass through unchanged", got)
	}
}

func TestVAPIDLazyAndStable(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	pm := newPushManager()
	// newPushManager must NOT have generated keys (lazy).
	if pm.vapid.Public != "" {
		t.Error("VAPID keys should be created lazily, not in the constructor")
	}
	v1, ok := pm.ensureVAPID()
	if !ok || v1.Public == "" || v1.Private == "" {
		t.Fatalf("ensureVAPID = %+v, %v; want a real keypair", v1, ok)
	}
	// Stable across calls (persisted + cached).
	v2, _ := pm.ensureVAPID()
	if v2.Public != v1.Public {
		t.Error("VAPID public key changed between calls")
	}
	if fresh, _ := loadOrCreateVAPID(); fresh.Public != v1.Public {
		t.Error("VAPID keys did not persist to disk")
	}
}
