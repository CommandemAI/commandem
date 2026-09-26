package agents

import (
	"testing"
	"time"
)

// TestContinuityReasonWireValues pins each constant's literal wire string.
// These values may end up in receipts/manifests per tasks 4-5 of mission
// m-b78d462e, so an accidental rename of the string (not just the Go
// identifier) must fail this test.
func TestContinuityReasonWireValues(t *testing.T) {
	cases := []struct {
		reason ContinuityReason
		want   string
	}{
		{ContinuityNone, "none"},
		{ContinuityFork, "fork"},
		{ContinuityAgentSwitch, "agent_switch"},
		{ContinuityModeFlip, "mode_flip"},
		{ContinuityModelSwitch, "model_switch"},
		{ContinuityProfileSwitch, "profile_switch"},
		{ContinuityCompaction, "compaction"},
	}
	for _, c := range cases {
		if string(c.reason) != c.want {
			t.Errorf("wire value changed: got %q, want %q", string(c.reason), c.want)
		}
	}
}

// TestContinuityReasonValidAndAll guards against silent drift between the
// constant set and AllContinuityReasons()/Valid(): every defined constant must validate,
// an unknown value must not, and AllContinuityReasons() must return exactly the defined set.
func TestContinuityReasonValidAndAll(t *testing.T) {
	all := AllContinuityReasons()
	want := []ContinuityReason{
		ContinuityNone, ContinuityFork, ContinuityAgentSwitch, ContinuityModeFlip,
		ContinuityModelSwitch, ContinuityProfileSwitch, ContinuityCompaction,
	}
	if len(all) != len(want) {
		t.Fatalf("AllContinuityReasons() length = %d, want %d (%+v)", len(all), len(want), all)
	}
	for _, r := range want {
		found := false
		for _, got := range all {
			if got == r {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("AllContinuityReasons() missing %q", r)
		}
		if !r.Valid() {
			t.Errorf("%q.Valid() = false, want true", r)
		}
	}
	if ContinuityReason("bogus").Valid() {
		t.Error(`ContinuityReason("bogus").Valid() = true, want false`)
	}
}

// TestEffectiveContinuityReason exercises the one decision Chat()/
// ChatViaAgent() make on their own (Fork), the caller-supplied hint path
// (mode/agent/model/profile switches -- decided in Swift, arriving via
// ContinuityHint), and the honesty floor: an invalid/garbage hint (an
// older/newer app skew) must never be trusted, and a plain same-session
// resume with no hint must resolve to ContinuityNone, never a guessed reset.
func TestEffectiveContinuityReason(t *testing.T) {
	cases := []struct {
		name string
		opts ChatOpts
		want ContinuityReason
	}{
		{
			name: "fork wins regardless of any hint",
			opts: ChatOpts{Fork: true, ResumeID: "sess-1", ContinuityHint: ContinuityModeFlip},
			want: ContinuityFork,
		},
		{
			name: "fork requires a resume id (a bare fork flag with nothing to fork from is not a fork)",
			opts: ChatOpts{Fork: true, ResumeID: ""},
			want: ContinuityNone,
		},
		{
			name: "a valid caller hint is trusted",
			opts: ChatOpts{ResumeID: "sess-1", ContinuityHint: ContinuityAgentSwitch},
			want: ContinuityAgentSwitch,
		},
		{
			name: "each wired hint class round-trips",
			opts: ChatOpts{ResumeID: "sess-1", ContinuityHint: ContinuityModelSwitch},
			want: ContinuityModelSwitch,
		},
		{
			name: "profile switch hint round-trips",
			opts: ChatOpts{ResumeID: "sess-1", ContinuityHint: ContinuityProfileSwitch},
			want: ContinuityProfileSwitch,
		},
		{
			name: "an invalid hint (app/binary skew, a typo) is dropped, never trusted",
			opts: ChatOpts{ResumeID: "sess-1", ContinuityHint: ContinuityReason("some_future_class")},
			want: ContinuityNone,
		},
		{
			name: "no hint on an ordinary resume is None, not a guess",
			opts: ChatOpts{ResumeID: "sess-1"},
			want: ContinuityNone,
		},
		{
			name: "a fresh session (no resume, no hint) is None",
			opts: ChatOpts{},
			want: ContinuityNone,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := effectiveContinuityReason(c.opts); got != c.want {
				t.Errorf("effectiveContinuityReason(%+v) = %q, want %q", c.opts, got, c.want)
			}
		})
	}
}

// TestContinuityWireValue pins the wire-omission mapping: ContinuityNone (a
// real, non-empty enum literal, "none") must map to "" so ChatEvent's
// `omitempty` drops it from the wire on the common continuous case, while
// every other reason rides through unchanged.
func TestContinuityWireValue(t *testing.T) {
	if got := continuityWireValue(ContinuityNone); got != "" {
		t.Errorf("continuityWireValue(ContinuityNone) = %q, want empty", got)
	}
	for _, r := range AllContinuityReasons() {
		if r == ContinuityNone {
			continue
		}
		if got := continuityWireValue(r); got != r {
			t.Errorf("continuityWireValue(%q) = %q, want unchanged", r, got)
		}
	}
}

func TestContinuityObservationManifestCursorAndReceiptRetention(t *testing.T) {
	session := "continuity-ledger-test"
	_ = TakeContinuityForReceipt(session)
	t.Cleanup(func() { _ = TakeContinuityForReceipt(session) })

	first := time.Date(2026, 9, 25, 12, 0, 0, 0, time.UTC)
	RecordContinuityObservation(session, ContinuityNone, first)
	RecordContinuityObservation(session, ContinuityReason("future"), first)
	RecordContinuityObservation(session, ContinuityCompaction, first)
	claimed := ClaimContinuityForManifest(session)
	if len(claimed) != 1 || claimed[0].Reason != ContinuityCompaction || !claimed[0].ObservedAt.Equal(first) {
		t.Fatalf("first manifest claim = %+v", claimed)
	}
	if again := ClaimContinuityForManifest(session); len(again) != 0 {
		t.Fatalf("manifest claim repeated evidence: %+v", again)
	}
	second := first.Add(time.Minute)
	RecordContinuityObservation(session, ContinuityModelSwitch, second)
	claimed = ClaimContinuityForManifest(session)
	if len(claimed) != 1 || claimed[0].Reason != ContinuityModelSwitch {
		t.Fatalf("second manifest claim = %+v", claimed)
	}
	all := TakeContinuityForReceipt(session)
	if len(all) != 2 || all[0].Reason != ContinuityCompaction || all[1].Reason != ContinuityModelSwitch {
		t.Fatalf("receipt evidence = %+v", all)
	}
	if left := TakeContinuityForReceipt(session); len(left) != 0 {
		t.Fatalf("receipt take did not release state: %+v", left)
	}
}
