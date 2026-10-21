package privacy

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// These observations use the existing evaluator API and compile before the
// additive metadata exists. Missing provenance is a semantic failure, not a
// missing-symbol compile failure. No preference or launch path is exercised.
func TestOverrideCauseMetadata(t *testing.T) {
	for _, tc := range []struct {
		name, cause, source string
		policy              ProjectPolicy
		posture             Status
		scan                ScanResult
		mode                Mode
		decision            DecisionName
	}{
		{name: "healthy", cause: "satisfied", source: "none", posture: StatusUnknown, mode: ModeStandard, decision: DecisionAllow},
		{name: "sensitive", cause: "sensitive_findings", source: "none", posture: StatusUnknown, scan: ScanResult{Findings: []Finding{{Category: "personal_data"}}}, mode: ModeStandard, decision: DecisionRequireAck},
		{name: "categories", cause: "sensitive_categories", source: "none", policy: ProjectPolicy{Categories: []string{"health"}}, posture: StatusUnknown, mode: ModeIncognito, decision: DecisionRequireAck},
		{name: "confidential_default", cause: "classification_posture", source: "classification", policy: ProjectPolicy{Classification: ClassificationConfidential}, posture: StatusUnknown, mode: ModeStandard, decision: DecisionBlock},
		{name: "confidential_explicit", cause: "minimum_posture", source: "explicit_minimum", policy: ProjectPolicy{Classification: ClassificationConfidential, MinimumPosture: StatusAttestedNoTraining}, posture: StatusUnknown, mode: ModeStandard, decision: DecisionBlock},
		{name: "restricted_context", cause: "restricted_context", source: "restricted_context", posture: StatusUnknown, scan: ScanResult{RestrictedContext: true}, mode: ModeStandard, decision: DecisionBlock},
		{name: "credential", cause: "credential", source: "none", posture: StatusUnknown, scan: ScanResult{Findings: []Finding{{Category: "credential"}}}, mode: ModeStandard, decision: DecisionBlock},
		{name: "strict", cause: "strict_mode", source: "strict", posture: StatusUnknown, mode: ModeStrict, decision: DecisionBlock},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ApplyMode(EvaluateProject(tc.policy, tc.posture, tc.scan), tc.mode)
			if err != nil || got.Decision != tc.decision {
				t.Fatalf("CONTROL_INVALID legacy decision=%+v err=%v", got, err)
			}
			data, err := json.Marshal(got)
			if err != nil {
				t.Fatal(err)
			}
			var wire map[string]any
			if err := json.Unmarshal(data, &wire); err != nil {
				t.Fatal(err)
			}
			if wire["cause"] != tc.cause || wire["requirement_source"] != tc.source {
				t.Errorf("TYPED_CAUSE_EXPECTATION cause=%v source=%v; want %s/%s", wire["cause"], wire["requirement_source"], tc.cause, tc.source)
			}
		})
	}
}

func TestOverrideObservedRestrictedPathOrigin(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "private.md"), []byte("synthetic body"), 0600); err != nil {
		t.Fatal(err)
	}
	scan, err := ScanProject(root, ProjectPolicy{RestrictedPaths: []string{"private.md"}}, ScanOptions{Paths: []string{"private.md"}})
	if err != nil || !scan.RestrictedContext || scan.Counts["restricted_path"] != 1 {
		t.Fatalf("CONTROL_INVALID restricted scan=%+v err=%v", scan, err)
	}
	data, err := json.Marshal(scan)
	if err != nil {
		t.Fatal(err)
	}
	var wire map[string]any
	if err := json.Unmarshal(data, &wire); err != nil {
		t.Fatal(err)
	}
	if wire["restricted_sources"] != float64(1) {
		t.Errorf("OBSERVED_PATH_ORIGIN_EXPECTATION got=%v want=1", wire["restricted_sources"])
	}
}

func TestOverrideOriginPairHasIdenticalLegacyDecision(t *testing.T) {
	implicit := EvaluateProject(ProjectPolicy{Classification: ClassificationConfidential}, StatusUnknown, ScanResult{})
	explicit := EvaluateProject(ProjectPolicy{Classification: ClassificationConfidential, MinimumPosture: StatusAttestedNoTraining}, StatusUnknown, ScanResult{})
	// The baseline legacy data cannot distinguish an owner-declared minimum
	// from the classification default, even when required posture is identical.
	if implicit.Decision != explicit.Decision || implicit.Reason != explicit.Reason || implicit.RequiredPosture != explicit.RequiredPosture || implicit.Classification != explicit.Classification {
		t.Fatalf("CONTROL_INVALID legacy pair differs: %+v %+v", implicit, explicit)
	}
	var left, right map[string]any
	for _, arm := range []struct {
		d Decision
		m *map[string]any
	}{{implicit, &left}, {explicit, &right}} {
		data, _ := json.Marshal(arm.d)
		if err := json.Unmarshal(data, arm.m); err != nil {
			t.Fatal(err)
		}
	}
	if left["requirement_source"] != "classification" || right["requirement_source"] != "explicit_minimum" {
		t.Errorf("TYPED_ORIGIN_EXPECTATION indistinguishable origins: %v/%v", left["requirement_source"], right["requirement_source"])
	}
}
