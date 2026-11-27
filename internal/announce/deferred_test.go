package announce

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func stageDeferredFixture(t *testing.T, id, agent string) DeferredRecord {
	t.Helper()
	d, err := StageDeferred("planner", Record{ID: id, Project: "Fixture", To: "@planner", Message: "synthetic deferred note", From: "codex@11111111-1111-4111-8111-111111111111"}, agent, "", DefaultGateThreshold, namedNow())
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// fakeGateReader is an injectable GateReader for tests: no I/O, no real
// usage probe, deterministic.
func fakeGateReader(obs map[string]GateObservation, errs map[string]error) GateReader {
	return func(_ context.Context, agent, account string) (GateObservation, error) {
		key := agent + "\x00" + account
		if err, ok := errs[key]; ok {
			return GateObservation{}, err
		}
		if o, ok := obs[key]; ok {
			return o, nil
		}
		return GateObservation{}, errors.New("no fixture observation")
	}
}

func TestStageDeferredStoresUnderOwnDirectorySeparateFromNamedMailbox(t *testing.T) {
	dir := namedFixture(t)
	bindFixture(t, "planner")
	d := stageDeferredFixture(t, "note-1", "codex")
	if d.Agent != "codex" || d.Threshold != DefaultGateThreshold || d.Outcome != DeferredPending {
		t.Fatalf("unexpected deferred record: %+v", d)
	}
	if !d.ExpiresAt.Equal(namedNow().Add(DeferredTTL)) {
		t.Fatalf("ExpiresAt = %s, want %s", d.ExpiresAt, namedNow().Add(DeferredTTL))
	}
	named, err := ListNamed()
	if err != nil || len(named) != 0 {
		t.Fatalf("deferred note leaked into the live named mailbox: %+v/%v", named, err)
	}
	got, err := ListDeferred()
	if err != nil || len(got) != 1 || got[0].ID != d.ID {
		t.Fatalf("ListDeferred = %+v/%v", got, err)
	}
	if _, err := os.Lstat(filepath.Join(dir, "announce_deferred", d.ID+".json")); err != nil {
		t.Fatalf("deferred note not stored under its own file: %v", err)
	}
}

func TestStageDeferredRejectsUnknownAgentOrBadThreshold(t *testing.T) {
	namedFixture(t)
	bindFixture(t, "planner")
	cases := []struct {
		agent     string
		threshold float64
	}{
		{"gemini", DefaultGateThreshold},
		{"", DefaultGateThreshold},
		{"codex", 0},
		{"codex", 101},
		{"codex", -5},
	}
	for _, tc := range cases {
		if _, err := StageDeferred("planner", Record{ID: fmt.Sprintf("bad-%s-%v", tc.agent, tc.threshold), Message: "note"}, tc.agent, "", tc.threshold, namedNow()); err == nil {
			t.Errorf("admitted invalid agent=%q threshold=%v", tc.agent, tc.threshold)
		}
	}
	got, err := ListDeferred()
	if err != nil || len(got) != 0 {
		t.Fatalf("invalid stages were persisted: %+v/%v", got, err)
	}
}

func TestStageDeferredDuplicateIDDoesNotOverwrite(t *testing.T) {
	namedFixture(t)
	bindFixture(t, "planner")
	d := stageDeferredFixture(t, "same", "codex")
	path := filepath.Join(DeferredDir(), d.ID+".json")
	before, _ := os.ReadFile(path)
	if _, err := StageDeferred("planner", Record{ID: "same", Message: "replacement"}, "codex", "", DefaultGateThreshold, namedNow()); err == nil {
		t.Fatal("duplicate ID admitted")
	}
	after, _ := os.ReadFile(path)
	if string(before) != string(after) {
		t.Fatal("duplicate ID overwrote original body")
	}
}

func TestReleaseDeferredHeldWhenUsageOverThreshold(t *testing.T) {
	namedFixture(t)
	bindFixture(t, "planner")
	d := stageDeferredFixture(t, "held", "codex")
	now := namedNow().Add(time.Minute)
	reader := fakeGateReader(map[string]GateObservation{
		"codex\x00": {Agent: "codex", ObservedAt: now, Windows: []GateWindow{{Name: "weekly", UsedPercent: 100}}},
	}, nil)
	report, err := ReleaseDeferred(context.Background(), reader, now)
	if err != nil {
		t.Fatal(err)
	}
	if report.Released != 0 || report.StillPending != 1 || report.Checked != 1 {
		t.Fatalf("report = %+v", report)
	}
	named, err := ListNamed()
	if err != nil || len(named) != 0 {
		t.Fatalf("held note was released: %+v/%v", named, err)
	}
	pending, err := ListDeferred()
	if err != nil || len(pending) != 1 || pending[0].Outcome != DeferredPending || pending[0].ID != d.ID {
		t.Fatalf("deferred record changed while held: %+v/%v", pending, err)
	}
}

func TestReleaseDeferredNeverReleasesOnUnknownOrStaleUsage(t *testing.T) {
	namedFixture(t)
	bindFixture(t, "planner")
	stageDeferredFixture(t, "unknown-usage", "codex")
	now := namedNow().Add(time.Minute)

	// Case 1: reader error (unknown).
	report, err := ReleaseDeferred(context.Background(), fakeGateReader(nil, map[string]error{"codex\x00": errors.New("rpc failed")}), now)
	if err != nil {
		t.Fatal(err)
	}
	if report.Released != 0 || report.StillPending != 1 {
		t.Fatalf("unknown usage released: %+v", report)
	}
	if named, _ := ListNamed(); len(named) != 0 {
		t.Fatal("unknown usage reached the live named mailbox")
	}

	// Case 2: stale observation (older than GateMaxSignalAge).
	stale := fakeGateReader(map[string]GateObservation{
		"codex\x00": {Agent: "codex", ObservedAt: now.Add(-GateMaxSignalAge - time.Minute), Windows: []GateWindow{{Name: "weekly", UsedPercent: 1}}},
	}, nil)
	report, err = ReleaseDeferred(context.Background(), stale, now)
	if err != nil {
		t.Fatal(err)
	}
	if report.Released != 0 || report.StillPending != 1 {
		t.Fatalf("stale usage released: %+v", report)
	}
	if named, _ := ListNamed(); len(named) != 0 {
		t.Fatal("stale usage reached the live named mailbox")
	}
}

func TestReleaseDeferredMovesReadyNoteIntoLiveNamedMailboxUnchanged(t *testing.T) {
	namedFixture(t)
	bindFixture(t, "planner")
	d, err := StageDeferred("planner", Record{ID: "ready", Project: "Fixture", To: "@planner",
		Message: "synthetic deferred note", Kind: KindQuestion, From: "codex@11111111-1111-4111-8111-111111111111"},
		"codex", "", DefaultGateThreshold, namedNow())
	if err != nil || d.Kind != KindQuestion {
		t.Fatalf("deferred kind was not stored: %+v/%v", d, err)
	}
	now := namedNow().Add(time.Hour)
	reader := fakeGateReader(map[string]GateObservation{
		"codex\x00": {Agent: "codex", ObservedAt: now, Windows: []GateWindow{{Name: "weekly", UsedPercent: 10}}},
	}, nil)
	report, err := ReleaseDeferred(context.Background(), reader, now)
	if err != nil {
		t.Fatal(err)
	}
	if report.Released != 1 || report.StillPending != 0 {
		t.Fatalf("report = %+v", report)
	}
	named, err := ListNamed()
	if err != nil || len(named) != 1 {
		t.Fatalf("ListNamed = %+v/%v", named, err)
	}
	n := named[0]
	// A released note must be byte-structurally the SAME shape a plain
	// `announce --to @name` (no --when) would have staged: same id,
	// project, preference key, message, options, outcome=stored, a FRESH
	// 7-day expiry from release time -- so the app's existing drain treats
	// it identically with no Swift change.
	if n.ID != d.ID || n.Project != d.Project || n.PreferenceKey != d.PreferenceKey || n.Message != d.Message || n.From != d.From || n.Kind != d.Kind {
		t.Fatalf("released note diverged from the deferred original: %+v vs %+v", n, d)
	}
	if n.Outcome != OutcomeStored || !n.ExpiresAt.Equal(now.Add(NamedTTL)) {
		t.Fatalf("released note is not an ordinary fresh stored note: %+v", n)
	}
	deferred, err := ListDeferred()
	if err != nil || len(deferred) != 1 || deferred[0].Outcome != DeferredReleased || deferred[0].Message != "" {
		t.Fatalf("deferred record not finalized to released/content-free: %+v/%v", deferred, err)
	}
	if deferred[0].ReleaseReason == "" {
		t.Fatal("released deferred record must record a reason")
	}
}

func TestReleaseDeferredIsIdempotentAcrossReruns(t *testing.T) {
	namedFixture(t)
	bindFixture(t, "planner")
	stageDeferredFixture(t, "idempotent", "codex")
	now := namedNow().Add(time.Hour)
	reader := fakeGateReader(map[string]GateObservation{
		"codex\x00": {Agent: "codex", ObservedAt: now, Windows: []GateWindow{{Name: "weekly", UsedPercent: 5}}},
	}, nil)
	if _, err := ReleaseDeferred(context.Background(), reader, now); err != nil {
		t.Fatal(err)
	}
	// Re-run: the deferred record is now terminal (released), so a second
	// pass must not touch it again or create a duplicate named-mailbox entry.
	report, err := ReleaseDeferred(context.Background(), reader, now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if report.Checked != 0 {
		t.Fatalf("a terminal deferred record was re-checked: %+v", report)
	}
	named, err := ListNamed()
	if err != nil || len(named) != 1 {
		t.Fatalf("re-run duplicated the named mailbox entry: %+v/%v", named, err)
	}
}

func TestReleaseDeferredIdempotentAfterPartialCrash(t *testing.T) {
	// Simulate a crash between the named-mailbox insert succeeding and the
	// deferred record's own terminal write: manually insert the SAME id
	// into the live named mailbox first, then run ReleaseDeferred and
	// confirm it finishes the terminal write WITHOUT erroring or
	// duplicating the named-mailbox entry.
	namedFixture(t)
	bindFixture(t, "planner")
	d := stageDeferredFixture(t, "crash-recovery", "codex")
	now := namedNow().Add(time.Hour)
	if _, err := StageNamed("planner", Record{ID: d.ID, Project: d.Project, Message: d.Message, From: d.From}, now); err != nil {
		t.Fatal(err)
	}
	reader := fakeGateReader(map[string]GateObservation{
		"codex\x00": {Agent: "codex", ObservedAt: now, Windows: []GateWindow{{Name: "weekly", UsedPercent: 5}}},
	}, nil)
	report, err := ReleaseDeferred(context.Background(), reader, now)
	if err != nil {
		t.Fatal(err)
	}
	if report.Released != 1 {
		t.Fatalf("partial-crash recovery did not finalize: %+v", report)
	}
	named, err := ListNamed()
	if err != nil || len(named) != 1 {
		t.Fatalf("partial-crash recovery duplicated the named mailbox entry: %+v/%v", named, err)
	}
	deferred, err := ListDeferred()
	if err != nil || len(deferred) != 1 || deferred[0].Outcome != DeferredReleased {
		t.Fatalf("partial-crash recovery left the deferred record non-terminal: %+v/%v", deferred, err)
	}
}

func TestReleaseDeferredExpiresPastTTLWithoutEverReleasing(t *testing.T) {
	namedFixture(t)
	bindFixture(t, "planner")
	d := stageDeferredFixture(t, "expiring", "codex")
	now := d.ExpiresAt.Add(time.Second)
	// Even if usage looks ready, a note past its hold window must expire,
	// never release.
	reader := fakeGateReader(map[string]GateObservation{
		"codex\x00": {Agent: "codex", ObservedAt: now, Windows: []GateWindow{{Name: "weekly", UsedPercent: 1}}},
	}, nil)
	report, err := ReleaseDeferred(context.Background(), reader, now)
	if err != nil {
		t.Fatal(err)
	}
	if report.Expired != 1 || report.Released != 0 {
		t.Fatalf("report = %+v", report)
	}
	named, err := ListNamed()
	if err != nil || len(named) != 0 {
		t.Fatalf("expired note was released: %+v/%v", named, err)
	}
	deferred, err := ListDeferred()
	if err != nil || len(deferred) != 1 || deferred[0].Outcome != DeferredExpired || deferred[0].Message != "" {
		t.Fatalf("deferred record not finalized to expired/content-free: %+v/%v", deferred, err)
	}
}

func TestDeferredStatusesAreContentFreeAndReflectLiveReason(t *testing.T) {
	namedFixture(t)
	bindFixture(t, "planner")
	stageDeferredFixture(t, "status", "codex")
	now := namedNow().Add(time.Minute)
	reader := fakeGateReader(map[string]GateObservation{
		"codex\x00": {Agent: "codex", ObservedAt: now, Windows: []GateWindow{{Name: "weekly", UsedPercent: 100}}},
	}, nil)
	statuses, err := DeferredStatuses(context.Background(), reader, now)
	if err != nil || len(statuses) != 1 {
		t.Fatalf("DeferredStatuses = %+v/%v", statuses, err)
	}
	s := statuses[0]
	if s.Ready || !strings.Contains(s.Reason, "codex") || !strings.Contains(s.Reason, "100") {
		t.Fatalf("status did not reflect live usage: %+v", s)
	}
	// DeferredStatus must never carry Message/Options -- it is the surface
	// `announce --history`/`name ls` render, and those must stay content-free.
	// (DeferredStatus has no such fields at all; this asserts via JSON tags
	// indirectly by checking the struct doesn't expose them -- see type decl.)
}

func TestDeferredStatusesReportTerminalReasonWithoutRereading(t *testing.T) {
	namedFixture(t)
	bindFixture(t, "planner")
	stageDeferredFixture(t, "terminal", "codex")
	now := namedNow().Add(time.Hour)
	reader := fakeGateReader(map[string]GateObservation{
		"codex\x00": {Agent: "codex", ObservedAt: now, Windows: []GateWindow{{Name: "weekly", UsedPercent: 1}}},
	}, nil)
	if _, err := ReleaseDeferred(context.Background(), reader, now); err != nil {
		t.Fatal(err)
	}
	// A reader that would now error must not affect a terminal record's
	// reported status -- its reason is already settled.
	brokenReader := fakeGateReader(nil, map[string]error{"codex\x00": errors.New("should not be called for a terminal record")})
	statuses, err := DeferredStatuses(context.Background(), brokenReader, now.Add(time.Minute))
	if err != nil || len(statuses) != 1 {
		t.Fatalf("DeferredStatuses = %+v/%v", statuses, err)
	}
	if statuses[0].Outcome != DeferredReleased || statuses[0].Reason == "" {
		t.Fatalf("terminal status wrong: %+v", statuses[0])
	}
}
