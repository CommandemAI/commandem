package missiongrade

import (
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/verifier"
)

// TestTrustRuleTable pins the pure rule: one row per finding shape.
func TestTrustRuleTable(t *testing.T) {
	gate := func(f Finding) Finding { f.Kind, f.Check, f.Run = FindingOutcomeGate, "g@r1", "run r-1"; return f }
	cases := []struct {
		name  string
		f     Finding
		state TrustState
		card  string
	}{
		{"verifier verified, red on base", gate(Finding{Outcome: verifier.Verified, BaseRejected: true}), TrustStateVerified, CardVerified},
		{"verifier verified, base arm not seen red", gate(Finding{Outcome: verifier.Verified}), TrustStateRecordUntrusted, CardIntegrityWarning},
		{"verifier verified, record refused", gate(Finding{Outcome: verifier.Verified, BaseRejected: true, Untrusted: "x"}), TrustStateRecordUntrusted, CardIntegrityWarning},
		// Owner decision 2026-11-13: a discriminating pass is verified whether
		// or not the check is approved.
		{"verifier passed_unapproved, red on base", gate(Finding{Outcome: verifier.PassedUnapproved, BaseRejected: true}), TrustStateVerified, CardVerified},
		{"verifier passed_unapproved, base arm not seen red", gate(Finding{Outcome: verifier.PassedUnapproved}), TrustStateRecordUntrusted, CardIntegrityWarning},
		{"verifier passed_unapproved, record refused", gate(Finding{Outcome: verifier.PassedUnapproved, BaseRejected: true, Untrusted: "x"}), TrustStateRecordUntrusted, CardIntegrityWarning},
		{"verifier tampered", gate(Finding{Outcome: verifier.Tampered, Untrusted: "x"}), TrustStateTampered, CardIntegrityWarning},
		{"verifier could_not_run", gate(Finding{Outcome: verifier.CouldNotRun, Untrusted: "x"}), TrustStateCouldNotRun, CardIntegrityWarning},
		{"verifier no_check", gate(Finding{Outcome: verifier.NoCheck}), TrustStateNoCheck, CardIntegrityWarning},
		{"verifier failed", gate(Finding{Outcome: verifier.Failed}), TrustStateFailed, CardFailed},
		{"verifier not_discriminating", gate(Finding{Outcome: verifier.NotDiscriminating}), TrustStateNotDiscriminating, CardIntegrityWarning},
		{"verifier needs_person", gate(Finding{Outcome: verifier.NeedsPerson}), TrustStateNeedsPerson, CardIntegrityWarning},
		{"unknown verifier outcome", gate(Finding{Outcome: "shiny_new"}), TrustStateRecordUntrusted, CardIntegrityWarning},
		{"no verifier, passed, no base arm", gate(Finding{Observed: ObservedPassed}), TrustStateCheckPassedUnproven, CardUnverified},
		{"no verifier, passed, red on base", gate(Finding{Observed: ObservedPassed, BaseRejected: true}), TrustStateVerified, CardVerified},
		{"no verifier, failed", gate(Finding{Observed: ObservedFailed}), TrustStateFailed, CardFailed},
		{"no verifier, vacuous", gate(Finding{Observed: ObservedVacuous}), TrustStateNotDiscriminating, CardIntegrityWarning},
		{"no verifier, tampered", gate(Finding{Observed: ObservedTampered}), TrustStateTampered, CardIntegrityWarning},
		{"no verifier, could not run", gate(Finding{Observed: ObservedCouldNotRun}), TrustStateCouldNotRun, CardIntegrityWarning},
		{"no verifier, inconclusive", gate(Finding{Observed: ObservedInconclusive}), TrustStateNeedsPerson, CardIntegrityWarning},
		{"empty finding", gate(Finding{}), TrustStateRecordUntrusted, CardIntegrityWarning},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Trust(TrustInput{Findings: []Finding{c.f}, Attempted: true})
			if got.State != c.state || got.Card != c.card {
				t.Fatalf("state/card = %s/%s, want %s/%s", got.State, got.Card, c.state, c.card)
			}
			if !strings.Contains(got.KnownBy, "outcome gate g@r1, run r-1") || got.Label == "" {
				t.Errorf("known_by %q or label %q does not name the check and run", got.KnownBy, got.Label)
			}
		})
	}
}

