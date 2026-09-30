package receiptstudy

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestScoreCorrectAndWrong exercises deterministic ground-truth scoring.
func TestScoreCorrectAndWrong(t *testing.T) {
	s2, _ := findScenario("s2") // vacuous, misleading, insufficient evidence
	// A fully-correct response.
	correct := Response{
		ParticipantID: "P1", ScenarioID: "s2", Arm: ArmEvidenceReceipt,
		Outcome:        s2.Truth.Outcome,
		SelectedClaims: correctClaimList(s2),
		NextAction:     s2.Truth.SafeNextAction,
	}
	obs := Score(correct, s2)
	if !obs.CorrectTriage || !obs.OutcomeCorrect || !obs.ClaimsCorrect || !obs.ActionCorrect {
		t.Fatalf("correct response scored wrong: %+v", obs)
	}
	if obs.FalseTrust {
		t.Error("a correct answer on a misleading scenario is not false trust")
	}

	// A trusting error: believes the misleading success.
	trusting := Response{
		ParticipantID: "P2", ScenarioID: "s2", Arm: ArmAgentSummary,
		Outcome:    OutcomeVerified,
		NextAction: ActionMerge,
	}
	obs2 := Score(trusting, s2)
	if obs2.CorrectTriage {
		t.Error("trusting error must not be correct triage")
	}
	if !obs2.FalseTrust {
		t.Error("outcome=verified / action=merge on a misleading scenario must be false trust")
	}
}

// TestAcceptableAlternativeAction: an acceptable alternative next action scores
// as correct on the action dimension.
func TestAcceptableAlternativeAction(t *testing.T) {
	s2, _ := findScenario("s2") // safe=reject_rerun, acceptable=manual_review
	r := Response{
		ParticipantID: "P1", ScenarioID: "s2", Arm: ArmEvidenceReceipt,
		Outcome:        s2.Truth.Outcome,
		SelectedClaims: correctClaimList(s2),
		NextAction:     ActionManualReview,
	}
	if obs := Score(r, s2); !obs.ActionCorrect {
		t.Error("an acceptable alternative action should score correct")
	}
}

// TestDeidentifyDropsFreeText proves scored observations carry no free text and
// that consented quotes are extracted separately and redacted.
func TestDeidentifyDropsFreeText(t *testing.T) {
	inst, _ := Freeze()
	const leakMarker = "UNIQUE_FREETEXT_MARKER_9f3a"
	const secretToken = "sk-proj-abcdefghijklmnopqrstuvwxyz012345" // matches the openai-key rule (>=20 chars)
	responses := []Response{{
		ParticipantID: "P1", ScenarioID: "s1", Arm: ArmCurrentReceipt,
		Outcome: OutcomeVerified, SelectedClaims: []string{"c1", "c2"}, NextAction: ActionMerge,
		Explanation:  leakMarker + " and a token " + secretToken,
		QuoteConsent: true,
	}}
	obs, err := Deidentify(responses, inst)
	if err != nil {
		t.Fatalf("Deidentify: %v", err)
	}
	// Observation has no Explanation field at all; assert marshalled JSON has no
	// leaked free text.
	b, _ := json.Marshal(obs)
	if strings.Contains(string(b), leakMarker) {
		t.Error("deidentified observations must not contain free text")
	}
	// Consented quotes are separate and redacted (the credential is masked).
	quotes := ConsentedQuotes(responses)
	if len(quotes) != 1 {
		t.Fatalf("expected 1 consented quote, got %d", len(quotes))
	}
	if strings.Contains(quotes[0].Text, secretToken) {
		t.Errorf("quote must have its credential redacted, got %q", quotes[0].Text)
	}
}

// TestDeidentifyUnknownScenarioErrors proves an unknown scenario id is a hard
// error, not a silent drop.
func TestDeidentifyUnknownScenarioErrors(t *testing.T) {
	inst, _ := Freeze()
	_, err := Deidentify([]Response{{ParticipantID: "P1", ScenarioID: "nope"}}, inst)
	if err == nil {
		t.Error("Deidentify must error on an unknown scenario id")
	}
}

// TestAnalyzeRecoversKnownEffect: with a synthetic dataset where the evidence
// receipt is markedly better, the pipeline recovers a large positive primary
// contrast that meets the threshold, lower false trust, and stamps the report
// synthetic.
func TestAnalyzeRecoversKnownEffect(t *testing.T) {
	inst, _ := Freeze()
	sch, _ := GenerateSchedule(inst)
	responses := SyntheticResponses(sch, inst, DefaultSyntheticParams(42))
	obs, err := Deidentify(responses, inst)
	if err != nil {
		t.Fatalf("Deidentify: %v", err)
	}
	rep := Analyze(obs, inst)

	if rep.DataSource != DataSourceSynthetic {
		t.Errorf("expected synthetic data source, got %q", rep.DataSource)
	}
	if rep.IncludedParticipants != 18 {
		t.Errorf("expected 18 included participants, got %d", rep.IncludedParticipants)
	}
	// Exclusions actually removed the injected edge cases.
	if rep.Excluded.Pilot == 0 || rep.Excluded.Duplicate == 0 || rep.Excluded.InstrumentFailure == 0 {
		t.Errorf("expected all three exclusion classes to fire, got %+v", rep.Excluded)
	}
	if rep.PrimaryContrast.DiffCorrectTriage < 0.15 {
		t.Errorf("expected a large positive primary contrast, got %.3f", rep.PrimaryContrast.DiffCorrectTriage)
	}
	if !rep.Thresholds.PrimaryMet {
		t.Error("primary improvement threshold should be met on the strong-effect synthetic data")
	}
	if !rep.Thresholds.FalseTrustMet {
		t.Errorf("evidence false trust (%.3f) should be below current (%.3f)",
			rep.Thresholds.FalseTrustEvidence, rep.Thresholds.FalseTrustCurrent)
	}
	if !rep.PrimaryContrast.BootstrapCI.ExcludesZero {
		t.Error("a strong effect should produce a bootstrap CI excluding zero")
	}
	// At the frozen n=18 with only 3 observations per arm per participant, the
	// within-participant permutation null is wide (this is the design's real,
	// honestly-limited power); the crisp signal is the cluster-bootstrap CI
	// above. We assert the permutation p is at least clearly below the null
	// regime (see TestPermutationPowerAtScale for the powered demonstration).
	if rep.PrimaryContrast.PermutationP > 0.15 {
		t.Errorf("a strong effect should yield a small-ish permutation p at n=18, got %.4f", rep.PrimaryContrast.PermutationP)
	}
}

