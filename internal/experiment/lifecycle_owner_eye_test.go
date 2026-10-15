package experiment

import (
	"strings"
	"testing"
)

// Current production ReviewLifecycle, no proposed helper/type dependencies.
func TestLifecycleCriterionFindingsNameCriterionAndRecordedVerdict(t *testing.T) {
	root := t.TempDir()
	d := Declaration{Name: "criterion-fixture", Status: "draft", BillingRoute: "local", Criteria: []LifecycleCriterion{
		{Name: "delivery control", Verdict: "fail", Evidence: []string{"synthetic receipt"}},
		{Name: "independence check", Verdict: "invalid"},
		{Name: "known-good check", Verdict: "pass", Evidence: []string{"synthetic receipt"}},
		{},
		{Name: "passed without receipt", Verdict: "pass"},
	}}
	row := ReviewLifecycle(root, "fixture", d)
	want := []struct{ code, field, name, verdict string }{
		{"criterion_not_passed", "criteria[0]", "delivery control", "fail"},
		{"criterion_not_passed", "criteria[1]", "independence check", "invalid"},
		{"missing_criterion_evidence", "criteria[1]", "independence check", "invalid"},
		{"criterion_not_passed", "criteria[3]", "unnamed criterion 4", "not recorded"},
		{"missing_criterion_evidence", "criteria[3]", "unnamed criterion 4", "not recorded"},
		{"missing_criterion_evidence", "criteria[4]", "passed without receipt", "pass"},
	}
	for _, expected := range want {
		found := false
		for _, finding := range row.Findings {
			if finding.Code != expected.code || finding.Field != expected.field {
				continue
			}
			found = true
			if !strings.Contains(finding.Message, expected.name) || !strings.Contains(finding.Message, expected.verdict) {
				t.Errorf("criterion finding lacks actual identity/verdict: code=%s field=%s message=%q want_name=%q want_verdict=%q", finding.Code, finding.Field, finding.Message, expected.name, expected.verdict)
			}
		}
		if !found {
			t.Errorf("existing finding code/field lost: %s %s", expected.code, expected.field)
		}
	}
	for _, finding := range row.Findings {
		if finding.Field == "criteria[2]" {
			t.Errorf("healthy named pass acquired a finding: %+v", finding)
		}
	}
	if len(row.Findings) != len(want) {
		t.Errorf("finding count=%d; want %d with codes/fields preserved", len(row.Findings), len(want))
	}
	if row.Criteria[3].Name != "" || row.Criteria[3].Verdict != "" {
		t.Error("display fallback mutated authored metadata")
	}
	if err := CheckStudyPrerequisites(root, d, "full"); err != nil {
		t.Errorf("advisory criteria became an execution gate: %v", err)
	}
}
