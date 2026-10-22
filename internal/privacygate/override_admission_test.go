//go:build darwin || linux

package privacygate

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func ownerOverrideFixture(t *testing.T, policy, selections string) Request {
	t.Helper()
	state := t.TempDir()
	t.Setenv("COMMANDEM_HOME", state)
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_PLUGIN", "")
	home := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", home)
	root := t.TempDir()
	root, _ = filepath.EvalSymlinks(root)
	if err := os.WriteFile(filepath.Join(root, "commandem.toml"), []byte("name = \"owner-fixture\"\n[privacy]\n"+policy), 0o600); err != nil {
		t.Fatal(err)
	}
	settings := "[privacy]\nproject_override_schema = 1\n[[privacy.project_overrides]]\nproject_name = \"owner-fixture\"\ncanonical_root = " + `"` + root + `"` + "\n" + selections
	if err := os.WriteFile(filepath.Join(state, "settings.toml"), []byte(settings), 0o600); err != nil {
		t.Fatal(err)
	}
	return Request{Project: "owner-fixture", WorkingDir: root, Provider: "claude", Account: "default", PrivacyMode: "standard", OpaqueWorkspace: true}
}

// The unchanged-main baseline has no optional authorization API. The matching
// adapter will capture explicitly and pass a checked disclosure sink. Assertions
// below stay unchanged; the baseline is a missing-feature, not regression claim.
func configuredOwnerCheck(t *testing.T, req Request) (Result, error) {
	t.Helper()
	authorization, err := CaptureProjectOverride(req, OverrideCapture{ExplicitOwnerStart: true, Client: OverrideClientV1})
	if err != nil {
		t.Fatal(err)
	}
	req.OverrideAuthorization = authorization
	req.OverrideOrigin = "owner"
	req.OverrideDisclose = func(OverrideDisclosure) error { return nil }
	return Check(req)
}

func TestOwnerOverrideConfiguredRefusalAdmission(t *testing.T) {
	for _, kind := range []string{"ordinary", "confidential", "restricted", "credential_still_blocked", "strict_still_blocked", "baseline_allow"} {
		t.Run(kind, func(t *testing.T) {
			policy := "categories = [\"customer_data\"]\n"
			if kind == "confidential" || kind == "restricted" {
				policy = "classification = \"" + kind + "\"\n"
			}
			if kind == "baseline_allow" {
				policy = "classification = \"internal\"\n"
			}
			req := ownerOverrideFixture(t, policy, "allow_sensitive_review = true\nallow_classified_posture = true\n")
			if kind == "credential_still_blocked" {
				req.Prompt = "token=AKIA" + strings.Repeat("7", 16)
			}
			if kind == "strict_still_blocked" {
				req.PrivacyMode = "strict"
			}
			_, err := configuredOwnerCheck(t, req)
			blocked := kind == "credential_still_blocked" || kind == "strict_still_blocked"
			if (err != nil) != blocked {
				t.Fatalf("expected blocked=%v, got %v", blocked, err)
			}
			if blocked {
				var refusal *Refusal
				if !errors.As(err, &refusal) {
					t.Fatalf("lost original refusal: %v", err)
				}
			}
		})
	}
}
