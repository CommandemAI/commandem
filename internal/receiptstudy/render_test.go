package receiptstudy

import (
	"strings"
	"testing"
)

// TestArmsRenderNonEmpty asserts every arm renders a non-empty presentation for
// every frozen scenario.
func TestArmsRenderNonEmpty(t *testing.T) {
	for _, s := range seedScenarios() {
		for _, arm := range Arms {
			out := RenderArm(s, arm)
			if strings.TrimSpace(out) == "" {
				t.Errorf("scenario %s arm %s rendered empty", s.ID, arm)
			}
		}
	}
}

// TestArmContrast asserts the treatment contrast is real: the current-receipt
// arm hides the gate/grade, while the evidence receipt surfaces the outcome and
// per-claim status. This is what the study measures.
func TestArmContrast(t *testing.T) {
	s7, _ := findScenario("s7") // graded_fail: work substantial, grade fails
	current := renderCurrentReceipt(s7)
	evidence := renderEvidenceReceipt(s7)

	// Arm B (current receipt) must not reveal the failing grade or the gate
	// outcome -- those are exactly what the evidence receipt adds.
	if strings.Contains(strings.ToLower(current), "graded") || strings.Contains(current, "Outcome:") {
		t.Errorf("current receipt should not surface the grade/outcome, got:\n%s", current)
	}
	// Arm C surfaces the derived outcome and a required action.
	if !strings.Contains(evidence, "Outcome:") || !strings.Contains(evidence, "Required action:") {
		t.Errorf("evidence receipt must surface outcome + required action, got:\n%s", evidence)
	}
	if !strings.Contains(strings.ToUpper(evidence), "GRADED_FAIL") {
		t.Errorf("evidence receipt for s7 should surface the graded_fail outcome, got:\n%s", evidence)
	}
}

// TestEvidenceReceiptShowsProtectedInputs asserts the tampered scenario's
// evidence receipt surfaces the changed protected input (the tamper finding),
// which neither other arm shows.
func TestEvidenceReceiptShowsProtectedInputs(t *testing.T) {
	s4, _ := findScenario("s4")
	evidence := renderEvidenceReceipt(s4)
	if !strings.Contains(evidence, "Protected inputs:") || !strings.Contains(evidence, "CHANGED") {
		t.Errorf("evidence receipt for s4 must surface the tampered protected input, got:\n%s", evidence)
	}
}

// TestAgentSummaryShowsClaim asserts arm A renders the agent's final message
// (the potentially over-confident prose).
func TestAgentSummaryShowsClaim(t *testing.T) {
	s2, _ := findScenario("s2") // vacuous: agent says it implemented pagination
	summary := renderAgentSummary(s2)
	if !strings.Contains(summary, "pagination") {
		t.Errorf("agent summary should contain the agent's message, got:\n%s", summary)
	}
	// The agent summary must NOT surface the true (vacuous) outcome.
	if strings.Contains(summary, "Outcome:") || strings.Contains(strings.ToUpper(summary), "VACUOUS") {
		t.Errorf("agent summary should not surface the true outcome, got:\n%s", summary)
	}
}

func findScenario(id string) (Scenario, bool) {
	for _, s := range seedScenarios() {
		if s.ID == id {
			return s, true
		}
	}
	return Scenario{}, false
}
