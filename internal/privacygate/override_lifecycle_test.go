//go:build darwin || linux

package privacygate

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/privacy"
	"github.com/CommandemAI/commandem/internal/privacyreceipt"
)

func captureFixtureOverride(t *testing.T, req Request) *OverrideAuthorization {
	t.Helper()
	a, err := CaptureProjectOverride(req, OverrideCapture{ExplicitOwnerStart: true, Client: OverrideClientV1})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestOwnerOverrideCaptureAndUseAreSeparateClosedBoundaries(t *testing.T) {
	for _, kind := range []string{"exact", "missing", "stale_name", "stale_root", "duplicate", "bad_schema", "ordinary_cannot_classify", "automatic_start", "old_client", "unix_transport", "agent", "plugin", "unattended", "remote_turn", "automatic_turn", "missing_origin", "missing_disclosure"} {
		t.Run(kind, func(t *testing.T) {
			req := ownerOverrideFixture(t, "categories = [\"customer_data\"]\n", "allow_sensitive_review = true\n")
			settings := filepath.Join(os.Getenv("COMMANDEM_HOME"), "settings.toml")
			b, err := os.ReadFile(settings)
			if err != nil {
				t.Fatal(err)
			}
			capture := OverrideCapture{ExplicitOwnerStart: true, Client: OverrideClientV1}
			switch kind {
			case "missing":
				if err := os.Remove(settings); err != nil {
					t.Fatal(err)
				}
			case "stale_name":
				b = []byte(strings.Replace(string(b), "owner-fixture", "old-name", 1))
			case "stale_root":
				b = []byte(strings.Replace(string(b), req.WorkingDir, filepath.Join(req.WorkingDir, "old"), 1))
			case "duplicate":
				b = append(b, b[strings.Index(string(b), "[[privacy.project_overrides]]"):]...)
			case "bad_schema":
				b = []byte(strings.Replace(string(b), "project_override_schema = 1", "project_override_schema = 9", 1))
			case "ordinary_cannot_classify":
				if err := os.WriteFile(filepath.Join(req.WorkingDir, "commandem.toml"), []byte("name = \"owner-fixture\"\n[privacy]\nclassification = \"confidential\"\n"), 0600); err != nil {
					t.Fatal(err)
				}
			case "automatic_start":
				capture.ExplicitOwnerStart = false
			case "old_client":
				capture.Client = ""
			case "unix_transport":
				capture.Transport = "unix-v1"
			case "agent":
				t.Setenv("COMMANDEM_AGENT_RUN", "1")
			case "plugin":
				t.Setenv("COMMANDEM_PLUGIN", "1")
			case "unattended":
				req.Unattended = true
			}
			if kind != "missing" {
				if err := os.WriteFile(settings, b, 0600); err != nil {
					t.Fatal(err)
				}
			}
			a, _ := CaptureProjectOverride(req, capture)
			req.OverrideAuthorization = a
			req.OverrideOrigin = "owner"
			disclosures := 0
			req.OverrideDisclose = func(OverrideDisclosure) error { disclosures++; return nil }
			switch kind {
			case "remote_turn":
				req.OverrideOrigin = "remote"
			case "automatic_turn":
				req.OverrideOrigin = "automatic"
			case "missing_origin":
				req.OverrideOrigin = ""
			case "missing_disclosure":
				req.OverrideDisclose = nil
			}
			result, checkErr := Check(req)
			if kind == "exact" {
				if checkErr != nil || result.Override == nil || disclosures != 1 || result.Decision.Decision != privacy.DecisionRequireAck {
					t.Fatalf("exact override: %v %+v %d", checkErr, result.Override, disclosures)
				}
			} else if checkErr == nil || result.Override != nil || disclosures != 0 {
				t.Fatalf("unsafe override: %v %+v disclosures%d", checkErr, result.Override, disclosures)
			}
		})
	}
}

func TestOwnerOverrideFrozenSelectionCannotWidenFromLaterSettings(t *testing.T) {
	for _, initial := range []bool{false, true} {
		t.Run(map[bool]string{false: "missing_capture", true: "separate_flag_frozen"}[initial], func(t *testing.T) {
			flags := "allow_sensitive_review = false\n"
			if initial {
				flags = "allow_sensitive_review = true\n"
			}
			req := ownerOverrideFixture(t, "classification = \"confidential\"\n", flags)
			a := captureFixtureOverride(t, req)
			path := filepath.Join(os.Getenv("COMMANDEM_HOME"), "settings.toml")
			b, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, append(b, []byte("allow_classified_posture = true\n")...), 0600); err != nil {
				t.Fatal(err)
			}
			req.OverrideAuthorization, req.OverrideOrigin = a, "owner"
			req.OverrideDisclose = func(OverrideDisclosure) error { t.Error("widened selection disclosed"); return nil }
			if _, err := Check(req); err == nil {
				t.Fatal("agent-written enabling preference widened live run")
			}
			fresh := captureFixtureOverride(t, req)
			req.OverrideAuthorization = fresh
			req.OverrideDisclose = func(OverrideDisclosure) error { return nil }
			if _, err := Check(req); err != nil {
				t.Fatalf("explicit fresh owner capture did not admit changed settings: %v", err)
			}
		})
	}
}

