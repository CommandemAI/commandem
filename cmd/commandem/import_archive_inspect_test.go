//go:build darwin || linux

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/platformimport"
	"github.com/CommandemAI/commandem/internal/privacy"
)

func TestArchiveInspectionModeDetector(t *testing.T) {
	for _, test := range []struct {
		name string
		args []string
		want bool
	}{
		{"ordinary", []string{"import", "--json"}, false},
		{"root_selected", []string{"import", "--inspect-archive=/synthetic-root"}, true},
		{"operation_only", []string{"import", "--operation-id=" + strings.Repeat("a", 64)}, true},
		{"missing_root_value", []string{"import", "--inspect-archive"}, true},
		{"missing_operation_value", []string{"import", "--operation-id"}, true},
		{"blank_root", []string{"import", "--inspect-archive="}, true},
		{"blank_operation", []string{"import", "--operation-id="}, true},
		{"prefix", []string{"--inspect-archive", "/synthetic-root", "--operation-id", "-", "--json", "import"}, true},
		{"root_delimiter_value", []string{"--inspect-archive", "--", "--json", "import"}, true},
		{"operation_delimiter_value", []string{"--operation-id", "--", "--json", "import"}, true},
		{"root_command_value", []string{"--inspect-archive", "import", "--json", "import"}, true},
		{"operation_command_value", []string{"--operation-id", "import", "--json", "import"}, true},
		{"mode_only_prefix", []string{"--operation-id", "-", "--json"}, true},
		{"mixed_native", []string{"import", "--apply", "--inspect-archive=/synthetic-root"}, true},
		{"literal", []string{"import", "--", "--inspect-archive=/synthetic-root", "--operation-id=bad"}, false},
		{"other_verb", []string{"status", "--inspect-archive=/synthetic-root"}, false},
		{"message_text", []string{"tell", "fixture-project", "--operation-id"}, false},
		{"near_spelling", []string{"import", "--inspect-archive-extra=/synthetic-root"}, false},
		{"privacy_operand", []string{"--privacy", "--inspect-archive", "--json", "import"}, false},
		{"review_operand", []string{"--review-digest", "--operation-id", "--json", "import"}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			if archiveInspectionRequested(test.args) != test.want {
				t.Fatal("inspection selector selected the wrong startup boundary or consumed an operand incorrectly")
			}
		})
	}
}

func TestArchiveInspectionImportFamilyOperands(t *testing.T) {
	for _, family := range []struct {
		name string
		mode func([]string) bool
	}{
		{archiveSetupFlag, archiveSetupRequested},
		{portableImportPreviewFlag, portableImportPreviewRequested},
		{portableImportApplyFlag, portableImportApplyRequested},
		{cursorImportPreviewFlag, cursorImportPreviewRequested},
		{cursorImportApplyFlag, cursorImportApplyRequested},
	} {
		t.Run(family.name, func(t *testing.T) {
			for _, selector := range []string{archiveInspectFlag, archiveOperationFlag} {
				for _, operand := range []string{"-", "--", "import"} {
					args := []string{"--" + selector, operand, "--" + family.name, "-", "--json", "import"}
					if !family.mode(args) || !archiveInspectionRequested(args) {
						t.Fatal("an import-family classifier treated an inspection string operand as command or delimiter")
					}
				}
				if family.mode([]string{"--" + selector, "--" + family.name, "--json", "import"}) ||
					archiveInspectionRequested([]string{"--" + family.name, "--" + selector, "--json", "import"}) {
					t.Fatal("a consumed string operand selected another import mode")
				}
			}
		})
	}
}

func TestArchiveInspectionStartupCredentialControl(t *testing.T) {
	for _, args := range [][]string{
		{"import", "--inspect-archive=", "--operation-id=" + strings.Repeat("a", 64), "--json"},
		{"import", "--operation-id=" + strings.Repeat("a", 64), "--json"},
		{"--inspect-archive", "--", "--json", "import"},
		{"--operation-id", "--", "--json", "import"},
		{"import", "--inspect-archive=", "--privacy=incognito", "--json"},
	} {
		portableImportStartupCredentialControl(t, args)
	}
}

func archiveInspectionTestArgs(root, operationID string) []string {
	return []string{"import", "--inspect-archive=" + root, "--operation-id=" + operationID, "--json"}
}

