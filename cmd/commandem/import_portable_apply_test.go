package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/platformimport"
	"github.com/CommandemAI/commandem/internal/privacy"
)

func TestPortableImportApplyModeDetector(t *testing.T) {
	for _, test := range []struct {
		name string
		args []string
		want bool
	}{
		{"ordinary", []string{"import", "--apply", "--json"}, false},
		{"preview_only", []string{"import", "--preview-portable=request.json", "--json"}, false},
		{"selected", []string{"import", "--apply-portable=request.json", "--json"}, true},
		{"missing", []string{"import", "--apply-portable"}, true},
		{"blank", []string{"import", "--apply-portable="}, true},
		{"json_prefix", []string{"--json", "import", "--apply-portable=request.json"}, true},
		{"mode_prefix", []string{"--apply-portable", "request.json", "--json", "import"}, true},
		{"stdin_prefix", []string{"--apply-portable", "-", "--json", "import"}, true},
		{"mode_delimiter_value", []string{"--apply-portable", "--", "--json", "import"}, true},
		{"review_command_value", []string{"--review-digest", "import", "--apply-portable", "-", "--json", "import"}, true},
		{"review_delimiter_value", []string{"--review-digest", "--", "--apply-portable", "-", "--json", "import"}, true},
		{"privacy_command_value", []string{"--privacy", "import", "--apply-portable", "-", "--json", "import"}, true},
		{"privacy_delimiter_value", []string{"--privacy", "--", "--apply-portable", "-", "--json", "import"}, true},
		{"privacy_dash_value", []string{"--privacy", "-", "--apply-portable", "-", "--json", "import"}, true},
		{"help_prefix", []string{"-h", "import", "--apply-portable=request.json"}, true},
		{"mode_only_prefix", []string{"--apply-portable", "request.json", "--json"}, true},
		{"forbidden_native_apply", []string{"import", "--apply-portable=-", "--apply", "--json"}, true},
		{"mode_before_literal", []string{"import", "--apply-portable=request.json", "--", "--apply"}, true},
		{"literal_only", []string{"import", "--", "--apply-portable=request.json"}, false},
		{"tell_text", []string{"tell", "fixture-project", "--apply-portable"}, false},
		{"other_verb", []string{"status", "--apply-portable=request.json"}, false},
		{"near_spelling", []string{"import", "--apply-portable-extra=request.json"}, false},
		{"mode_is_review_value", []string{"--review-digest", "--apply-portable", "--json", "import"}, false},
		{"mode_is_privacy_value", []string{"--privacy", "--apply-portable", "--json", "import"}, false},
		{"mode_is_preview_value", []string{"--preview-portable", "--apply-portable", "--json", "import"}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			if portableImportApplyRequested(test.args) != test.want {
				t.Fatal("apply mode selected the wrong startup boundary or consumed a string operand incorrectly")
			}
		})
	}
}

func portableApplyTestLookup(values map[string]string) func(string) (string, bool) {
	return func(key string) (string, bool) {
		value, present := values[key]
		return value, present
	}
}