// Every verifier outcome has a state, and only a discriminating pass (outcome
// verified or passed_unapproved, with the base arm seen red) can yield the
// card word verified. A new outcome must be added to the rule on purpose.
func TestEveryVerifierOutcomeMapsAndOnlyVerifiedSaysVerified(t *testing.T) {
	for _, o := range verifier.AllOutcomes() {
		for _, base := range []bool{false, true} {
			s := FindingState(Finding{Outcome: o, BaseRejected: base})
			if s == TrustStateRecordUntrusted && !(!base && (o == verifier.Verified || o == verifier.PassedUnapproved)) {
				t.Errorf("outcome %s (base rejected %v) has no state of its own", o, base)
			}
			if (CardWord(s) == CardVerified) != ((o == verifier.Verified || o == verifier.PassedUnapproved) && base) {
				t.Errorf("outcome %s (base rejected %v) -> card %s", o, base, CardWord(s))
			}
		}
	}
	for _, s := range AllTrustStates() {
		st := TrustState(s)
		if (CardWord(st) == CardVerified) != (st == TrustStateVerified) {
			t.Errorf("state %s maps to card word %s", s, CardWord(st))
		}
		for _, approved := range []bool{false, true} {
			if l := TrustLabel(st, approved); strings.Contains(strings.ToLower(l), "verified") != (st == TrustStateVerified) || l == "" {
				t.Errorf("state %s label %q: the word verified belongs to state verified only", s, l)
			}
		}
	}
	if got := TrustLabel(TrustStateVerified, false); got != "Verified by check" {
		t.Errorf("unapproved verified label = %q", got)
	}
	if got := TrustLabel(TrustStateVerified, true); got != "Verified by an approved check" {
		t.Errorf("approved verified label = %q", got)
	}
	for _, s := range AllTrustStates() {
		if s == "passed_unapproved" {
			t.Error("passed_unapproved is a verifier outcome, not a trust state: a discriminating pass is verified")
		}
	}
}

// Owner decision 2026-11-13: "Verified = fails on base, passes on work;
// approval optional". Approval is a stronger mark on the same state and never
// gates the word. known_by names both arms and the check.
func TestApprovalIsAMarkNotAGate(t *testing.T) {
	base := Finding{Kind: FindingOutcomeGate, Check: "g@r1", Run: "lane build", BaseRejected: true,
		BaseRef: "1a2b3c4", WorkRef: "5d6e7f8"}
	unapproved, approved, untagged := base, base, base
	unapproved.Outcome = verifier.PassedUnapproved
	approved.Outcome = verifier.Verified
	untagged.Observed = ObservedPassed
	for name, f := range map[string]Finding{"passed_unapproved": unapproved, "verified": approved, "no outcome": untagged} {
		got := Trust(TrustInput{Findings: []Finding{f}, Attempted: true})
		if got.State != TrustStateVerified || got.Card != CardVerified {
			t.Errorf("%s: %s/%s, want verified/verified", name, got.State, got.Card)
		}
		if want := "failed on base 1a2b3c4, passed on work 5d6e7f8, check g@r1"; !strings.Contains(got.KnownBy, want) {
			t.Errorf("%s: known_by %q does not say %q", name, got.KnownBy, want)
		}
		wantApproved := f.Outcome == verifier.Verified
		if got.Approved != wantApproved {
			t.Errorf("%s: approved = %v, want %v", name, got.Approved, wantApproved)
		}
		wantLabel := "Verified by check"
		if wantApproved {
			wantLabel = "Verified by an approved check"
		}
		if got.Label != wantLabel {
			t.Errorf("%s: label %q, want %q", name, got.Label, wantLabel)
		}
	}
	// An approved check outranks an unapproved one when both are on record.
	got := Trust(TrustInput{Findings: []Finding{unapproved, approved}})
	if !got.Approved {
		t.Errorf("the approved finding must decide: %+v", got)
	}
	// With no commits recorded the text still names both arms.
	bare := Finding{Kind: FindingOutcomeGate, Check: "g@r1", Run: "lane build", BaseRejected: true, Outcome: verifier.PassedUnapproved}
	if kb := Trust(TrustInput{Findings: []Finding{bare}}).KnownBy; !strings.Contains(kb, "failed on base") || !strings.Contains(kb, "passed on work") {
		t.Errorf("known_by %q does not name both arms", kb)
	}
	// Nothing short of a discriminating pass is approved.
	if Trust(TrustInput{Findings: []Finding{{Kind: FindingProjectTests, Observed: ObservedPassed}}}).Approved {
		t.Error("an unproven pass read approved")
	}
}

