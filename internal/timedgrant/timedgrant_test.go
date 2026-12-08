package timedgrant

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Package YO-1 (Mission m-9f0d252a): the pure timed-grant core. A clock is
// injected everywhere; no test or decision reads the wall clock.

var t0 = time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)

func ptr(t time.Time) *time.Time { return &t }

func TestFixedExpiryEndsOneSecondPast(t *testing.T) {
	g := Grant{ID: "y-1", Scope: ScopeTab, CreatedAt: t0, ExpiresAt: ptr(t0.Add(time.Hour))}
	if ok, _ := g.Status(t0.Add(time.Hour-time.Second), time.Time{}); !ok {
		t.Fatal("one second before the deadline must still be active")
	}
	ok, why := g.Status(t0.Add(time.Hour+time.Second), time.Time{})
	if ok || why != EndExpired {
		t.Fatalf("one second past expires_at: active=%v reason=%q, want ended %q", ok, why, EndExpired)
	}
	// The deadline itself is the first ended instant.
	if ok, _ := g.Status(t0.Add(time.Hour), time.Time{}); ok {
		t.Fatal("at the deadline the grant must be ended")
	}
}

func TestUntilILeaveNeedsAFreshBeat(t *testing.T) {
	g := Grant{ID: "y-2", Scope: ScopeFleet, CreatedAt: t0, UntilILeave: true}
	beat := t0.Add(10 * time.Minute)
	if ok, _ := g.Status(beat.Add(BeatWindow-time.Second), beat); !ok {
		t.Fatal("a 179-second-old beat must still be active")
	}
	ok, why := g.Status(beat.Add(181*time.Second), beat)
	if ok || why != EndOwnerLeft {
		t.Fatalf("a 181-second-old beat: active=%v reason=%q, want ended %q", ok, why, EndOwnerLeft)
	}
	if ok, why := g.Status(t0, time.Time{}); ok || why != EndOwnerLeft {
		t.Fatalf("no beat ever received must be off, got active=%v reason=%q", ok, why)
	}
}

func TestNoExpiryGrantStaysActiveUntilEnded(t *testing.T) {
	g := Grant{ID: "y-3", Scope: ScopeTab, CreatedAt: t0}
	if ok, _ := g.Status(t0.Add(1000*time.Hour), time.Time{}); !ok {
		t.Fatal("an expiry of none must stay active until the owner ends it")
	}
	g.EndedAt, g.EndReason = ptr(t0.Add(time.Minute)), EndOwnerOff
	if ok, why := g.Status(t0.Add(time.Second), time.Time{}); ok || why != EndOwnerOff {
		t.Fatalf("an ended record is off: active=%v reason=%q", ok, why)
	}
}

func TestPublishingNeverOutlivesTheGrantOrIsOpenEnded(t *testing.T) {
	g := Grant{ID: "y-4", Scope: ScopeTab, CreatedAt: t0, ExpiresAt: ptr(t0.Add(time.Hour))}
	g.Publishing = Publishing{On: true, ExpiresAt: ptr(t0.Add(4 * time.Hour)), ConfirmedAt: ptr(t0)}
	now := t0.Add(30 * time.Minute)
	if !g.PublishingActive(now, time.Time{}) {
		t.Fatal("publishing on inside both deadlines must be active")
	}
	if g.PublishingActive(t0.Add(61*time.Minute), time.Time{}) {
		t.Fatal("publishing must end with the grant even when its own deadline is later")
	}
	open := Grant{ID: "y-5", Scope: ScopeTab, CreatedAt: t0,
		Publishing: Publishing{On: true, ConfirmedAt: ptr(t0)}}
	if open.PublishingActive(t0, time.Time{}) {
		t.Fatal("an opt-in with no expiry must be off: publishing has no open-ended choice")
	}
	if (Grant{ID: "y-6", Scope: ScopeTab, CreatedAt: t0}).PublishingActive(t0, time.Time{}) {
		t.Fatal("publishing is off by default")
	}
}