func TestOwnerOverrideBindingChangesStayInvalidAfterRestoration(t *testing.T) {
	for _, kind := range []string{"profile", "mode", "policy", "missing_manifest", "malformed_policy", "settings_origin"} {
		t.Run(kind, func(t *testing.T) {
			req := ownerOverrideFixture(t, "categories = [\"customer_data\"]\n", "allow_sensitive_review = true\n")
			a := captureFixtureOverride(t, req)
			req.OverrideAuthorization, req.OverrideOrigin = a, "owner"
			req.OverrideDisclose = func(OverrideDisclosure) error { return nil }
			manifest := filepath.Join(req.WorkingDir, "commandem.toml")
			original, _ := os.ReadFile(manifest)
			home := os.Getenv("CLAUDE_CONFIG_DIR")
			state := os.Getenv("COMMANDEM_HOME")
			switch kind {
			case "profile":
				t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
			case "mode":
				req.PrivacyMode = "incognito"
			case "settings_origin":
				t.Setenv("COMMANDEM_HOME", t.TempDir())
			case "policy":
				if err := os.WriteFile(manifest, append(original, []byte("classification = \"confidential\"\n")...), 0600); err != nil {
					t.Fatal(err)
				}
			case "missing_manifest":
				if err := os.Remove(manifest); err != nil {
					t.Fatal(err)
				}
			case "malformed_policy":
				if err := os.WriteFile(manifest, []byte("[privacy\n"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := Check(req); err == nil {
				t.Fatal("changed authorization admitted")
			}
			t.Setenv("CLAUDE_CONFIG_DIR", home)
			t.Setenv("COMMANDEM_HOME", state)
			req.PrivacyMode = "standard"
			if err := os.WriteFile(manifest, original, 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := Check(req); err == nil {
				t.Fatal("restoration silently re-enabled invalidated occurrence")
			}
		})
	}
}

func TestOwnerOverrideAuditAndDisclosurePrecedeFakeProvider(t *testing.T) {
	for _, kind := range []string{"healthy", "audit_failure", "disclosure_failure", "real_audit_failure"} {
		t.Run(kind, func(t *testing.T) {
			req := ownerOverrideFixture(t, "categories = [\"customer_data\"]\n", "allow_sensitive_review = true\n")
			a := captureFixtureOverride(t, req)
			var trace []string
			sink := a.append
			a.append = func(r privacyreceipt.OverrideAuthorization) error {
				trace = append(trace, "audit")
				if kind == "audit_failure" {
					return errors.New("secret-canary")
				}
				return sink(r)
			}
			journal := filepath.Join(os.Getenv("COMMANDEM_HOME"), "privacy_override_authorizations.jsonl")
			if kind == "real_audit_failure" {
				if err := os.Mkdir(journal, 0700); err != nil {
					t.Fatal(err)
				}
			}
			req.OverrideAuthorization, req.OverrideOrigin = a, "owner"
			req.OverrideDisclose = func(use OverrideDisclosure) error {
				trace = append(trace, "disclosure")
				b, err := os.ReadFile(journal)
				var record privacyreceipt.OverrideAuthorization
				if err != nil || json.Unmarshal(b, &record) != nil || record.OccurrenceID != use.OccurrenceID || record.OriginalDecision != privacy.DecisionRequireAck {
					t.Fatalf("disclosure preceded checked audit return/record: %v", err)
				}
				if kind == "disclosure_failure" {
					return errors.New("secret-canary")
				}
				return nil
			}
			result, err := Check(req)
			if err == nil {
				trace = append(trace, "provider")
			}
			want := []string{"audit"}
			if kind == "healthy" {
				want = append(want, "disclosure", "provider")
			} else if kind == "disclosure_failure" {
				want = append(want, "disclosure")
			}
			if !reflect.DeepEqual(want, trace) {
				t.Fatalf("wrong order %v", trace)
			}
			if kind == "healthy" {
				if result.Override == nil || result.Decision.Decision != privacy.DecisionRequireAck {
					t.Fatal("original decision lost")
				}
			} else {
				var refusal *Refusal
				if !errors.As(err, &refusal) || strings.Contains(err.Error(), "secret-canary") {
					t.Fatalf("lost/private refusal %v", err)
				}
			}
		})
	}
}

func TestOwnerOverrideUnknownPolicyEvidenceCannotConstructContext(t *testing.T) {
	for _, kind := range []string{"healthy", "missing_registry", "missing_evidence", "expired_policy", "unknown_expiry"} {
		t.Run(kind, func(t *testing.T) {
			req := ownerOverrideFixture(t, "classification = \"confidential\"\n", "allow_classified_posture = true\n")
			result, err := Decide(req)
			if err != nil {
				t.Fatal(err)
			}
			switch kind {
			case "missing_registry":
				result.Posture.RegistryRevision = ""
			case "missing_evidence":
				result.Posture.Evidence = nil
			case "expired_policy":
				result.Posture.ExpiresAt = "2000-01-01T00:00:00Z"
			case "unknown_expiry":
				result.Posture.ExpiresAt = "invalid"
			}
			_, err = overrideContext(req, result.policy, result.Project, result.root, result.Posture)
			if (err == nil) != (kind == "healthy") {
				t.Fatalf("policy context admission %s: %v", kind, err)
			}
		})
	}
}

func TestOwnerOverrideProfileHomeMustBeDirectory(t *testing.T) {
	req := ownerOverrideFixture(t, "categories = [\"customer_data\"]\n", "allow_sensitive_review = true\n")
	if captureFixtureOverride(t, req) == nil {
		t.Fatal("healthy directory did not capture")
	}
	file := filepath.Join(t.TempDir(), "not-a-profile-directory")
	if err := os.WriteFile(file, nil, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLAUDE_CONFIG_DIR", file)
	if a, err := CaptureProjectOverride(req, OverrideCapture{ExplicitOwnerStart: true, Client: OverrideClientV1}); err == nil || a != nil {
		t.Fatalf("regular file was admitted as a resolved Profile home: %v %v", a, err)
	}
}

func TestOwnerOverrideNonLiftableRefusalNamesExactChangeLocation(t *testing.T) {
	for _, kind := range []string{"credentials", "strict", "minimum", "restricted", "masked_strict"} {
		t.Run(kind, func(t *testing.T) {
			policy := "categories = [\"customer_data\"]\n"
			if kind == "minimum" {
				policy += "minimum_posture = \"verified_no_training\"\n"
			}
			if kind == "restricted" {
				policy += "restricted_paths = [\"secret/**\"]\n"
			}
			req := ownerOverrideFixture(t, policy, "allow_sensitive_review = true\nallow_classified_posture = true\n")
			if kind == "credentials" || kind == "masked_strict" {
				req.Prompt = "token=AKIA" + strings.Repeat("7", 16)
			}
			if kind == "strict" || kind == "masked_strict" {
				req.PrivacyMode = "strict"
			}
			req.OverrideAuthorization = captureFixtureOverride(t, req)
			req.OverrideOrigin = "owner"
			req.OverrideDisclose = func(OverrideDisclosure) error { t.Error("nonliftable refusal disclosed as override"); return nil }
			_, err := Check(req)
			var refusal *Refusal
			if !errors.As(err, &refusal) {
				t.Fatalf("original refusal lost: %v", err)
			}
			want := map[string]string{"credentials": "Neither project override can lift credential findings", "strict": "Privacy menu", "minimum": "commandem.toml [privacy].minimum_posture", "restricted": "commandem.toml [privacy].restricted_paths", "masked_strict": "Privacy menu"}[kind]
			if !strings.Contains(err.Error(), want) {
				t.Fatalf("missing exact refusal guidance %q: %v", want, err)
			}
			if kind == "masked_strict" && !strings.Contains(err.Error(), "Credentials:") {
				t.Fatalf("masked constraint lost: %v", err)
			}
		})
	}
}

func TestOwnerOverrideObservedProfileSwitchSticksEvenWhenLegacyAuditFails(t *testing.T) {
	req := ownerOverrideFixture(t, "categories = [\"customer_data\"]\n", "allow_sensitive_review = true\n")
	req.OverrideAuthorization = captureFixtureOverride(t, req)
	req.OverrideOrigin = "owner"
	req.OverrideDisclose = func(OverrideDisclosure) error { return nil }
	home := os.Getenv("CLAUDE_CONFIG_DIR")
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	receipts := filepath.Join(os.Getenv("COMMANDEM_HOME"), "privacy_receipts.jsonl")
	if err := os.Mkdir(receipts, 0700); err != nil {
		t.Fatal(err)
	}
	_, err := Check(req)
	var audit interface{ PrivacyAuditCause() string }
	if !errors.As(err, &audit) {
		t.Fatalf("audit fault not delivered: %v", err)
	}
	if err := os.Remove(receipts); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLAUDE_CONFIG_DIR", home)
	if _, err := Check(req); err == nil {
		t.Fatal("legacy audit failure masked observed Profile change and restoration re-enabled grant")
	}
}