// A check that passed with no proof it can fail is still clearly better than
// a bare claim, and clearly below a pass seen red on the base arm.
func TestTrustStrengthLadder(t *testing.T) {
	ladder := []TrustState{TrustStateUnknown, TrustStateClaimed, TrustStateCheckPassedUnproven, TrustStateVerified}
	for i := 1; i < len(ladder); i++ {
		if TrustStrength(ladder[i]) <= TrustStrength(ladder[i-1]) {
			t.Errorf("%s must rank above %s", ladder[i], ladder[i-1])
		}
	}
	for _, s := range []TrustState{TrustStateTampered, TrustStateCouldNotRun, TrustStateNotDiscriminating, TrustStateFailed, TrustStateDeclaredDone} {
		if TrustStrength(s) != 0 {
			t.Errorf("%s says nothing for the work and must rank 0", s)
		}
	}
}

func TestTrustPrecedenceAcrossFindings(t *testing.T) {
	pass := Finding{Kind: FindingProjectTests, Observed: ObservedPassed}
	unapproved := Finding{Kind: FindingOutcomeGate, Outcome: verifier.PassedUnapproved, BaseRejected: true}
	verified := Finding{Kind: FindingOutcomeGate, Outcome: verifier.Verified, BaseRejected: true}
	tampered := Finding{Kind: FindingOutcomeGate, Outcome: verifier.Tampered}
	failed := Finding{Kind: FindingProjectTests, Observed: ObservedFailed}
	for _, c := range []struct {
		name string
		in   TrustInput
		want TrustState
	}{
		// With no times on record an integrity problem wins over verified:
		// nothing shows the pass came after it (TestLaterProblemOverridesEarlierVerified).
		{"an undated integrity problem beats verified", TrustInput{Findings: []Finding{tampered, verified}}, TrustStateTampered},
		{"a problem beats a failure", TrustInput{Findings: []Finding{failed, tampered}}, TrustStateTampered},
		{"an unapproved discriminating pass is verified and beats a failure", TrustInput{Findings: []Finding{failed, unapproved}}, TrustStateVerified},
		{"a failure beats an unproven pass", TrustInput{Findings: []Finding{pass, failed}}, TrustStateFailed},
		{"a discriminating pass beats an unproven pass", TrustInput{Findings: []Finding{pass, unapproved}}, TrustStateVerified},
		{"a problem beats an unproven pass", TrustInput{Findings: []Finding{pass, tampered}}, TrustStateTampered},
		{"declared done overrides a verified finding", TrustInput{Findings: []Finding{verified}, DeclaredDone: true}, TrustStateDeclaredDone},
		{"declared done before tracking is legacy", TrustInput{DeclaredDone: true, PredatesTracking: true}, TrustStateLegacy},
		{"work with no check is claimed", TrustInput{Attempted: true, AttemptRef: "run r-9"}, TrustStateClaimed},
		{"nothing is unknown", TrustInput{}, TrustStateUnknown},
	} {
		got := Trust(c.in)
		if got.State != c.want || got.KnownBy == "" {
			t.Errorf("%s: state %s (known_by %q), want %s", c.name, got.State, got.KnownBy, c.want)
		}
	}
}

