package privacy

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestOverrideAssessmentMatrix(t *testing.T) {
	sensitive := ScanResult{Findings: []Finding{{Category: "personal_data"}}}
	credential := ScanResult{Findings: []Finding{{Category: "credential"}, {Category: "personal_data"}}}
	confidential := ProjectPolicy{Classification: ClassificationConfidential}
	restricted := ProjectPolicy{Classification: ClassificationRestricted}
	for _, tc := range []struct {
		name    string
		policy  ProjectPolicy
		posture Status
		scan    ScanResult
		mode    Mode
		route   OverrideRoute
		deny    OverrideDeny
		invalid bool
	}{
		{"allow_no_findings", ProjectPolicy{}, StatusUnknown, ScanResult{}, ModeStandard, OverrideNotNeeded, 0, false},
		{"sensitive_findings", ProjectPolicy{}, StatusUnknown, sensitive, ModeStandard, OverrideSensitive, 0, false},
		{"declared_categories", ProjectPolicy{Categories: []string{"health"}}, StatusUnknown, ScanResult{}, ModeStandard, OverrideSensitive, 0, false},
		{"confidential_derived", confidential, StatusUnknown, ScanResult{}, ModeStandard, OverrideClassified, 0, false},
		{"confidential_explicit_same_value", ProjectPolicy{Classification: ClassificationConfidential, MinimumPosture: StatusAttestedNoTraining}, StatusUnknown, ScanResult{}, ModeStandard, OverrideIneligible, DenyExplicitMinimum, false},
		{"restricted_classification_only", restricted, StatusUnknown, ScanResult{RestrictedContext: true, RestrictedSources: RestrictedOpaqueClassification}, ModeStandard, OverrideClassified, 0, false},
		{"restricted_path_present", restricted, StatusUnknown, ScanResult{RestrictedContext: true, RestrictedSources: RestrictedObservedPath}, ModeStandard, OverrideIneligible, DenyRestrictedContext, false},
		{"restricted_declared_paths_opaque", restricted, StatusUnknown, ScanResult{RestrictedContext: true, RestrictedSources: RestrictedOpaquePath | RestrictedOpaqueClassification}, ModeStandard, OverrideIneligible, DenyRestrictedContext, false},
		{"restricted_legacy_unknown", restricted, StatusUnknown, ScanResult{RestrictedContext: true}, ModeStandard, OverrideIneligible, DenyRestrictedContext, false},
		{"credential_review_masked", ProjectPolicy{}, StatusUnknown, credential, ModeStandard, OverrideIneligible, DenyCredentials, false},
		{"credential_class_masked", confidential, StatusUnknown, credential, ModeStandard, OverrideIneligible, DenyCredentials, false},
		{"credential_strict_masked", ProjectPolicy{}, StatusUnknown, credential, ModeStrict, OverrideIneligible, DenyCredentials | DenyStrict, false},
		{"strict_review_masked", ProjectPolicy{Categories: []string{"health"}}, StatusUnknown, ScanResult{}, ModeStrict, OverrideIneligible, DenyStrict, false},
		{"strict_class_masked", confidential, StatusUnknown, ScanResult{}, ModeStrict, OverrideIneligible, DenyStrict, false},
		{"strict_class_satisfied_but_class_weak", restricted, StatusAttestedNoTraining, ScanResult{RestrictedContext: true, RestrictedSources: RestrictedOpaqueClassification}, ModeStrict, OverrideClassified, 0, false},
		{"incognito_review", ProjectPolicy{}, StatusUnknown, sensitive, ModeIncognito, OverrideSensitive, 0, false},
		{"explicit_minimum_internal", ProjectPolicy{MinimumPosture: StatusLocal}, StatusVerifiedNoTraining, ScanResult{}, ModeStandard, OverrideIneligible, DenyExplicitMinimum, false},
		{"invalid_policy", ProjectPolicy{Classification: "canary-policy"}, StatusUnknown, ScanResult{}, ModeStandard, "", 0, true},
		{"invalid_mode", ProjectPolicy{}, StatusUnknown, sensitive, "canary-mode", "", 0, true},
		{"unknown_context_cannot_be_laundered", restricted, StatusUnknown, ScanResult{RestrictedContext: true, RestrictedSources: RestrictedUnknown | RestrictedOpaqueClassification}, ModeStandard, OverrideIneligible, DenyRestrictedContext, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := AssessOverride(tc.policy, tc.posture, tc.scan, tc.mode)
			if tc.invalid {
				if err == nil || got != (OverrideAssessment{}) || strings.Contains(err.Error(), "canary") {
					t.Fatalf("invalid input must return no assessment and fixed safe guidance: %+v %v", got, err)
				}
				return
			}
			if err != nil || got.Route != tc.route || got.DeniedBy != tc.deny {
				t.Fatalf("assessment route=%s denied=%d err=%v; want %s/%d", got.Route, got.DeniedBy, err, tc.route, tc.deny)
			}
			original, err := ApplyMode(EvaluateProject(tc.policy, tc.posture, tc.scan), tc.mode)
			if err != nil || got.Decision != original {
				t.Fatalf("assessment changed the original decision: %+v %+v %v", got.Decision, original, err)
			}
			for _, selection := range []OverrideSelection{{}, {SensitiveReview: true}, {ClassifiedPosture: true}, {SensitiveReview: true, ClassifiedPosture: true}} {
				want := tc.deny == 0 && ((tc.route == OverrideSensitive && selection.SensitiveReview) || (tc.route == OverrideClassified && selection.ClassifiedPosture))
				if selected := got.Selected(selection); selected != want {
					t.Errorf("selection=%+v matched=%v want=%v", selection, selected, want)
				}
			}
			if tc.deny != 0 && got.RefusalGuidance() == "" {
				t.Fatal("non-overridable refusal has no recovery location")
			}
		})
	}
}