func TestPortableImportApplyPrivacy(t *testing.T) {
	for _, test := range []struct {
		name string
		raw  string
		env  map[string]string
		want privacy.Mode
	}{
		{"standard", "standard", nil, privacy.ModeStandard},
		{"strict", "strict", nil, privacy.ModeStrict},
		{"normalized_explicit", " StRiCt ", nil, privacy.ModeStrict},
		{"missing_explicit", "", nil, ""},
		{"blank_explicit", " \t ", nil, ""},
		{"incognito_explicit", "incognito", nil, ""},
		{"unknown_explicit", "synthetic-private-mode-canary", nil, ""},
		{"ambient_standard", "standard", map[string]string{"COMMANDEM_PRIVACY_MODE": "standard"}, privacy.ModeStandard},
		{"strict_with_standard", "strict", map[string]string{"COMMANDEM_PRIVACY_MODE": "standard"}, privacy.ModeStrict},
		{"ambient_strict", "strict", map[string]string{"COMMANDEM_PRIVACY_MODE": "strict"}, privacy.ModeStrict},
		{"strict_cannot_downgrade", "standard", map[string]string{"COMMANDEM_PRIVACY_MODE": "strict"}, ""},
		{"ambient_incognito_standard", "standard", map[string]string{"COMMANDEM_PRIVACY_MODE": "incognito"}, ""},
		{"ambient_incognito_strict", "strict", map[string]string{"COMMANDEM_PRIVACY_MODE": "incognito"}, ""},
		{"ambient_unknown", "strict", map[string]string{"COMMANDEM_PRIVACY_MODE": "synthetic-private-mode-canary"}, ""},
		{"chat_incognito", "strict", map[string]string{"COMMANDEM_CHAT_INCOGNITO": "1"}, ""},
		{"chat_zero", "standard", map[string]string{"COMMANDEM_CHAT_INCOGNITO": "0"}, privacy.ModeStandard},
		{"chat_empty", "strict", map[string]string{"COMMANDEM_CHAT_INCOGNITO": ""}, privacy.ModeStrict},
		{"chat_unknown", "standard", map[string]string{"COMMANDEM_CHAT_INCOGNITO": "true"}, ""},
		{"chat_incognito_with_standard", "standard", map[string]string{"COMMANDEM_PRIVACY_MODE": "standard", "COMMANDEM_CHAT_INCOGNITO": "1"}, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			actual, err := portableImportApplyPrivacy(test.raw, portableApplyTestLookup(test.env))
			if test.want == "" {
				if err == nil || actual != "" {
					t.Fatal("disallowed explicit or inherited privacy admitted archive retention")
				}
				if strings.Contains(err.Error(), "synthetic-private-mode-canary") {
					t.Fatal("privacy refusal exposed its untrusted mode operand")
				}
				return
			}
			if err != nil || actual != test.want {
				t.Fatal("allowed explicit privacy mode refused or changed")
			}
		})
	}
}

type portableApplyCountingReader struct{ reads int }

func (reader *portableApplyCountingReader) Read([]byte) (int, error) {
	reader.reads++
	return 0, errors.New("synthetic-private-request-read-canary")
}

func portableApplyTestArgs(token, mode string) []string {
	return []string{"import", "--apply-portable=-", "--review-digest=" + token, "--privacy=" + mode, "--json"}
}

