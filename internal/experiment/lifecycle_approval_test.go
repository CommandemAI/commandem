package experiment

import (
	"strings"
	"testing"
)

// These are semantic negatives against the candidate's initial OR presence
// check. Do not replace that check until actual terminal RED is recorded.
func TestLifecyclePartialApprovalDoesNotQualifyPaidExecution(t *testing.T) {
	for _, tc := range []struct {
		name     string
		approval OwnerApproval
	}{
		{"date-only", OwnerApproval{Date: "2026-10-15"}},
		{"quote-only", OwnerApproval{Quote: "Proceed with synthetic fixture only."}},
		{"scope-only", OwnerApproval{Scope: "Not approved; recorded scope text alone is not approval."}},
		{"source-only", OwnerApproval{Source: "synthetic citation without authorization words"}},
	} {
		t.Run(tc.name, func(t *testing.T) { assertLifecycleIncompleteApproval(t, &tc.approval) })
	}
}

func TestLifecycleApprovalRequiresAllRecordedFields(t *testing.T) {
	for _, missing := range []string{"date", "quote", "scope", "source"} {
		t.Run("missing-"+missing, func(t *testing.T) {
			approval := &OwnerApproval{Date: "2026-10-15", Quote: "Proceed with synthetic fixture only.", Scope: "Synthetic sample only.", Source: "synthetic fixture"}
			switch missing {
			case "date":
				approval.Date = ""
			case "quote":
				approval.Quote = ""
			case "scope":
				approval.Scope = ""
			case "source":
				approval.Source = ""
			}
			assertLifecycleIncompleteApproval(t, approval)
		})
	}
}

func assertLifecycleIncompleteApproval(t *testing.T, incomplete *OwnerApproval) {
	t.Helper()
	root, good := completeLifecycleFixture(t)
	bad := good
	bad.OwnerApproval = incomplete
	negativeErr := CheckStudyPrerequisites(root, bad, "sample")
	controlErr := CheckStudyPrerequisites(root, good, "sample")
	negative := ReviewLifecycle(root, "fixture", bad)
	control := ReviewLifecycle(root, "fixture", good)
	negativeHas := lifecycleHasFinding(negative.Findings, FindingPaidWithoutOwnerApproval)
	controlHas := lifecycleHasFinding(control.Findings, FindingPaidWithoutOwnerApproval)
	t.Logf("LIFECYCLE_APPROVAL_CONTROL negative_refused=%t negative_finding=%t complete_allowed=%t complete_finding=%t", negativeErr != nil, negativeHas, controlErr == nil, controlHas)
	if negativeErr == nil || !strings.Contains(negativeErr.Error(), "missing_owner_approval") {
		t.Errorf("partial recorded approval qualified paid execution: %v", negativeErr)
	}
	if !negativeHas {
		t.Error("partial recorded approval omitted paid-without-approval finding")
	}
	if controlErr != nil || controlHas {
		t.Errorf("complete recorded approval failed opposite: err=%v finding=%t", controlErr, controlHas)
	}
}
