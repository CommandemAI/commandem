package privacygate

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/privacy"
	"github.com/CommandemAI/commandem/internal/privacyreceipt"
)

// The interface keeps these controls compilable before the fix exists. The
// contract is categorical audit health, not permission to override a refusal.
type privacyAuditCauseReporter interface {
	PrivacyAuditCause() string
}

// Healthy rows must pass the baseline. Six refused audit-failure rows expose
// the existing refusal-type loss; the four otherwise-admitted audit failures
// separately test the new categorical-cause contract while remaining
// operational. Directories avoid permission/root-dependent fault injection.
func TestCheckPreservesEffectiveRefusalAcrossAuditFailures(t *testing.T) {
	const canary = "FIXTURE_SENSITIVE_CANARY"
	credential := "AKIA" + strings.Repeat("7", 16) // Constructed, unissued fixture.
	cases := []struct {
		name           string
		classification privacy.Classification
		categories     bool
		prompt         string
		acknowledged   bool
		unattended     bool
		decision       privacy.DecisionName
		reason         string
		refused        bool
		ackRequired    bool
	}{
		{
			name: "allow", classification: privacy.ClassificationConfidential,
			prompt: canary, decision: privacy.DecisionAllow,
			reason: "project posture requirement satisfied",
		},
		{
			name: "block", classification: privacy.ClassificationInternal,
			prompt: canary + "\ntoken=" + credential, decision: privacy.DecisionBlock,
			reason: "credential-like material must not leave the workspace", refused: true,
		},
		{
			name: "unacknowledged", classification: privacy.ClassificationInternal,
			categories: true, prompt: canary, decision: privacy.DecisionRequireAck,
			reason:  "project declares sensitive data categories; confirm classification before launch",
			refused: true, ackRequired: true,
		},
		{
			name: "acknowledged", classification: privacy.ClassificationInternal,
			categories: true, prompt: canary, acknowledged: true, decision: privacy.DecisionRequireAck,
			reason: "project declares sensitive data categories; confirm classification before launch",
		},
		{
			name: "unattended_ack_cannot_authorize", classification: privacy.ClassificationInternal,
			categories: true, prompt: canary, acknowledged: true, unattended: true,
			decision: privacy.DecisionRequireAck,
			reason:   "project declares sensitive data categories; confirm classification before launch",
			refused:  true,
		},
	}
	faults := []struct {
		name  string
		path  string
		cause string
	}{
		{name: "healthy"},
		{name: "receipt_directory", path: "privacy_receipts.jsonl", cause: "receipt_write_failed"},
		{name: "digest_directory", path: "privacy_receipt_salt", cause: "finding_digest_failed"},
	}
	for _, tc := range cases {
		for _, fault := range faults {
			t.Run(tc.name+"/"+fault.name, func(t *testing.T) {
				root, project, receipts := auditRefusalFixture(t)
				body := "name = \"audit-refusal-fixture\"\n[privacy]\nclassification = \"" + string(tc.classification) + "\"\n" +
					"sensitive_patterns = [\"" + canary + "\"]\n"
				if tc.categories {
					body += "categories = [\"customer_data\"]\n"
				}
				if err := os.WriteFile(filepath.Join(project, "commandem.toml"), []byte(body), 0600); err != nil {
					t.Fatal("INVALID fixture: manifest could not be written")
				}
				req := Request{WorkingDir: project, Provider: "local", Account: "default", Prompt: tc.prompt,
					Acknowledged: tc.acknowledged, Unattended: tc.unattended, PrivacyMode: "standard"}
				preview, err := Decide(req)
				if err != nil || preview.Decision.Decision != tc.decision ||
					preview.Decision.Classification != tc.classification || preview.Decision.Reason != tc.reason {
					t.Fatal("INVALID fixture: Decide did not deliver the exact intended decision")
				}
				// Every arm has real noncredential findings, including allow. An
				// empty scan would bypass DigestFindings and invalidate its fault.
				if len(preview.Scan.Findings) == 0 || preview.Scan.Counts["operator_pattern"] == 0 {
					t.Fatal("INVALID fixture: declared finding did not reach the real scan")
				}
				if tc.decision == privacy.DecisionBlock && preview.Scan.Counts["credential"] == 0 {
					t.Fatal("INVALID fixture: constructed credential did not reach the real scan")
				}
				if fault.path != "" {
					if err := os.Mkdir(filepath.Join(receipts, fault.path), 0700); err != nil {
						t.Fatal("INVALID fixture: audit failure directory could not be created")
					}
				}
				stillPreview, err := Decide(req)
				if err != nil || stillPreview.Decision != preview.Decision {
					t.Fatal("INVALID fixture: fault injection changed the policy decision")
				}

				result, checkErr := Check(req)
				if result.Decision != preview.Decision || result.Scope != preview.Scope {
					t.Error("Check must retain the delivered decision and decision scope")
				}
				wantError := tc.refused || fault.path != ""
				if (checkErr != nil) != wantError {
					t.Fatal("Check did not preserve the required admission/error outcome")
				}
				if checkErr != nil {
					for _, value := range []string{root, canary, credential} {
						if strings.Contains(checkErr.Error(), value) {
							t.Error("gate error must not expose a fixture path or scanned fixture content")
						}
					}
					var reporter privacyAuditCauseReporter
					if errors.As(checkErr, &reporter) {
						if reporter.PrivacyAuditCause() != fault.cause {
							t.Error("AUDIT_CAUSE_CONTRACT: error must expose exactly the fixed categorical audit cause")
						}
					} else if fault.cause != "" {
						t.Error("AUDIT_CAUSE_CONTRACT: failed audit must expose its categorical cause")
					}
					if fault.path != "" {
						var pathError *os.PathError
						if !errors.As(checkErr, &pathError) || !errors.Is(checkErr, pathError.Err) {
							t.Error("audit wrapper must preserve the underlying operational error identity")
						}
					}
				}
				var refusal *Refusal
				hasRefusal := errors.As(checkErr, &refusal)
				if hasRefusal != tc.refused || IsRefusal(checkErr) != tc.refused {
					t.Error("REFUSAL_TYPE_CONTRACT: effective refusals must remain typed; admitted audit failures must remain operational")
				}
				if hasRefusal && refusal != nil {
					if refusal.Result.Decision != preview.Decision || refusal.AckRequired != tc.ackRequired {
						t.Error("typed refusal must preserve baseline decision and acknowledgement semantics")
					}
					var wrapped *Refusal
					if !errors.As(fmt.Errorf("fixture wrapper: %w", checkErr), &wrapped) || wrapped != refusal {
						t.Error("ordinary wrapping must preserve the same refusal identity")
					}
				}

				if fault.path == "" {
					recorded, readErr := privacyreceipt.Recent(2)
					if readErr != nil || len(recorded) != 1 {
						t.Fatal("healthy audit must actually append one receipt, including for refusals")
					}
					if recorded[0].Decision != string(preview.Decision.Decision) || recorded[0].Rule != preview.Decision.Reason ||
						recorded[0].Acknowledged != (req.Acknowledged && !req.Unattended) || len(recorded[0].FindingDigests) == 0 {
						t.Error("healthy receipt must retain the actual policy, acknowledgement and finding evidence")
					}
					encoded, marshalErr := json.Marshal(recorded[0])
					if marshalErr != nil || strings.Contains(string(encoded), canary) || strings.Contains(string(encoded), credential) {
						t.Error("receipt must remain free of scanned fixture content")
					}
				} else {
					info, statErr := os.Stat(filepath.Join(receipts, fault.path))
					if statErr != nil || !info.IsDir() {
						t.Error("the real injected audit-path directory must remain present")
					}
					if fault.name == "receipt_directory" {
						salt, saltErr := os.ReadFile(filepath.Join(receipts, "privacy_receipt_salt"))
						if saltErr != nil || len(salt) != 32 {
							t.Error("receipt-failure arm must first complete real finding digest preparation")
						}
					} else if _, statErr := os.Stat(filepath.Join(receipts, "privacy_receipts.jsonl")); !os.IsNotExist(statErr) {
						t.Error("digest-failure arm must fail before reaching receipt append")
					}
				}
			})
		}
	}
}