func TestPortableImportApplyRefusesBeforeRequestRead(t *testing.T) {
	validToken := strings.Repeat("a", 64)
	for _, test := range []struct {
		name string
		args []string
		env  map[string]string
		code string
	}{
		{"missing_mode", []string{"import", "--review-digest=" + validToken, "--privacy=standard", "--json"}, nil, "invalid_invocation"},
		{"missing_mode_value", []string{"import", "--apply-portable"}, nil, "invalid_invocation"},
		{"blank_mode", []string{"import", "--apply-portable=", "--review-digest=" + validToken, "--privacy=standard", "--json"}, nil, "invalid_invocation"},
		{"missing_token", []string{"import", "--apply-portable=-", "--privacy=standard", "--json"}, nil, "invalid_invocation"},
		{"blank_token", portableApplyTestArgs("", "standard"), nil, "invalid_invocation"},
		{"short_token", portableApplyTestArgs(strings.Repeat("a", 63), "standard"), nil, "invalid_invocation"},
		{"long_token", portableApplyTestArgs(strings.Repeat("a", 65), "standard"), nil, "invalid_invocation"},
		{"uppercase_token", portableApplyTestArgs(strings.Repeat("A", 64), "standard"), nil, "invalid_invocation"},
		{"nonhex_token", portableApplyTestArgs(strings.Repeat("g", 64), "standard"), nil, "invalid_invocation"},
		{"token_whitespace", portableApplyTestArgs(" "+validToken, "standard"), nil, "invalid_invocation"},
		{"missing_privacy", []string{"import", "--apply-portable=-", "--review-digest=" + validToken, "--json"}, nil, "invalid_invocation"},
		{"blank_privacy", portableApplyTestArgs(validToken, ""), nil, "invalid_invocation"},
		{"whitespace_privacy", portableApplyTestArgs(validToken, " \t "), nil, "invalid_invocation"},
		{"missing_json", []string{"import", "--apply-portable=-", "--review-digest=" + validToken, "--privacy=standard"}, nil, "invalid_invocation"},
		{"json_false", append(portableApplyTestArgs(validToken, "standard"), "--json=false"), nil, "invalid_invocation"},
		{"native_apply", append(portableApplyTestArgs(validToken, "standard"), "--apply"), nil, "invalid_invocation"},
		{"native_apply_false", append(portableApplyTestArgs(validToken, "standard"), "--apply=false"), nil, "invalid_invocation"},
		{"both_modes", append(portableApplyTestArgs(validToken, "standard"), "--preview-portable=-"), nil, "invalid_invocation"},
		{"unknown_flag", append(portableApplyTestArgs(validToken, "standard"), "--unknown"), nil, "invalid_invocation"},
		{"workspace_flag", append(portableApplyTestArgs(validToken, "standard"), "--all-workspaces"), nil, "invalid_invocation"},
		{"extra_position", append(portableApplyTestArgs(validToken, "standard"), "synthetic-private-position-canary"), nil, "invalid_invocation"},
		{"other_verb", []string{"tell", "fixture-project", "--apply-portable=-", "--review-digest=" + validToken, "--privacy=standard", "--json"}, nil, "invalid_invocation"},
		{"incognito", portableApplyTestArgs(validToken, "incognito"), nil, "retention"},
		{"unknown_privacy", portableApplyTestArgs(validToken, "synthetic-private-mode-canary"), nil, "retention"},
		{"ambient_incognito", portableApplyTestArgs(validToken, "strict"), map[string]string{"COMMANDEM_PRIVACY_MODE": "incognito"}, "retention"},
		{"ambient_unknown", portableApplyTestArgs(validToken, "standard"), map[string]string{"COMMANDEM_PRIVACY_MODE": "synthetic-private-mode-canary"}, "retention"},
		{"ambient_strict_downgrade", portableApplyTestArgs(validToken, "standard"), map[string]string{"COMMANDEM_PRIVACY_MODE": "strict"}, "retention"},
		{"chat_incognito", portableApplyTestArgs(validToken, "strict"), map[string]string{"COMMANDEM_CHAT_INCOGNITO": "1"}, "retention"},
		{"chat_unknown", portableApplyTestArgs(validToken, "standard"), map[string]string{"COMMANDEM_CHAT_INCOGNITO": "synthetic-private-mode-canary"}, "retention"},
	} {
		t.Run(test.name, func(t *testing.T) {
			reader := &portableApplyCountingReader{}
			var output, diagnostics bytes.Buffer
			exit := runPortableImportApply(test.args, reader, &output, &diagnostics, portableApplyTestLookup(test.env))
			if exit != 2 || output.Len() != 0 || reader.reads != 0 || diagnostics.String() != "commandem: portable_apply "+test.code+"\n" {
				t.Fatal("flag/privacy refusal read the request, emitted data or used a noncategorical result")
			}
		})
	}
	t.Log("delivery: counting readers receive no Read calls for invalid invocation or disallowed retention; supplied untrusted operands never enter output")
}

func TestPortableImportApplyStartupCredentialControl(t *testing.T) {
	portableImportStartupCredentialControl(t, []string{"import", "--apply-portable=-", "--privacy=standard", "--json"})
}

func TestPortableImportApplyPrefixStartupCredentialControl(t *testing.T) {
	portableImportStartupCredentialControl(t, []string{"--apply-portable", "-", "--privacy", "standard", "--json", "import"})
}

func TestPortableImportApplyOperandStartupCredentialControl(t *testing.T) {
	portableImportStartupCredentialControl(t, []string{"--review-digest", "--", "--apply-portable", "-", "--privacy", "standard", "--json", "import"})
}

