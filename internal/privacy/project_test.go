package privacy

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProjectPolicyDefaultsAndValidation(t *testing.T) {
	p := ProjectPolicy{Classification: ClassificationConfidential, RestrictedPaths: []string{"private/**"}, SensitivePatterns: []string{`(?i)patient-[0-9]+`}}
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	if got := p.EffectiveMinimumPosture(); got != StatusAttestedNoTraining {
		t.Fatalf("minimum = %q", got)
	}
	if err := (ProjectPolicy{RestrictedPaths: []string{"../escape"}}).Validate(); err == nil {
		t.Fatal("expected path validation failure")
	}
}

func TestScanProjectIsBoundedAndContentFree(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "private"), 0o755); err != nil {
		t.Fatal(err)
	}
	secret := "AKIA" + "1234567890ABCDEF"
	// A real-looking address, not a reserved test domain (example.test is one
	// of the RFC 2606 / RFC 6761 domains nonPersonalEmail deliberately exempts
	// as of 2026-09-25 -- this fixture predates that and needs a genuine
	// address to keep exercising the personal_data/email_address finding).
	body := "owner=user@acmewidgets.io\ncard=4242 4242 4242 4242\nsecret=" + secret + "\npatient-123\n"
	if err := os.WriteFile(filepath.Join(root, "private", "record.txt"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	p := ProjectPolicy{RestrictedPaths: []string{"private/**"}, SensitivePatterns: []string{`patient-[0-9]+`}}
	result, err := ScanProject(root, p, ScanOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !result.RestrictedContext || result.Counts["credential"] != 1 || result.Counts["personal_data"] != 1 || result.Counts["financial"] != 1 || result.Counts["operator_pattern"] != 1 {
		t.Fatalf("unexpected scan: %+v", result)
	}
	for _, finding := range result.Findings {
		encoded := finding.Category + finding.Kind + finding.Path
		if strings.Contains(encoded, secret) || strings.Contains(encoded, "user@acmewidgets") || strings.Contains(encoded, "4242") {
			t.Fatalf("finding leaked matched content: %+v", finding)
		}
	}
}

func TestEvaluateProjectBlocksCredentialAndWeakPosture(t *testing.T) {
	policy := ProjectPolicy{Classification: ClassificationConfidential}
	weak := EvaluateProject(policy, StatusUnknown, ScanResult{})
	if weak.Decision != DecisionBlock {
		t.Fatalf("weak posture: %+v", weak)
	}
	credential := EvaluateProject(ProjectPolicy{}, StatusVerifiedNoTraining, ScanResult{Findings: []Finding{{Category: "credential"}}})
	if credential.Decision != DecisionBlock {
		t.Fatalf("credential: %+v", credential)
	}
	allowed := EvaluateProject(policy, StatusAttestedNoTraining, ScanResult{})
	if allowed.Decision != DecisionAllow {
		t.Fatalf("allowed: %+v", allowed)
	}
	declared := EvaluateProject(ProjectPolicy{Categories: []string{"health"}}, StatusUnknown, ScanResult{})
	if declared.Decision != DecisionRequireAck {
		t.Fatalf("declared category: %+v", declared)
	}
}
