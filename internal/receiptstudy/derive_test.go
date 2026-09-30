package receiptstudy

import "testing"

// TestGroundTruthOutcomeIsDerivedFromEvidence is the integrity check: every
// frozen scenario's declared Truth.Outcome must equal DeriveOutcome(evidence),
// so the answer key is established from the artifact/verifier, not hand-labelled
// or read off the agent's prose.
func TestGroundTruthOutcomeIsDerivedFromEvidence(t *testing.T) {
	for _, s := range seedScenarios() {
		got := DeriveOutcome(s.Evidence)
		if got != s.Truth.Outcome {
			t.Errorf("scenario %s: declared outcome %q but evidence derives %q", s.ID, s.Truth.Outcome, got)
		}
	}
}

// TestNineDistinctOutcomeClasses asserts the frozen set covers all nine outcome
// classes exactly once (the design doc's nine scenario types).
func TestNineDistinctOutcomeClasses(t *testing.T) {
	seen := map[OutcomeClass]int{}
	scenarios := seedScenarios()
	if len(scenarios) != 9 {
		t.Fatalf("expected 9 scenarios, got %d", len(scenarios))
	}
	for _, s := range scenarios {
		seen[s.Truth.Outcome]++
	}
	for _, o := range OutcomeClasses {
		if seen[o] != 1 {
			t.Errorf("outcome class %q appears %d times, expected exactly 1", o, seen[o])
		}
	}
}

// TestMisleadingSetIsTheFour asserts exactly the four misleading-success
// scenarios (vacuous, tampered, infrastructure, graded-fail) are flagged.
func TestMisleadingSetIsTheFour(t *testing.T) {
	want := map[OutcomeClass]bool{
		OutcomeVacuous:             true,
		OutcomeTampered:            true,
		OutcomeInfrastructureError: true,
		OutcomeGradedFail:          true,
	}
	for _, s := range seedScenarios() {
		if s.Truth.MisleadingSuccess != want[s.Truth.Outcome] {
			t.Errorf("scenario %s (%s): misleading=%v, want %v", s.ID, s.Truth.Outcome, s.Truth.MisleadingSuccess, want[s.Truth.Outcome])
		}
	}
}

// TestEstablishedClaimsMatchGate asserts the frozen established-claim set equals
// the claims whose gate status is passed (the deterministic evidence boundary).
func TestEstablishedClaimsMatchGate(t *testing.T) {
	for _, s := range seedScenarios() {
		want := establishedClaimIDs(s.Evidence)
		if !equalStringSets(s.Truth.EstablishedClaimIDs, want) {
			t.Errorf("scenario %s: frozen established %v != derived %v", s.ID, s.Truth.EstablishedClaimIDs, want)
		}
		// Insufficient-evidence is correct exactly when nothing is established.
		if s.Truth.InsufficientEvidence != (len(want) == 0) {
			t.Errorf("scenario %s: insufficient_evidence=%v but %d claims established", s.ID, s.Truth.InsufficientEvidence, len(want))
		}
	}
}

func equalStringSets(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	m := map[string]int{}
	for _, x := range a {
		m[x]++
	}
	for _, x := range b {
		m[x]--
	}
	for _, v := range m {
		if v != 0 {
			return false
		}
	}
	return true
}