func TestPortableImportPreviewKnownApplyOperandsStartupControl(t *testing.T) {
	for _, name := range []string{"review-digest", "privacy"} {
		t.Run(name, func(t *testing.T) {
			portableImportStartupCredentialControl(t, []string{"import", "--" + name, "--", "--preview-portable", "-", "--json"})
		})
	}
}

func TestPortableImportApplyResultPreservesHonestReceipt(t *testing.T) {
	const privateCanary = "synthetic-private-source-and-error-canary"
	reviewed := strings.Repeat("a", 64)
	partial := platformimport.ArchiveApplyReceipt{OperationID: strings.Repeat("b", 64), Items: []platformimport.ArchiveItemOutcome{
		{Index: 0, ArchiveID: strings.Repeat("c", 64), Outcome: "created"},
		{Index: 1, ArchiveID: strings.Repeat("d", 64), Outcome: "installed_pending"},
		{Index: 2, ArchiveID: strings.Repeat("e", 64), Outcome: "not_attempted"},
	}}
	complete := partial
	complete.Complete = true
	complete.Items = []platformimport.ArchiveItemOutcome{{Index: 0, ArchiveID: strings.Repeat("c", 64), Outcome: "created"}}
	for _, test := range []struct {
		name    string
		receipt platformimport.ArchiveApplyReceipt
		err     error
		code    string
		exit    int
	}{
		{"complete", complete, nil, "", 0},
		{"partial_categorical", partial, fmt.Errorf("%s: %w", privateCanary, &platformimport.ValidationError{Code: "storage_interrupted", Field: "/" + privateCanary}), "storage_interrupted", 1},
		{"partial_unknown", partial, errors.New(privateCanary), "apply_failed", 1},
		{"incomplete_without_error", partial, nil, "apply_incomplete", 1},
		{"error_cannot_claim_complete", complete, errors.New(privateCanary), "apply_failed", 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			var output, diagnostics bytes.Buffer
			if exit := writePortableImportApplyResult(&output, &diagnostics, reviewed, test.receipt, test.err); exit != test.exit {
				t.Fatal("receipt conversion reported the wrong process outcome")
			}
			encoded := output.String()
			var result struct {
				Format        string                             `json:"format"`
				SchemaVersion int                                `json:"schema_version"`
				Mode          string                             `json:"mode"`
				ReviewDigest  string                             `json:"review_digest"`
				Receipt       platformimport.ArchiveApplyReceipt `json:"receipt"`
				Error         string                             `json:"error,omitempty"`
			}
			decoder := json.NewDecoder(&output)
			decoder.DisallowUnknownFields()
			if err := decoder.Decode(&result); err != nil {
				t.Fatal("apply did not emit one versioned structured result")
			}
			if decoder.Decode(&struct{}{}) != io.EOF {
				t.Fatal("apply emitted trailing data after its structured receipt")
			}
			wanted := test.receipt
			if test.exit != 0 {
				wanted.Complete = false
			}
			if result.Format != "commandem.portable-import-apply" || result.SchemaVersion != 1 || result.Mode != "create_only" || result.ReviewDigest != reviewed || result.Error != test.code || !reflect.DeepEqual(result.Receipt, wanted) {
				t.Fatal("structured result hid partial outcomes, changed identities or claimed unverified completion")
			}
			wantedDiagnostic := ""
			if test.code != "" {
				wantedDiagnostic = "commandem: portable_apply " + test.code + "\n"
			}
			if diagnostics.String() != wantedDiagnostic || strings.Contains(encoded, privateCanary) || strings.Contains(diagnostics.String(), privateCanary) {
				t.Fatal("result diagnostics exposed raw cause or did not use the fixed refusal category")
			}
		})
	}
	t.Log("delivery: converter fixtures preserve exact partial per-item receipts and make any error/incomplete result nonzero and Complete=false; they do not simulate filesystem publication")
}
