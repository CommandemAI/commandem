package experiment

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLifecycleFindingPaidWithoutPreregistration(t *testing.T) {
	root, good := completeLifecycleFixture(t)
	bad := good
	bad.PreregPath = ""
	assertLifecycleFindingPair(t, root, bad, good, FindingPaidWithoutPreregistration)
}

func TestLifecycleFindingPaidWithoutOwnerApproval(t *testing.T) {
	root, good := completeLifecycleFixture(t)
	bad := good
	bad.OwnerApproval = nil
	assertLifecycleFindingPair(t, root, bad, good, FindingPaidWithoutOwnerApproval)
}

func TestLifecycleFindingSpendNearCap(t *testing.T) {
	root, good := completeLifecycleFixture(t)
	good.SpendUSD = lifecycleTestMoney(79)
	bad := good
	bad.SpendUSD = lifecycleTestMoney(80)
	assertLifecycleFindingPair(t, root, bad, good, FindingSpendNearCap)
}

func TestLifecycleFindingDoneWithoutResults(t *testing.T) {
	root, good := completeLifecycleFixture(t)
	good.Status = "done"
	good.ResultsPaths = []string{"results.md"}
	if err := os.WriteFile(filepath.Join(root, "results.md"), []byte("Synthetic negative scientific result.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	bad := good
	bad.ResultsPaths = nil
	assertLifecycleFindingPair(t, root, bad, good, FindingDoneWithoutResults)
}

// Compute both production ReviewLifecycle outcomes before asserting either, so
// an omission run still delivers the healthy opposite as well as the negative.
func assertLifecycleFindingPair(t *testing.T, root string, bad, good Declaration, code string) {
	t.Helper()
	negative := ReviewLifecycle(root, "fixture", bad)
	control := ReviewLifecycle(root, "fixture", good)
	negativeHas, controlHas := lifecycleHasFinding(negative.Findings, code), lifecycleHasFinding(control.Findings, code)
	t.Logf("LIFECYCLE_FINDING_CONTROL code=%s negative=%t healthy=%t", code, negativeHas, controlHas)
	if !negativeHas {
		t.Errorf("production ReviewLifecycle omitted required finding %s", code)
	}
	if controlHas {
		t.Errorf("healthy opposite incorrectly received finding %s", code)
	}
}

func completeLifecycleFixture(t *testing.T) (string, Declaration) {
	t.Helper()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "prereg.md"), []byte("Synthetic fixture: known-good and known-bad controls; no provider execution.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return root, Declaration{Name: "synthetic-study", LifecycleOnly: true, Status: "draft", StatusSource: "synthetic fixture",
		MissionID: "m-00000001", PreregPath: "prereg.md", Models: []string{"synthetic-model-id"}, ModelSource: "declared fixture",
		BillingRoute: "api_credits", CapUSD: lifecycleTestMoney(100), SpendUSD: lifecycleTestMoney(10), SpendSource: "reported", SpendEvidence: []string{"synthetic fixture"},
		OwnerApproval: &OwnerApproval{Date: "2026-10-15", Quote: "Proceed with this synthetic fixture sample.", Scope: "Fixture sample only; no real execution.", Source: "synthetic fixture"}}
}

func lifecycleTestMoney(value float64) *float64 { return &value }

func lifecycleHasFinding(findings []LifecycleFinding, code string) bool {
	for _, finding := range findings {
		if finding.Code == code {
			return true
		}
	}
	return false
}
