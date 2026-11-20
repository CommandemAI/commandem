package gatecontract

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	path := filepath.Join("..", "..", "testdata", "gate", name)
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestContractFixtureHasCanonicalRevision(t *testing.T) {
	contract, err := DecodeContract(fixture(t, "contract-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	want, err := contract.ComputeRevision()
	if err != nil {
		t.Fatal(err)
	}
	if contract.Revision != want {
		t.Fatalf("fixture revision = %q, want %q", contract.Revision, want)
	}
	if issues := ValidateContract(contract); len(issues) != 0 {
		t.Fatalf("fixture validation: %v", issues)
	}
}

func TestPreflightFixtureMatchesContract(t *testing.T) {
	contract, err := DecodeContract(fixture(t, "contract-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	preflight, err := DecodePreflight(fixture(t, "preflight-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	wantSet, err := contract.CheckSetHash()
	if err != nil {
		t.Fatal(err)
	}
	wantCheck, err := contract.Claims[0].Checks[0].Hash()
	if err != nil {
		t.Fatal(err)
	}
	if preflight.CheckSetHash != wantSet || preflight.Checks[0].CheckHash != wantCheck {
		t.Fatalf("fixture hashes: check_set_hash = %q, want %q; check_hash = %q, want %q", preflight.CheckSetHash, wantSet, preflight.Checks[0].CheckHash, wantCheck)
	}
	if issues := ValidatePreflight(contract, preflight); len(issues) != 0 {
		t.Fatalf("preflight validation: %v", issues)
	}
	contract.Preflight = &preflight
	if got := contract.Readiness(preflight.FinishedAt.Add(time.Hour), 24*time.Hour); got != ReadinessPreflighted {
		t.Fatalf("readiness = %q, want %q", got, ReadinessPreflighted)
	}
}

func TestAuthoredEditMakesPreflightStale(t *testing.T) {
	contract, err := DecodeContract(fixture(t, "contract-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	preflight, err := DecodePreflight(fixture(t, "preflight-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	contract.Preflight = &preflight
	contract.Claims[0].Statement = "Edited definition of done."
	if got := contract.Readiness(preflight.FinishedAt, 24*time.Hour); got != ReadinessStale {
		t.Fatalf("readiness after edit = %q, want %q", got, ReadinessStale)
	}
	updated, err := contract.WithRevision()
	if err != nil {
		t.Fatal(err)
	}
	if updated.Preflight != nil {
		t.Fatal("WithRevision retained stale preflight evidence")
	}
}

func TestResultFixtureAndLegacyProjection(t *testing.T) {
	result, err := DecodeResult(fixture(t, "result-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	if issues := ValidateResult(result); len(issues) != 0 {
		t.Fatalf("result validation: %v", issues)
	}
	if result.Legacy != nil || result.Status != ResultPassed {
		t.Fatalf("modern result = %#v", result)
	}

	legacy, err := DecodeResult(fixture(t, "legacy-receipt.json"))
	if err != nil {
		t.Fatal(err)
	}
	if legacy.Legacy == nil {
		t.Fatal("legacy receipt was not marked legacy")
	}
	if legacy.ContractID != "legacy/unknown-contract" || legacy.Status != ResultInconclusive {
		t.Fatalf("legacy projection = %#v", legacy)
	}
	if issues := ValidateResult(legacy); len(issues) != 0 {
		t.Fatalf("legacy result validation: %v", issues)
	}
}

func TestDecodersTolerateAdditiveFieldsAndFutureVersions(t *testing.T) {
	data := fixture(t, "contract-v1.json")
	data = bytes.Replace(data, []byte(`"schema_version": 1`), []byte(`"schema_version": 2, "future_root": {"enabled": true}`), 1)
	data = bytes.Replace(data, []byte(`"goal":`), []byte(`"future_claim_policy": "strict", "goal":`), 1)
	contract, err := DecodeContract(data)
	if err != nil {
		t.Fatal(err)
	}
	if contract.SchemaVersion != 2 || contract.Goal == "" {
		t.Fatalf("future additive contract = %#v", contract)
	}
	if _, err := contract.ComputeRevision(); err == nil {
		t.Fatal("v1 canonicalizer hashed a future schema after dropping unknown fields")
	}
}

func TestPreflightIsEvidenceAboutRevisionNotPartOfRevision(t *testing.T) {
	contract, err := DecodeContract(fixture(t, "contract-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	want, err := contract.ComputeRevision()
	if err != nil {
		t.Fatal(err)
	}
	preflight, err := DecodePreflight(fixture(t, "preflight-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	contract.Preflight = &preflight
	got, err := contract.ComputeRevision()
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("attaching preflight changed revision from %q to %q", want, got)
	}
	contract.Limitations[0] = "Edited limitation."
	got, err = contract.ComputeRevision()
	if err != nil {
		t.Fatal(err)
	}
	if got == want {
		t.Fatal("authored limitation did not change revision")
	}
}

func TestPassedPreflightCannotHideFailedControl(t *testing.T) {
	contract, err := DecodeContract(fixture(t, "contract-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	preflight, err := DecodePreflight(fixture(t, "preflight-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	preflight.Checks[0].Negative.Observed = ControlGreen
	issues := ValidatePreflight(contract, preflight)
	if !hasIssue(issues, "/checks/0/negative/observed", "inconsistent") {
		t.Fatalf("missing failed-control issue in %v", issues)
	}
}

func TestValidationRejectsUnsafeAndUnlinkedChecks(t *testing.T) {
	contract, err := DecodeContract(fixture(t, "contract-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	contract.Revision = ""
	contract.Claims[0].Checks[0].EvidenceIDs = []string{"missing-evidence"}
	contract.Claims[0].Checks[0].WorkingDirectory = "../outside"
	issues := ValidateContract(contract)
	if !hasIssue(issues, "/claims/0/checks/0/evidence_ids/0", "unknown") {
		t.Fatalf("missing evidence issue in %v", issues)
	}
	if !hasIssue(issues, "/claims/0/checks/0/working_directory", "unsafe") {
		t.Fatalf("unsafe path issue in %v", issues)
	}
}

func TestLegacyHazardsRemainDistinct(t *testing.T) {
	tests := []struct {
		json string
		want ResultStatus
	}{
		{`{"tests_restored": 1}`, ResultTampered},
		{`{"vacuous_verify": true}`, ResultVacuous},
		{`{"verify_fails": 2}`, ResultRejected},
		{`{"graded": "pass"}`, ResultInconclusive},
	}
	for _, tt := range tests {
		result, err := DecodeResult([]byte(tt.json))
		if err != nil {
			t.Fatal(err)
		}
		if result.Status != tt.want {
			t.Errorf("DecodeResult(%s).Status = %q, want %q", tt.json, result.Status, tt.want)
		}
	}
}

func hasIssue(issues ValidationIssues, path, code string) bool {
	for _, issue := range issues {
		if issue.Path == path && issue.Code == code {
			return true
		}
	}
	return false
}

func TestReadinessNeedsReview(t *testing.T) {
	contract, err := DecodeContract(fixture(t, "contract-needs-review-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	if issues := ValidateContract(contract); len(issues) != 0 {
		t.Fatal(issues)
	}
	if got := contract.Readiness(time.Now(), 0); got != ReadinessNeedsReview {
		t.Fatalf("draft readiness = %s", got)
	}
	contract, err = contract.WithRevision()
	if err != nil {
		t.Fatal(err)
	}
	preflight, err := DecodePreflight(fixture(t, "preflight-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	preflight.ContractRevision = contract.Revision
	contract.Preflight = &preflight
	if issues := ValidatePreflight(contract, preflight); len(issues) != 0 {
		t.Fatal(issues)
	}
	if got := contract.Readiness(preflight.FinishedAt, 0); got != ReadinessNeedsReview {
		t.Fatalf("passing evidence readiness = %s", got)
	}
}

func TestGateReadinessMatchesVocabulary(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "contract", "vocab.json"))
	if err != nil {
		t.Fatal(err)
	}
	var shared struct {
		GateReadiness []Readiness `json:"gate_readiness"`
	}
	if err := json.Unmarshal(data, &shared); err != nil {
		t.Fatal(err)
	}
	want := []Readiness{ReadinessMissing, ReadinessDraft, ReadinessNeedsReview,
		ReadinessPreflighted, ReadinessStale, ReadinessFailed}
	if !slices.Equal(shared.GateReadiness, want) {
		t.Fatalf("gate readiness in shared vocabulary = %v, want %v", shared.GateReadiness, want)
	}
}