func TestArchiveInspectionInvocationRefusesBeforeRootAdmission(t *testing.T) {
	base, _, root := archiveSetupTestFixture(t, 0o700)
	validID := strings.Repeat("a", 64)
	before := cursorPreviewTestTree(t, base)
	input, err := os.Open(filepath.Join(base, "synthetic-source", "private-input-canary.md"))
	if err != nil {
		t.Fatal(err)
	}
	oldInput := os.Stdin
	os.Stdin = input
	t.Cleanup(func() { os.Stdin = oldInput; _ = input.Close() })
	valid := archiveInspectionTestArgs(root, validID)
	for _, test := range []struct {
		name string
		args []string
	}{
		{"missing_root", []string{"import", "--operation-id=" + validID, "--json"}},
		{"missing_root_value", []string{"import", "--inspect-archive"}},
		{"blank_root", archiveInspectionTestArgs("", validID)},
		{"relative_root", archiveInspectionTestArgs("synthetic-private-root-canary", validID)},
		{"unclean_root", archiveInspectionTestArgs(root+"/.", validID)},
		{"control_root", archiveInspectionTestArgs(root+"\t", validID)},
		{"credential_root", archiveInspectionTestArgs(filepath.Join(base, "sk-"+strings.Repeat("a", 48)), validID)},
		{"missing_operation", []string{"import", "--inspect-archive=" + root, "--json"}},
		{"missing_operation_value", []string{"import", "--operation-id"}},
		{"blank_operation", archiveInspectionTestArgs(root, "")},
		{"short_operation", archiveInspectionTestArgs(root, strings.Repeat("a", 63))},
		{"long_operation", archiveInspectionTestArgs(root, strings.Repeat("a", 65))},
		{"uppercase_operation", archiveInspectionTestArgs(root, strings.Repeat("A", 64))},
		{"nonhex_operation", archiveInspectionTestArgs(root, strings.Repeat("g", 64))},
		{"private_operation", archiveInspectionTestArgs(root, "synthetic-private-operation-canary")},
		{"missing_json", valid[:len(valid)-1]},
		{"json_false", append(archiveInspectionTestArgs(root, validID), "--json=false")},
		{"standard_flag", append(archiveInspectionTestArgs(root, validID), "--privacy=standard")},
		{"strict_flag", append(archiveInspectionTestArgs(root, validID), "--privacy=strict")},
		{"incognito_flag", append(archiveInspectionTestArgs(root, validID), "--privacy=incognito")},
		{"native_apply", append(archiveInspectionTestArgs(root, validID), "--apply=false")},
		{"setup", append(archiveInspectionTestArgs(root, validID), "--setup-archive="+root)},
		{"portable_preview", append(archiveInspectionTestArgs(root, validID), "--preview-portable=-")},
		{"portable_apply", append(archiveInspectionTestArgs(root, validID), "--apply-portable=-")},
		{"cursor_preview", append(archiveInspectionTestArgs(root, validID), "--preview-cursor=-")},
		{"cursor_apply", append(archiveInspectionTestArgs(root, validID), "--apply-cursor=-")},
		{"review_token", append(archiveInspectionTestArgs(root, validID), "--review-digest="+validID)},
		{"unknown_flag", append(archiveInspectionTestArgs(root, validID), "--synthetic-private-flag-canary")},
		{"workspace_flag", append(archiveInspectionTestArgs(root, validID), "--all-workspaces")},
		{"extra_position", append(archiveInspectionTestArgs(root, validID), "synthetic-private-position-canary")},
		{"other_verb", []string{"status", "--inspect-archive=" + root, "--operation-id=" + validID, "--json"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			var output, diagnostics bytes.Buffer
			status := runArchiveInspection(test.args, &output, &diagnostics)
			if status != 2 || output.Len() != 0 || diagnostics.String() != "commandem: archive_inspect invalid_invocation\n" {
				t.Fatal("invalid inspection invocation emitted data, admitted the missing root or exposed an operand")
			}
			cursorPreviewTestTreeUnchanged(t, before, base)
			if position, err := input.Seek(0, io.SeekCurrent); err != nil || position != 0 {
				t.Fatal("inspection consumed stdin as a request")
			}
		})
	}
	var output, diagnostics bytes.Buffer
	if runArchiveInspection(valid, &output, &diagnostics) != 1 || output.Len() != 0 || diagnostics.String() != "commandem: archive_inspect storage_root\n" {
		t.Fatal("healthy selector did not calibrate the missing-root constructor refusal")
	}
	cursorPreviewTestTreeUnchanged(t, before, base)
	t.Log("delivery: malformed selectors refuse with status2 before an actual missing root would return status1; all mixed flags keep the tree and stdin unchanged")
}