func TestExpiryFor(t *testing.T) {
	cases := []struct {
		in    string
		at    *time.Time
		leave bool
	}{
		{ExpiryHour, ptr(t0.Add(time.Hour)), false},
		{ExpiryFourHours, ptr(t0.Add(4 * time.Hour)), false},
		{ExpiryUntilILeave, nil, true},
		{ExpiryNone, nil, false},
	}
	for _, c := range cases {
		at, leave, err := ExpiryFor(c.in, t0)
		if err != nil || leave != c.leave || (at == nil) != (c.at == nil) || (at != nil && !at.Equal(*c.at)) {
			t.Errorf("ExpiryFor(%q) = %v, %v, %v; want %v, %v", c.in, at, leave, err, c.at, c.leave)
		}
	}
	if _, _, err := ExpiryFor("2h", t0); err == nil {
		t.Error("an unknown expiry must be refused")
	}
}

func newStore(t *testing.T, now time.Time) (*Store, string) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	p := filepath.Join(t.TempDir(), "yolo_grants.json")
	return NewStore(p, func() time.Time { return now }), p
}

func TestStoreRoundTripAndEnd(t *testing.T) {
	s, p := newStore(t, t0)
	g := Grant{ID: "y-1", Scope: ScopeTab, Project: "p", Conversation: "c", CreatedAt: t0, ExpiresAt: ptr(t0.Add(time.Hour))}
	if err := s.Add(g); err != nil {
		t.Fatal(err)
	}
	st, _ := os.Stat(p)
	if st.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, want 0600", st.Mode().Perm())
	}
	doc, err := s.Load()
	if err != nil || doc.V != SchemaV || len(doc.Grants) != 1 || doc.Grants[0].ID != "y-1" {
		t.Fatalf("load = %+v, %v", doc, err)
	}
	if err := s.End("y-1", EndOwnerOff); err != nil {
		t.Fatal(err)
	}
	doc, _ = s.Load()
	if doc.Grants[0].EndedAt == nil || doc.Grants[0].EndReason != EndOwnerOff {
		t.Fatalf("not ended: %+v", doc.Grants[0])
	}
	// A second end never rewrites the first reason.
	_ = s.End("y-1", EndExpired)
	doc, _ = s.Load()
	if doc.Grants[0].EndReason != EndOwnerOff {
		t.Fatalf("end reason rewritten: %q", doc.Grants[0].EndReason)
	}
	if err := s.End("y-1", "because"); err == nil {
		t.Error("an unknown end reason must be refused")
	}
}

