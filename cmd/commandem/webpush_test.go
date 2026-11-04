package main

import (
	"encoding/json"
	"testing"
	"time"

	webpush "github.com/SherClockHolmes/webpush-go"

	"github.com/CommandemAI/commandem/internal/rules"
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

// TestPushPayloadStaysWithinByteBudgetAndNamedFields pins Mission
// m-63494286's second acceptance criterion: the JSON-marshaled payload for
// every push path never exceeds pushPayloadByteBudget and contains no key
// beyond title/body/project -- a future regression toward stuffing richer
// event/diff content into the payload (the exact Paseo-relay lesson
// docs/known-limitations.md's new Web Push entry cites) fails here instead
// of silently shipping.
func TestPushPayloadStaysWithinByteBudgetAndNamedFields(t *testing.T) {
	payload := buildPushPayload("myproject", "something happened that needs your attention right now")
	b, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if len(b) > pushPayloadByteBudget {
		t.Errorf("payload = %d bytes, want <= %d: %s", len(b), pushPayloadByteBudget, b)
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	for k := range m {
		if k != "title" && k != "body" && k != "project" {
			t.Errorf("payload has unexpected field %q beyond title/body/project: %s", k, b)
		}
	}
	for _, want := range []string{"title", "body", "project"} {
		if _, ok := m[want]; !ok {
			t.Errorf("payload missing expected field %q: %s", want, b)
		}
	}
}

// TestPushUrgencyHighOnlyForApprovals pins Mission m-63494286's third
// acceptance criterion: the Urgency header is High ONLY for the top
// attention-urgency reason (approvals, rules.ReasonApprovals, which is also
// the reason that blocks a live turn until the human answers); every other
// reason gets Normal, never High -- Android downgrades a sender that
// overuses high priority, so this must stay narrow.
func TestPushUrgencyHighOnlyForApprovals(t *testing.T) {
	if got := pushUrgency(rules.ReasonApprovals); got != webpush.UrgencyHigh {
		t.Errorf("pushUrgency(approvals) = %q, want high", got)
	}
	for _, reason := range []rules.Reason{
		rules.ReasonStalled, rules.ReasonMonitorDown, rules.ReasonReview,
		rules.ReasonError, rules.ReasonFailingChecks, rules.ReasonFinishedRun,
		rules.ReasonKilled, rules.ReasonNone,
	} {
		if got := pushUrgency(reason); got != webpush.UrgencyNormal {
			t.Errorf("pushUrgency(%q) = %q, want normal", reason, got)
		}
	}
}

// TestPushTopicIsStableBoundedAndURLSafe pins the RFC 8030 Topic header
// contract (Mission m-63494286's "topic collapsing"): a given project
// always derives the SAME topic (so a second pending push for it replaces
// the first at the push service rather than stacking), distinct projects
// derive distinct topics, and the value never exceeds the spec's 32-byte
// URL-safe-ASCII ceiling regardless of how long or how unicode-heavy the
// project name is.
func TestPushTopicIsStableBoundedAndURLSafe(t *testing.T) {
	a1 := pushTopic("Commandem")
	a2 := pushTopic("Commandem")
	if a1 != a2 {
		t.Errorf("pushTopic not stable: %q != %q", a1, a2)
	}
	b := pushTopic("A Different Project 日本語")
	if a1 == b {
		t.Error("pushTopic collided across distinct project names")
	}
	for _, name := range []string{"x", "Commandem", "a very long project name indeed, with spaces and 日本語 too"} {
		topic := pushTopic(name)
		if len(topic) == 0 || len(topic) > 32 {
			t.Errorf("pushTopic(%q) = %q, length %d, want 1-32 bytes", name, topic, len(topic))
		}
		for _, r := range topic {
			safe := (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_'
			if !safe {
				t.Errorf("pushTopic(%q) = %q contains non-URL-safe byte %q", name, topic, r)
			}
		}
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

// Owner decision 2026-11-04: with the default `interrupts=approvals` only a
// pending approval is pushed; `all` restores every reason.
func TestPushMayInterruptOnlyApprovalsByDefault(t *testing.T) {
	if !pushMayInterrupt(rules.ReasonApprovals, false) {
		t.Error("approvals must always be pushed")
	}
	if !pushMayInterrupt(rules.ReasonAgentPlan, false) {
		t.Error("a plan awaiting approval is an approval and must be pushed")
	}
	for _, reason := range []rules.Reason{
		rules.ReasonStalled, rules.ReasonMonitorDown, rules.ReasonReview,
		rules.ReasonError, rules.ReasonFailingChecks, rules.ReasonFinishedRun,
		rules.ReasonKilled, rules.ReasonNone,
	} {
		if pushMayInterrupt(reason, false) {
			t.Errorf("%q must not be pushed by default", reason)
		}
		if !pushMayInterrupt(reason, true) {
			t.Errorf("%q must be pushed under interrupts=all", reason)
		}
	}
}
