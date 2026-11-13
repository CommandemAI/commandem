package missiongrade

import (
	"strings"
	"testing"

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
		{"verifier passed_unapproved", gate(Finding{Outcome: verifier.PassedUnapproved, BaseRejected: true}), TrustStatePassedUnapproved, CardUnverified},
		{"verifier passed_unapproved, record refused", gate(Finding{Outcome: verifier.PassedUnapproved, BaseRejected: true, Untrusted: "x"}), TrustStateRecordUntrusted, CardIntegrityWarning},
		{"verifier tampered", gate(Finding{Outcome: verifier.Tampered, Untrusted: "x"}), TrustStateTampered, CardIntegrityWarning},
		{"verifier could_not_run", gate(Finding{Outcome: verifier.CouldNotRun, Untrusted: "x"}), TrustStateCouldNotRun, CardIntegrityWarning},
		{"verifier no_check", gate(Finding{Outcome: verifier.NoCheck}), TrustStateNoCheck, CardIntegrityWarning},
		{"verifier failed", gate(Finding{Outcome: verifier.Failed}), TrustStateFailed, CardFailed},
		{"verifier not_discriminating", gate(Finding{Outcome: verifier.NotDiscriminating}), TrustStateNotDiscriminating, CardIntegrityWarning},
		{"verifier needs_person", gate(Finding{Outcome: verifier.NeedsPerson}), TrustStateNeedsPerson, CardIntegrityWarning},
		{"unknown verifier outcome", gate(Finding{Outcome: "shiny_new"}), TrustStateRecordUntrusted, CardIntegrityWarning},
		{"no verifier, passed, no base arm", gate(Finding{Observed: ObservedPassed}), TrustStateCheckPassedUnproven, CardUnverified},
		{"no verifier, passed, red on base", gate(Finding{Observed: ObservedPassed, BaseRejected: true}), TrustStatePassedUnapproved, CardUnverified},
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

// Every verifier outcome has a state, and only outcome verified can yield the
// card word verified. A new outcome must be added to the rule on purpose.
func TestEveryVerifierOutcomeMapsAndOnlyVerifiedSaysVerified(t *testing.T) {
	for _, o := range verifier.AllOutcomes() {
		for _, base := range []bool{false, true} {
			s := FindingState(Finding{Outcome: o, BaseRejected: base})
			if s == TrustStateRecordUntrusted && !(!base && (o == verifier.Verified || o == verifier.PassedUnapproved)) {
				t.Errorf("outcome %s (base rejected %v) has no state of its own", o, base)
			}
			if (CardWord(s) == CardVerified) != (o == verifier.Verified && base) {
				t.Errorf("outcome %s (base rejected %v) -> card %s", o, base, CardWord(s))
			}
		}
	}
	for _, s := range AllTrustStates() {
		st := TrustState(s)
		if (CardWord(st) == CardVerified) != (st == TrustStateVerified) {
			t.Errorf("state %s maps to card word %s", s, CardWord(st))
		}
		for _, confirmed := range []bool{false, true} {
			if l := TrustLabel(st, confirmed); strings.Contains(strings.ToLower(l), "verified") != (st == TrustStateVerified) || l == "" {
				t.Errorf("state %s label %q: the word verified belongs to state verified only", s, l)
			}
		}
	}
	if TrustLabel(TrustStateVerified, false) == TrustLabel(TrustStateVerified, true) {
		t.Error("an unconfirmed approval must not read as the bare verified label")
	}
}

// A check that passed with no proof it can fail is still clearly better than
// a bare claim, and clearly below a pass seen red on the base arm.
func TestTrustStrengthLadder(t *testing.T) {
	ladder := []TrustState{TrustStateUnknown, TrustStateClaimed, TrustStateCheckPassedUnproven, TrustStatePassedUnapproved, TrustStateVerified}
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
		{"verified beats a problem", TrustInput{Findings: []Finding{tampered, verified}}, TrustStateVerified},
		{"a problem beats a failure", TrustInput{Findings: []Finding{failed, tampered}}, TrustStateTampered},
		{"a failure beats an unapproved pass", TrustInput{Findings: []Finding{unapproved, failed}}, TrustStateFailed},
		{"an unapproved pass beats an unproven pass", TrustInput{Findings: []Finding{pass, unapproved}}, TrustStatePassedUnapproved},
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