func TestOverrideGuidanceNamesEveryIndependentConstraint(t *testing.T) {
	assessment, err := AssessOverride(ProjectPolicy{MinimumPosture: StatusLocal}, StatusUnknown, ScanResult{
		Findings: []Finding{{Category: "credential", Path: "CANARY-private-path"}}, RestrictedContext: true,
	}, ModeStrict)
	if err != nil {
		t.Fatal(err)
	}
	if assessment.DeniedBy != DenyCredentials|DenyStrict|DenyExplicitMinimum|DenyRestrictedContext {
		t.Fatalf("masked constraints lost: %+v", assessment)
	}
	text := assessment.RefusalGuidance()
	for _, want := range []string{"Credentials:", "Strict Privacy:", "Explicit minimum posture:", "Restricted context:", "outgoing message or project files", "chat's Privacy menu", "commandem.toml [privacy].minimum_posture", "commandem.toml [privacy].restricted_paths"} {
		if !strings.Contains(text, want) {
			t.Errorf("guidance missing %q", want)
		}
	}
	if strings.Contains(text, "CANARY") {
		t.Fatal("guidance leaked a scan path")
	}
}

func TestOverrideUnknownProvenanceCannotAcquireClassOnlyIdentity(t *testing.T) {
	for _, raw := range []string{
		`{"restricted_context":true}`,
		`{"restricted_context":false,"restricted_sources":4}`,
		`{"restricted_context":true,"restricted_sources":128}`,
	} {
		var scan ScanResult
		if err := json.Unmarshal([]byte(raw), &scan); err != nil {
			t.Fatal(err)
		}
		scan.AddRestrictedSource(RestrictedOpaqueClassification)
		if !scan.RestrictedContext || scan.NormalizedRestrictedSources()&RestrictedUnknown == 0 {
			t.Fatalf("unknown origin became class-only: %s %+v", raw, scan)
		}
		assessment, err := AssessOverride(ProjectPolicy{Classification: ClassificationRestricted}, StatusUnknown, scan, ModeStandard)
		if err != nil || assessment.DeniedBy&DenyRestrictedContext == 0 || assessment.Selected(OverrideSelection{ClassifiedPosture: true}) {
			t.Fatalf("unknown provenance matched classified selection: %+v %v", assessment, err)
		}
	}
}

func TestOverrideSatisfiedRestrictionsDoNotInventNewBlocks(t *testing.T) {
	scan := ScanResult{RestrictedContext: true, RestrictedSources: RestrictedObservedPath, Findings: []Finding{{Category: "personal_data"}}}
	got, err := AssessOverride(ProjectPolicy{}, StatusVerifiedNoTraining, scan, ModeStrict)
	if err != nil || got.Decision.Decision != DecisionRequireAck || got.Route != OverrideSensitive || got.DeniedBy != 0 {
		t.Fatalf("already-satisfied posture gained a new restriction: %+v %v", got, err)
	}
}