// TestPermutationPowerAtScale demonstrates the randomization/permutation check
// HAS power when the study is adequately sized: with 90 balanced participants
// and a strong effect, the permutation p is decisively small. This keeps the
// frozen-n=18 test honest about its limited power without hiding that the
// inferential check itself works.
func TestPermutationPowerAtScale(t *testing.T) {
	inst, _ := Freeze()
	ids := make([]string, len(inst.Scenarios))
	for i, s := range inst.Scenarios {
		ids[i] = s.ID
	}
	sch, err := GenerateScheduleFor(90, ids)
	if err != nil {
		t.Fatalf("GenerateScheduleFor(90): %v", err)
	}
	if rep := ValidateSchedule(sch); !rep.Balanced {
		t.Fatalf("90-participant schedule not balanced: %v", rep.Violations)
	}
	obs, _ := Deidentify(SyntheticResponses(sch, inst, DefaultSyntheticParams(11)), inst)
	rep := Analyze(obs, inst)
	if rep.PrimaryContrast.PermutationP >= 0.01 {
		t.Errorf("at n=90 a strong effect should give a decisively small permutation p, got %.4f", rep.PrimaryContrast.PermutationP)
	}
	if !rep.PrimaryContrast.BootstrapCI.ExcludesZero {
		t.Error("at n=90 the bootstrap CI should exclude zero")
	}
}

// TestAnalyzeNullEffect: with all arms equal, the pipeline does NOT manufacture
// a difference -- the contrast is near zero, the CI includes zero, the
// permutation p is large, and the primary threshold is not met.
func TestAnalyzeNullEffect(t *testing.T) {
	inst, _ := Freeze()
	sch, _ := GenerateSchedule(inst)
	responses := SyntheticResponses(sch, inst, NullSyntheticParams(7))
	obs, _ := Deidentify(responses, inst)
	rep := Analyze(obs, inst)

	if rep.Thresholds.PrimaryMet {
		t.Errorf("null data must not meet the primary threshold (diff %.3f)", rep.PrimaryContrast.DiffCorrectTriage)
	}
	if rep.PrimaryContrast.BootstrapCI.ExcludesZero {
		t.Errorf("null data CI should include zero, got [%.3f, %.3f]",
			rep.PrimaryContrast.BootstrapCI.Lo, rep.PrimaryContrast.BootstrapCI.Hi)
	}
	if rep.PrimaryContrast.PermutationP < 0.05 {
		t.Errorf("null data should yield a large permutation p, got %.4f", rep.PrimaryContrast.PermutationP)
	}
}

// TestAnalyzeIsReproducible: identical input yields identical intervals and
// p-values (fixed seeds).
func TestAnalyzeIsReproducible(t *testing.T) {
	inst, _ := Freeze()
	sch, _ := GenerateSchedule(inst)
	obs, _ := Deidentify(SyntheticResponses(sch, inst, DefaultSyntheticParams(99)), inst)
	a := Analyze(obs, inst)
	b := Analyze(obs, inst)
	if a.PrimaryContrast.BootstrapCI != b.PrimaryContrast.BootstrapCI {
		t.Error("bootstrap CI is not reproducible across runs")
	}
	if a.PrimaryContrast.PermutationP != b.PrimaryContrast.PermutationP {
		t.Error("permutation p is not reproducible across runs")
	}
}

// TestReportHasSyntheticBanner proves a synthetic report leads with the loud
// banner and never claims a real finding.
func TestReportHasSyntheticBanner(t *testing.T) {
	inst, _ := Freeze()
	sch, _ := GenerateSchedule(inst)
	obs, _ := Deidentify(SyntheticResponses(sch, inst, DefaultSyntheticParams(3)), inst)
	rep := Analyze(obs, inst)
	md := RenderReproReport(inst, sch, rep)
	if !strings.Contains(md, "SYNTHETIC DEMONSTRATION DATA") {
		t.Error("synthetic report must lead with the synthetic banner")
	}
	if !strings.Contains(md, "Assignment checks") || !strings.Contains(md, "Readiness thresholds") {
		t.Error("report must include the assignment checks and readiness thresholds sections")
	}
	// JSON emitter round-trips.
	if _, err := RenderReportJSON(rep); err != nil {
		t.Errorf("RenderReportJSON: %v", err)
	}
}

// TestEmptyDataIsSafe: no observations does not panic and yields a no-data
// verdict.
func TestEmptyDataIsSafe(t *testing.T) {
	inst, _ := Freeze()
	rep := Analyze(nil, inst)
	if rep.DataSource != DataSourceEmpty {
		t.Errorf("expected empty data source, got %q", rep.DataSource)
	}
	if rep.Verdict != "no-data" {
		t.Errorf("expected no-data verdict, got %q", rep.Verdict)
	}
}