func TestArchiveInspectionHelpDoesNotReadRoot(t *testing.T) {
	var output, diagnostics bytes.Buffer
	status := runArchiveInspection([]string{"import", "--inspect-archive=synthetic-private-root-canary", "-h"}, &output, &diagnostics)
	if status != 0 || diagnostics.Len() != 0 || !strings.Contains(output.String(), "--operation-id HEX64 --json") ||
		!strings.Contains(output.String(), "read-only; apply operation_id") || strings.Contains(output.String(), "canary") {
		t.Fatal("inspection help accessed its malformed root or exposed an operand")
	}
}

// Decode this new wire independently of the production response's JSON tags.
type archiveInspectionTestResponse struct {
	Format        string `json:"format"`
	SchemaVersion int    `json:"schema_version"`
	Mode          string `json:"mode"`
	Inspection    struct {
		OperationID        string `json:"operation_id"`
		CompletionRecorded bool   `json:"completion_recorded"`
		Items              []struct {
			Index                int    `json:"index"`
			ArchiveID            string `json:"archive_id"`
			Disposition          string `json:"disposition"`
			State                string `json:"state"`
			OwnershipOperationID string `json:"ownership_operation_id,omitempty"`
		} `json:"items"`
	} `json:"inspection"`
}

func archiveInspectionTestDecode(t *testing.T, output, diagnostics string, status int) archiveInspectionTestResponse {
	t.Helper()
	var result archiveInspectionTestResponse
	decoder := json.NewDecoder(strings.NewReader(output))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&result) != nil || decoder.Decode(&struct{}{}) != io.EOF || status != 0 || diagnostics != "" ||
		result.Format != "commandem.archive-operation-inspection" || result.SchemaVersion != 1 || result.Mode != "read_only" {
		t.Fatal("successful inspection did not emit exactly one content-free versioned read-only result")
	}
	return result
}

func TestArchiveInspectionResultIsAllOrError(t *testing.T) {
	const canary = "synthetic-private-error-canary"
	inspection := platformimport.ArchiveOperationInspection{OperationID: strings.Repeat("a", 64), CompletionRecorded: true,
		Items: []platformimport.ArchiveOperationInspectionItem{{Index: 0, ArchiveID: strings.Repeat("b", 64), Disposition: "create", State: "unverified_present"}}}
	var output, diagnostics bytes.Buffer
	status := writeArchiveInspectionResult(&output, &diagnostics, inspection, nil)
	result := archiveInspectionTestDecode(t, output.String(), diagnostics.String(), status)
	if result.Inspection.OperationID != inspection.OperationID || !result.Inspection.CompletionRecorded || len(result.Inspection.Items) != 1 || result.Inspection.Items[0].State != "unverified_present" || result.Inspection.Items[0].OwnershipOperationID != "" {
		t.Fatal("converter promoted current ownership from a historical completion record")
	}
	for _, test := range []struct {
		err  error
		code string
	}{
		{fmt.Errorf("%s: %w", canary, &platformimport.ValidationError{Code: "storage_journal", Field: "/" + canary}), "storage_journal"},
		{errors.New(canary), "inspection_failed"},
		{&platformimport.ValidationError{Code: "/" + canary, Field: canary}, "inspection_failed"},
	} {
		output.Reset()
		diagnostics.Reset()
		if writeArchiveInspectionResult(&output, &diagnostics, inspection, test.err) != 1 || output.Len() != 0 || diagnostics.String() != "commandem: archive_inspect "+test.code+"\n" {
			t.Fatal("failed observation emitted partially certified rows or leaked raw error data")
		}
		failedOutput := &cursorPreviewTestFailWriter{}
		diagnostics.Reset()
		if writeArchiveInspectionResult(failedOutput, &diagnostics, inspection, test.err) != 1 || failedOutput.writes != 0 || diagnostics.String() != "commandem: archive_inspect "+test.code+"\n" {
			t.Fatal("an observation error attempted to publish its partial result")
		}
	}
	failedOutput := &cursorPreviewTestFailWriter{}
	diagnostics.Reset()
	if writeArchiveInspectionResult(failedOutput, &diagnostics, inspection, nil) != 1 || failedOutput.writes != 1 || diagnostics.String() != "commandem: archive_inspect output_failed\n" {
		t.Fatal("output failure exposed its private cause or claimed successful transport")
	}
}