func TestEndAllEndsEveryLiveGrant(t *testing.T) {
	s, _ := newStore(t, t0)
	for _, id := range []string{"y-1", "y-2"} {
		if err := s.Add(Grant{ID: id, Scope: ScopeFleet, CreatedAt: t0}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.EndAll(EndAppRestarted); err != nil {
		t.Fatal(err)
	}
	doc, _ := s.Load()
	for _, g := range doc.Grants {
		if g.EndedAt == nil || g.EndReason != EndAppRestarted {
			t.Errorf("grant %s not ended: %+v", g.ID, g)
		}
	}
}

func TestNewerSchemaIsNeverRewritten(t *testing.T) {
	s, p := newStore(t, t0)
	newer := []byte(`{"v": 99, "grants": [{"id": "y-future", "scope": "tab", "future_field": true}]}`)
	if err := os.WriteFile(p, newer, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.Add(Grant{ID: "y-1", Scope: ScopeTab, CreatedAt: t0}); !errors.Is(err, ErrNewerSchema) {
		t.Fatalf("Add on a newer schema = %v, want ErrNewerSchema", err)
	}
	if err := s.End("y-future", EndOwnerOff); !errors.Is(err, ErrNewerSchema) {
		t.Fatalf("End on a newer schema = %v, want ErrNewerSchema", err)
	}
	if err := s.EndAll(EndReset); !errors.Is(err, ErrNewerSchema) {
		t.Fatalf("EndAll on a newer schema = %v, want ErrNewerSchema", err)
	}
	got, _ := os.ReadFile(p)
	if string(got) != string(newer) {
		t.Fatalf("a newer-schema file was rewritten:\n%s", got)
	}
}

func TestCorruptFileIsQuarantinedAndReadAsEmpty(t *testing.T) {
	s, p := newStore(t, t0)
	if err := os.WriteFile(p, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	doc, err := s.Load()
	if err != nil || len(doc.Grants) != 0 {
		t.Fatalf("corrupt load = %+v, %v; want empty and no error", doc, err)
	}
	if b, err := os.ReadFile(p + ".corrupt"); err != nil || string(b) != "{not json" {
		t.Fatalf("corrupt file not quarantined to %s.corrupt: %q %v", p, b, err)
	}
	if err := s.Add(Grant{ID: "y-1", Scope: ScopeTab, CreatedAt: t0}); err != nil {
		t.Fatal(err)
	}
}

func TestRecordShapeMatchesThePlan(t *testing.T) {
	s, p := newStore(t, t0)
	_ = s.Add(Grant{ID: "y-1", Scope: ScopeTab, Project: "p", Conversation: "c", CreatedAt: t0})
	b, _ := os.ReadFile(p)
	var raw struct {
		V      int              `json:"v"`
		Grants []map[string]any `json:"grants"`
	}
	if err := json.Unmarshal(b, &raw); err != nil || raw.V != 1 || len(raw.Grants) != 1 {
		t.Fatalf("shape: %s %v", b, err)
	}
	for _, k := range []string{"id", "scope", "project", "conversation", "created_at", "expires_at", "until_i_leave", "publishing", "ended_at", "end_reason"} {
		if _, ok := raw.Grants[0][k]; !ok {
			t.Errorf("record lacks %q: %s", k, b)
		}
	}
	pub := raw.Grants[0]["publishing"].(map[string]any)
	if pub["on"] != false {
		t.Errorf("publishing must default to off: %v", pub)
	}
}

// Mutant killers (security review of YO-1): each test below fails against a
// specific plausible bug in timedgrant.go.

func TestPublishingEndsAtItsOwnDeadlineWhileGrantIsLive(t *testing.T) {
	g := Grant{ID: "y-7", Scope: ScopeTab, CreatedAt: t0, // no grant expiry: live until ended
		Publishing: Publishing{On: true, ExpiresAt: ptr(t0.Add(time.Hour)), ConfirmedAt: ptr(t0)}}
	if !g.PublishingActive(t0.Add(59*time.Minute), time.Time{}) {
		t.Fatal("publishing must be active before its own deadline")
	}
	if g.PublishingActive(t0.Add(time.Hour), time.Time{}) {
		t.Fatal("publishing must end at its own deadline")
	}
	if g.PublishingActive(t0.Add(2*time.Hour), time.Time{}) {
		t.Fatal("publishing must stay off past its own deadline while the grant is live")
	}
}

func TestBeatBoundaryIsExactlyBeatWindow(t *testing.T) {
	g := Grant{ID: "y-8", Scope: ScopeTab, CreatedAt: t0, UntilILeave: true}
	beat := t0.Add(time.Minute)
	if ok, _ := g.Status(beat.Add(BeatWindow-time.Nanosecond), beat); !ok {
		t.Fatal("just inside the beat window must be active")
	}
	ok, why := g.Status(beat.Add(BeatWindow), beat)
	if ok || why != EndOwnerLeft {
		t.Fatalf("exactly last beat + %v must be ended (%q), got active=%v reason=%q", BeatWindow, EndOwnerLeft, ok, why)
	}
}

func TestNewerSchemaRefusedAtVersionTwo(t *testing.T) {
	s, p := newStore(t, t0)
	newer := []byte(`{"v": 2, "grants": []}`)
	if err := os.WriteFile(p, newer, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.Add(Grant{ID: "y-1", Scope: ScopeTab, CreatedAt: t0}); !errors.Is(err, ErrNewerSchema) {
		t.Fatalf("Add at v=2 = %v, want ErrNewerSchema", err)
	}
	if got, _ := os.ReadFile(p); string(got) != string(newer) {
		t.Fatalf("a v=2 file was rewritten: %s", got)
	}
}

func TestEndAllRefusesAnUnknownReasonAndWritesNothing(t *testing.T) {
	s, p := newStore(t, t0)
	if err := s.Add(Grant{ID: "y-1", Scope: ScopeTab, CreatedAt: t0}); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(p)
	if err := s.EndAll("because"); err == nil {
		t.Fatal("EndAll must refuse an unknown reason")
	}
	if after, _ := os.ReadFile(p); string(after) != string(before) {
		t.Fatalf("a refused EndAll changed the record:\n%s", after)
	}
}

func TestEndedRecordWithEmptyReasonIsNeverActive(t *testing.T) {
	g := Grant{ID: "y-9", Scope: ScopeTab, CreatedAt: t0, EndedAt: ptr(t0.Add(time.Minute))}
	ok, why := g.Status(t0.Add(time.Second), time.Time{})
	if ok {
		t.Fatal("an ended record with an empty reason must read as off")
	}
	if why == "" {
		t.Fatal("an ended record must still name a reason")
	}
}