func auditRefusalFixture(t *testing.T) (root, project, receipts string) {
	t.Helper()
	root = t.TempDir()
	project, receipts = filepath.Join(root, "project"), filepath.Join(root, "receipts")
	state, bin := filepath.Join(root, "state"), filepath.Join(root, "empty-bin")
	for _, dir := range []string{project, receipts, state, bin} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal("INVALID fixture: private directories could not be created")
		}
	}
	t.Setenv("COMMANDEM_HOME", state)
	t.Setenv("COMMANDEM_SUPPORT_DIR", state)
	t.Setenv("COMMANDEM_PRIVACY_RECEIPT_HOME", receipts)
	// Confidential classification authorizes a workspace scan. Its real local
	// walk is used; an empty owned PATH prevents any git/provider subprocess.
	t.Setenv("PATH", bin)
	return root, project, receipts
}

// A policy error predating the decision cannot acquire an invented refusal.
func TestCheckAuditFailureDoesNotInventRefusalBeforeDecision(t *testing.T) {
	_, project, receipts := auditRefusalFixture(t)
	if err := os.WriteFile(filepath.Join(project, "commandem.toml"), []byte("name = \"invalid-audit-fixture\"\n[privacy]\nclassification = \"invalid-fixture-value\"\n"), 0600); err != nil {
		t.Fatal("INVALID fixture: manifest write failed")
	}
	for _, name := range []string{"privacy_receipt_salt", "privacy_receipts.jsonl"} {
		if err := os.Mkdir(filepath.Join(receipts, name), 0700); err != nil {
			t.Fatal("INVALID fixture: failure directory creation failed")
		}
	}
	req := Request{WorkingDir: project, Provider: "local"}
	if _, err := Decide(req); err == nil {
		t.Fatal("INVALID fixture: malformed policy did not fail before a decision")
	}
	if _, err := Check(req); err == nil || IsRefusal(err) {
		t.Error("a pre-decision policy error must remain operational")
	}
}