func TestArchiveInspectionActualApplyOperationAndAmbientPrivacy(t *testing.T) {
	fixture := newCursorPreviewTestFixture(t)
	review, _ := cursorPreviewTestRun(t, fixture)
	_, core, input := cursorPreviewTestCore(t, fixture)
	plan, err := platformimport.AdmitPlan(core, core.Digest(), input)
	if err != nil {
		t.Fatal(err)
	}
	store, err := platformimport.NewArchiveStore(fixture.request.ArchiveRoot)
	if err != nil {
		t.Fatal(err)
	}
	applied, err := store.Apply(context.Background(), plan, input, privacy.ModeStandard)
	if err != nil || !applied.Complete || len(applied.Items) != 2 || applied.OperationID == review.ReviewDigest {
		t.Fatal("inspection fixture did not receive a genuine completed apply operation distinct from its review token")
	}
	setup, err := platformimport.SetupArchiveRoot(context.Background(), fixture.request.ArchiveRoot, privacy.ModeStrict)
	if err != nil || !setup.Ready || setup.BindingDigest == applied.OperationID {
		t.Fatal("existing setup did not deliver a distinct diagnostic binding")
	}
	// Inspection needs only selected retained evidence, even after original
	// source/request bytes become unavailable to their old import decoders.
	if err := os.WriteFile(fixture.requestPath, []byte("private-poisoned-request-canary"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fixture.request.SourceRoot, fixture.request.Sources[0].Path), []byte("private-poisoned-source-canary"), 0o644); err != nil {
		t.Fatal(err)
	}
	stdin, err := os.Open(fixture.requestPath)
	if err != nil {
		t.Fatal(err)
	}
	oldInput := os.Stdin
	os.Stdin = stdin
	t.Cleanup(func() { os.Stdin = oldInput; _ = stdin.Close() })
	before := cursorPreviewTestTree(t, fixture.base)
	var first archiveInspectionTestResponse
	for _, mode := range []string{"standard", "strict", "incognito"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("COMMANDEM_PRIVACY_MODE", mode)
			chatIncognito := "0"
			if mode == "incognito" {
				chatIncognito = "1"
			}
			t.Setenv("COMMANDEM_CHAT_INCOGNITO", chatIncognito)
			var output, diagnostics bytes.Buffer
			status := runArchiveInspection(archiveInspectionTestArgs(fixture.request.ArchiveRoot, applied.OperationID), &output, &diagnostics)
			result := archiveInspectionTestDecode(t, output.String(), diagnostics.String(), status)
			if result.Inspection.OperationID != applied.OperationID || !result.Inspection.CompletionRecorded || len(result.Inspection.Items) != len(applied.Items) {
				t.Fatal("exact operation inspection lost genuine apply identity or historical completion")
			}
			for index, item := range result.Inspection.Items {
				if item.Index != index || item.ArchiveID != applied.Items[index].ArchiveID || item.Disposition != "create" || item.State != "owned_matching" || item.OwnershipOperationID != applied.OperationID {
					t.Fatal("inspection did not validate the actual committed target/proof/intent relationship")
				}
			}
			if first.Format == "" {
				first = result
			} else if !reflect.DeepEqual(first, result) {
				t.Fatal("ambient privacy changed a read-only operation observation")
			}
			if os.Getenv("COMMANDEM_PRIVACY_MODE") != mode || os.Getenv("COMMANDEM_CHAT_INCOGNITO") != chatIncognito {
				t.Fatal("inspection changed inherited privacy state")
			}
			cursorApplyTestPrivateOutput(t, fixture, output.String()+diagnostics.String())
			cursorPreviewTestTreeUnchanged(t, before, fixture.base)
		})
	}
	for _, selector := range []string{review.ReviewDigest, setup.BindingDigest} {
		var output, diagnostics bytes.Buffer
		if runArchiveInspection(archiveInspectionTestArgs(fixture.request.ArchiveRoot, selector), &output, &diagnostics) != 1 || output.Len() != 0 || diagnostics.String() != "commandem: archive_inspect storage_journal\n" {
			t.Fatal("valid-looking review/setup token selected an apply operation or exposed partial rows")
		}
		cursorPreviewTestTreeUnchanged(t, before, fixture.base)
	}
	failedOutput := &cursorPreviewTestFailWriter{}
	var diagnostics bytes.Buffer
	if runArchiveInspection(archiveInspectionTestArgs(fixture.request.ArchiveRoot, applied.OperationID), failedOutput, &diagnostics) != 1 || failedOutput.writes != 1 || diagnostics.String() != "commandem: archive_inspect output_failed\n" {
		t.Fatal("actual read-only inspection hid a transport failure")
	}
	cursorPreviewTestTreeUnchanged(t, before, fixture.base)
	if position, err := stdin.Seek(0, io.SeekCurrent); err != nil || position != 0 {
		t.Fatal("inspection read original request bytes from stdin")
	}
	t.Log("delivery: genuine Apply operation inspects under all three unchanged privacy environments despite changed original source/request bytes; real review/setup tokens fail exact record lookup, stdin stays unread, and successful/error/output-failure calls preserve the entire fixture tree")
}