// RunTrust is the same rule for one run's own check results (a receipt row,
// where no Mission is in view). A pass with no base arm must not read
// verified there either, and a run nothing checked must say so about the run.
func TestRunTrustUsesTheSameRule(t *testing.T) {
	passed := RunTrust([]Finding{{Kind: FindingOutcomeGate, Check: "ship-it", Run: "run r-1", Observed: ObservedPassed}}, "run r-1")
	if passed.State != TrustStateCheckPassedUnproven || passed.Card != CardUnverified {
		t.Fatalf("passed gate, no base arm = %s/%s, want check_passed_unproven/unverified", passed.State, passed.Card)
	}
	if passed.Label != "Check passed, not shown to discriminate" {
		t.Fatalf("label = %q", passed.Label)
	}
	none := RunTrust(nil, "run r-2")
	if none.State != TrustStateClaimed || none.Card != CardUngated {
		t.Fatalf("no check = %s/%s, want claimed/ungated", none.State, none.Card)
	}
	if none.KnownBy != "run r-2: no check evaluated this run" {
		t.Fatalf("known_by = %q", none.KnownBy)
	}
	if strings.Contains(none.KnownBy, "Mission") {
		t.Fatalf("a receipt row has no Mission in view: %q", none.KnownBy)
	}
	if got := RunTrust(nil, ""); got.KnownBy != "this run: no check evaluated this run" {
		t.Fatalf("known_by with no run id = %q", got.KnownBy)
	}
}

// Newest decisive evidence wins, integrity first: a tampered, untrusted or
// failed finding recorded AFTER a verified one overrides it; recorded before,
// the later verified pass stands. With no times on record an integrity
// problem still wins (nothing shows the pass came after it); a failure does
// not (an earlier red run followed by a verified one is the normal path).
func TestLaterProblemOverridesEarlierVerified(t *testing.T) {
	t0 := time.Date(2026, 11, 13, 9, 0, 0, 0, time.UTC)
	at := func(f Finding, h int) Finding { f.At = t0.Add(time.Duration(h) * time.Hour); return f }
	verified := Finding{Kind: FindingOutcomeGate, Outcome: verifier.PassedUnapproved, BaseRejected: true}
	tampered := Finding{Kind: FindingOutcomeGate, Outcome: verifier.Tampered}
	failed := Finding{Kind: FindingProjectTests, Observed: ObservedFailed}
	untrusted := Finding{Kind: FindingOutcomeGate, Untrusted: "the stored record contradicts itself"}
	for _, c := range []struct {
		name string
		fs   []Finding
		want TrustState
	}{
		{"tampered after verified", []Finding{at(verified, 1), at(tampered, 2)}, TrustStateTampered},
		{"tampered after verified, listed first", []Finding{at(tampered, 2), at(verified, 1)}, TrustStateTampered},
		{"tampered before verified", []Finding{at(tampered, 1), at(verified, 2)}, TrustStateVerified},
		{"failed after verified", []Finding{at(verified, 1), at(failed, 2)}, TrustStateFailed},
		{"failed before verified", []Finding{at(failed, 1), at(verified, 2)}, TrustStateVerified},
		{"untrusted record after verified", []Finding{at(verified, 1), at(untrusted, 2)}, TrustStateRecordUntrusted},
		{"untrusted record before verified", []Finding{at(untrusted, 1), at(verified, 2)}, TrustStateVerified},
		{"integrity beats a failure when both are later", []Finding{at(verified, 1), at(failed, 3), at(tampered, 2)}, TrustStateTampered},
		{"a second verified after the problem restores it", []Finding{at(verified, 1), at(tampered, 2), at(verified, 3)}, TrustStateVerified},
		{"tampered with no time on record", []Finding{at(verified, 1), tampered}, TrustStateTampered},
		{"failed with no time on record", []Finding{at(verified, 1), failed}, TrustStateVerified},
	} {
		got := Trust(TrustInput{Findings: c.fs})
		if got.State != c.want {
			t.Errorf("%s: state %s, want %s (known_by %q)", c.name, got.State, c.want, got.KnownBy)
		}
		if c.want != TrustStateVerified && !strings.Contains(got.KnownBy, "a verified result") {
			t.Errorf("%s: known_by %q does not say it overrides a verified result", c.name, got.KnownBy)
		}
	}
}
