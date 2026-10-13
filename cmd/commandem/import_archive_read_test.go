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
	"strconv"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/platformimport"
	"github.com/CommandemAI/commandem/internal/privacy"
)

func TestArchiveReadModeDetector(t *testing.T) {
	for _, test := range []struct {
		name string
		args []string
		want bool
	}{
		{"ordinary", []string{"import", "--json"}, false},
		{"selected", []string{"import", "--read-archive=/synthetic-root"}, true},
		{"index_only", []string{"import", "--item-index=0"}, true},
		{"operation_only", []string{"import", "--operation-id=" + strings.Repeat("a", 64)}, false},
		{"inspection_only", []string{"import", "--inspect-archive=/synthetic-root", "--operation-id=bad"}, false},
		{"missing_root_value", []string{"import", "--read-archive"}, true},
		{"missing_index_value", []string{"import", "--item-index"}, true},
		{"blank_root", []string{"import", "--read-archive="}, true},
		{"blank_index", []string{"import", "--item-index="}, true},
		{"prefix", []string{"--read-archive", "/synthetic-root", "--item-index", "0", "--json", "import"}, true},
		{"root_delimiter_operand", []string{"--read-archive", "--", "--json", "import"}, true},
		{"index_command_operand", []string{"--item-index", "import", "--json", "import"}, true},
		{"operation_delimiter_operand", []string{"--operation-id", "--", "--item-index", "0", "--json", "import"}, true},
		{"mode_only_prefix", []string{"--item-index", "-", "--json"}, true},
		{"mixed_native", []string{"import", "--apply", "--read-archive=/synthetic-root"}, true},
		{"literal", []string{"import", "--", "--read-archive=/synthetic-root", "--item-index=0"}, false},
		{"other_verb", []string{"status", "--read-archive=/synthetic-root"}, false},
		{"message_text", []string{"tell", "fixture-project", "--item-index"}, false},
		{"near_spelling", []string{"import", "--read-archive-extra=/synthetic-root"}, false},
		{"read_as_privacy_operand", []string{"--privacy", "--read-archive", "--json", "import"}, false},
		{"index_as_review_operand", []string{"--review-digest", "--item-index", "--json", "import"}, false},
		{"read_as_index_operand", []string{"--item-index", "--read-archive", "--json", "import"}, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			if archiveReadRequested(test.args) != test.want {
				t.Fatal("content reader selected the wrong startup boundary or consumed a string operand incorrectly")
			}
		})
	}
}

func TestArchiveReadImportFamilyOperands(t *testing.T) {
	for _, family := range []struct {
		name string
		mode func([]string) bool
	}{
		{archiveSetupFlag, archiveSetupRequested},
		{archiveInspectFlag, archiveInspectionRequested},
		{portableImportPreviewFlag, portableImportPreviewRequested},
		{portableImportApplyFlag, portableImportApplyRequested},
		{cursorImportPreviewFlag, cursorImportPreviewRequested},
		{cursorImportApplyFlag, cursorImportApplyRequested},
	} {
		t.Run(family.name, func(t *testing.T) {
			for _, selector := range []string{archiveReadFlag, archiveItemIndexFlag} {
				for _, operand := range []string{"-", "--", "import"} {
					args := []string{"--" + selector, operand, "--" + family.name, "-", "--json", "import"}
					if !family.mode(args) || !archiveReadRequested(args) {
						t.Fatal("an import classifier treated a reader's string operand as a command or delimiter")
					}
				}
				if family.mode([]string{"--" + selector, "--" + family.name, "--json", "import"}) ||
					archiveReadRequested([]string{"--" + family.name, "--" + selector, "--json", "import"}) {
					t.Fatal("a consumed string operand selected another import mode")
				}
			}
		})
	}
}

func TestArchiveReadStartupCredentialControl(t *testing.T) {
	// Deliberately omit operation-id: otherwise the pre-existing inspector
	// catches it and masks an omitted content-reader execute route. The helper
	// calibrates the actual isolated dotenv effect before testing its absence.
	portableImportStartupCredentialControl(t, []string{"import", "--read-archive=", "--item-index=0", "--json"})
}

func archiveReadTestArgs(root, operationID, index string) []string {
	return []string{"import", "--read-archive=" + root, "--operation-id=" + operationID, "--item-index=" + index, "--json"}
}

func TestArchiveReadIndexAdmission(t *testing.T) {
	for _, value := range []int{0, 1, 9, 10, 99, 100, 255} {
		index, valid := archiveReadItemIndex(strconv.Itoa(value))
		if !valid || index != value {
			t.Fatal("canonical in-range decimal index was rejected or changed")
		}
	}
	for _, value := range []string{"", "00", "01", "000", "256", "999", "1000", "-1", "+1", " 1", "1 ", "1\n", "1.0", "1e0", "0x1", "١", "private-index-canary"} {
		if _, valid := archiveReadItemIndex(value); valid {
			t.Fatal("noncanonical or out-of-range index reached archive admission")
		}
	}
}

func TestArchiveReadInvocationRefusesBeforeRootAdmission(t *testing.T) {
	base, _, root := archiveSetupTestFixture(t, 0o700)
	operationID := strings.Repeat("a", 64)
	before := cursorPreviewTestTree(t, base)
	input, err := os.Open(filepath.Join(base, "synthetic-source", "private-input-canary.md"))
	if err != nil {
		t.Fatal("synthetic stdin fixture could not be opened")
	}
	oldInput := os.Stdin
	os.Stdin = input
	t.Cleanup(func() { os.Stdin = oldInput; _ = input.Close() })
	for _, test := range []struct {
		name string
		args []string
	}{
		{"missing_root", []string{"import", "--operation-id=" + operationID, "--item-index=0", "--json"}},
		{"missing_root_value", []string{"import", "--read-archive"}},
		{"blank_root", archiveReadTestArgs("", operationID, "0")},
		{"relative_root", archiveReadTestArgs("synthetic-private-root-canary", operationID, "0")},
		{"unclean_root", archiveReadTestArgs(root+"/.", operationID, "0")},
		{"control_root", archiveReadTestArgs(root+"\t", operationID, "0")},
		{"credential_root", archiveReadTestArgs(filepath.Join(base, "sk-"+strings.Repeat("a", 48)), operationID, "0")},
		{"missing_operation", []string{"import", "--read-archive=" + root, "--item-index=0", "--json"}},
		{"malformed_operation", archiveReadTestArgs(root, "private-operation-canary", "0")},
		{"uppercase_operation", archiveReadTestArgs(root, strings.Repeat("A", 64), "0")},
		{"missing_index", []string{"import", "--read-archive=" + root, "--operation-id=" + operationID, "--json"}},
		{"blank_index", archiveReadTestArgs(root, operationID, "")},
		{"noncanonical_index", archiveReadTestArgs(root, operationID, "00")},
		{"large_index", archiveReadTestArgs(root, operationID, "256")},
		{"private_index", archiveReadTestArgs(root, operationID, "private-index-canary")},
		{"missing_json", []string{"import", "--read-archive=" + root, "--operation-id=" + operationID, "--item-index=0"}},
		{"json_false", append(archiveReadTestArgs(root, operationID, "0"), "--json=false")},
		{"privacy", append(archiveReadTestArgs(root, operationID, "0"), "--privacy=standard")},
		{"native_apply", append(archiveReadTestArgs(root, operationID, "0"), "--apply=false")},
		{"setup", append(archiveReadTestArgs(root, operationID, "0"), "--setup-archive="+root)},
		{"inspection", append(archiveReadTestArgs(root, operationID, "0"), "--inspect-archive="+root)},
		{"portable_preview", append(archiveReadTestArgs(root, operationID, "0"), "--preview-portable=-")},
		{"portable_apply", append(archiveReadTestArgs(root, operationID, "0"), "--apply-portable=-")},
		{"cursor_preview", append(archiveReadTestArgs(root, operationID, "0"), "--preview-cursor=-")},
		{"cursor_apply", append(archiveReadTestArgs(root, operationID, "0"), "--apply-cursor=-")},
		{"review_token", append(archiveReadTestArgs(root, operationID, "0"), "--review-digest="+operationID)},
		{"unknown_flag", append(archiveReadTestArgs(root, operationID, "0"), "--private-flag-canary")},
		{"extra_position", append(archiveReadTestArgs(root, operationID, "0"), "private-position-canary")},
		{"other_verb", []string{"status", "--read-archive=" + root, "--operation-id=" + operationID, "--item-index=0", "--json"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			var output, diagnostics bytes.Buffer
			if runArchiveRead(test.args, &output, &diagnostics) != 2 || output.Len() != 0 || diagnostics.String() != "commandem: archive_read invalid_invocation\n" {
				t.Fatal("invalid content-reading invocation emitted data, accessed the missing root or exposed an operand")
			}
			cursorPreviewTestTreeUnchanged(t, before, base)
			if position, err := input.Seek(0, io.SeekCurrent); err != nil || position != 0 {
				t.Fatal("content-reading invocation consumed stdin as a request")
			}
		})
	}
	var output, diagnostics bytes.Buffer
	if runArchiveRead(archiveReadTestArgs(root, operationID, "0"), &output, &diagnostics) != 1 || output.Len() != 0 || diagnostics.String() != "commandem: archive_read storage_root\n" {
		t.Fatal("healthy selector did not calibrate the actual missing-root refusal")
	}
	cursorPreviewTestTreeUnchanged(t, before, base)
	t.Log("delivery: malformed or mixed selectors refused before the real missing root could be admitted; stdout, stdin position and all protected tree bytes/identities remain unchanged")
}

func TestArchiveReadHelpIsContentFree(t *testing.T) {
	var output, diagnostics bytes.Buffer
	if runArchiveRead([]string{"import", "--read-archive=private-root-canary", "-h"}, &output, &diagnostics) != 0 || diagnostics.Len() != 0 ||
		!strings.Contains(output.String(), "--operation-id HEX64 --item-index N --json") ||
		!strings.Contains(output.String(), "private external content") || strings.Contains(output.String(), "canary") {
		t.Fatal("content-reader help read its malformed root, exposed its operand or omitted the private external boundary")
	}
}

// Decode the envelope independently of the production response's JSON tags.
type archiveReadTestResponse struct {
	Format        string                         `json:"format"`
	SchemaVersion int                            `json:"schema_version"`
	Mode          string                         `json:"mode"`
	Item          platformimport.ArchiveItemRead `json:"item"`
}

func archiveReadTestDecode(t *testing.T, output, diagnostics string, status int) archiveReadTestResponse {
	t.Helper()
	var result archiveReadTestResponse
	decoder := json.NewDecoder(strings.NewReader(output))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&result) != nil || decoder.Decode(&struct{}{}) != io.EOF || status != 0 || diagnostics != "" ||
		result.Format != "commandem.external-archive-read" || result.SchemaVersion != 1 || result.Mode != "read_only" {
		t.Fatal("successful archive read did not emit exactly one versioned private read-only object")
	}
	return result
}

func TestArchiveReadResultIsAllOrError(t *testing.T) {
	const canary = "synthetic-private-content-error-canary"
	item := platformimport.ArchiveItemRead{OperationID: strings.Repeat("a", 64), Index: 0, OwnershipOperationID: strings.Repeat("b", 64),
		Record: platformimport.ExternalArchiveRecord{Format: "commandem.external-archive", SchemaVersion: 1, Owner: platformimport.ArchiveOwner,
			ID: strings.Repeat("c", 64), Kind: "conversation", Conversation: &platformimport.Conversation{Document: canary}}}
	var output, diagnostics bytes.Buffer
	status := writeArchiveReadResult(&output, &diagnostics, item, nil)
	result := archiveReadTestDecode(t, output.String(), diagnostics.String(), status)
	if !reflect.DeepEqual(result.Item, item) {
		t.Fatal("success conversion lost private content or attribution")
	}
	for _, test := range []struct {
		err  error
		code string
	}{
		{fmt.Errorf("%s: %w", canary, &platformimport.ValidationError{Code: "storage_ownership", Field: "/" + canary}), "storage_ownership"},
		{errors.New(canary), "read_failed"},
		{&platformimport.ValidationError{Code: "/" + canary, Field: canary}, "read_failed"},
	} {
		output.Reset()
		diagnostics.Reset()
		if writeArchiveReadResult(&output, &diagnostics, item, test.err) != 1 || output.Len() != 0 || diagnostics.String() != "commandem: archive_read "+test.code+"\n" {
			t.Fatal("failed observation emitted partial private content or leaked raw error context")
		}
		failedOutput := &cursorPreviewTestFailWriter{}
		diagnostics.Reset()
		if writeArchiveReadResult(failedOutput, &diagnostics, item, test.err) != 1 || failedOutput.writes != 0 || diagnostics.String() != "commandem: archive_read "+test.code+"\n" {
			t.Fatal("core failure attempted to publish a partial caller object")
		}
	}
	failedOutput := &cursorPreviewTestFailWriter{}
	diagnostics.Reset()
	if writeArchiveReadResult(failedOutput, &diagnostics, item, nil) != 1 || failedOutput.writes != 1 || diagnostics.String() != "commandem: archive_read output_failed\n" {
		t.Fatal("output transport failure exposed its private cause or claimed success")
	}
}

func TestArchiveReadActualApplyAndAmbientPrivacy(t *testing.T) {
	fixture := newCursorPreviewTestFixture(t)
	review, _ := cursorPreviewTestRun(t, fixture)
	_, core, input := cursorPreviewTestCore(t, fixture)
	plan, err := platformimport.AdmitPlan(core, core.Digest(), input)
	if err != nil {
		t.Fatal("synthetic accepted plan could not be admitted")
	}
	store, err := platformimport.NewArchiveStore(fixture.request.ArchiveRoot)
	if err != nil {
		t.Fatal("synthetic archive store could not be admitted")
	}
	applied, err := store.Apply(context.Background(), plan, input, privacy.ModeStandard)
	if err != nil || !applied.Complete || len(applied.Items) != 2 || applied.OperationID == review.ReviewDigest {
		t.Fatal("read fixture did not deliver a genuine completed operation distinct from its review token")
	}
	setup, err := platformimport.SetupArchiveRoot(context.Background(), fixture.request.ArchiveRoot, privacy.ModeStrict)
	if err != nil || !setup.Ready || setup.BindingDigest == applied.OperationID {
		t.Fatal("synthetic setup binding did not calibrate a distinct token domain")
	}
	expected := make([]platformimport.ExternalArchiveRecord, len(plan.Entries()))
	for index, entry := range plan.Entries() {
		if json.Unmarshal(entry.Bytes, &expected[index]) != nil || expected[index].ID != applied.Items[index].ArchiveID {
			t.Fatal("original accepted record bytes could not supply the read oracle")
		}
	}
	// Poison original inputs AFTER successful Apply. The reader must use only
	// the selected stored record, not rerun a parser or consume stdin.
	if os.WriteFile(fixture.requestPath, []byte("poisoned-original-request-canary"), 0o600) != nil ||
		os.WriteFile(filepath.Join(fixture.request.SourceRoot, fixture.request.Sources[0].Path), []byte("poisoned-original-source-canary"), 0o644) != nil {
		t.Fatal("synthetic original-input mutation could not be delivered")
	}
	stdin, err := os.Open(fixture.requestPath)
	if err != nil {
		t.Fatal("synthetic stdin could not be opened")
	}
	oldInput := os.Stdin
	os.Stdin = stdin
	t.Cleanup(func() { os.Stdin = oldInput; _ = stdin.Close() })
	before := cursorPreviewTestTree(t, fixture.base)
	for _, mode := range []string{"standard", "strict", "incognito"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("COMMANDEM_PRIVACY_MODE", mode)
			chatIncognito := "0"
			if mode == "incognito" {
				chatIncognito = "1"
			}
			t.Setenv("COMMANDEM_CHAT_INCOGNITO", chatIncognito)
			for index, record := range expected {
				var output, diagnostics bytes.Buffer
				status := runArchiveRead(archiveReadTestArgs(fixture.request.ArchiveRoot, applied.OperationID, strconv.Itoa(index)), &output, &diagnostics)
				result := archiveReadTestDecode(t, output.String(), diagnostics.String(), status)
				if result.Item.OperationID != applied.OperationID || result.Item.Index != index || result.Item.OwnershipOperationID != applied.OperationID || !reflect.DeepEqual(result.Item.Record, record) {
					t.Fatal("real CLI handler lost selected stored content, declared fidelity or actual owner attribution")
				}
				if strings.Contains(output.String(), fixture.base) || strings.Contains(output.String(), "poisoned-original") ||
					strings.Contains(output.String(), "unselected-poison") || strings.Contains(output.String(), "never-resolve-canary") {
					t.Fatal("successful content read exposed unselected files, physical roots or unrelated state")
				}
				if record.Kind == "conversation" && (result.Item.Record.Conversation.Representation != "document" || result.Item.Record.Conversation.Turns != nil) ||
					record.Kind == "rule" && result.Item.Record.Rule.Active {
					t.Fatal("opaque external document acquired native turns or an inactive rule was activated")
				}
				cursorPreviewTestTreeUnchanged(t, before, fixture.base)
			}
			if os.Getenv("COMMANDEM_PRIVACY_MODE") != mode || os.Getenv("COMMANDEM_CHAT_INCOGNITO") != chatIncognito {
				t.Fatal("explicit retained content reading changed inherited privacy state")
			}
		})
	}
	for _, selector := range []string{review.ReviewDigest, setup.BindingDigest} {
		var output, diagnostics bytes.Buffer
		if runArchiveRead(archiveReadTestArgs(fixture.request.ArchiveRoot, selector, "0"), &output, &diagnostics) != 1 || output.Len() != 0 || diagnostics.String() != "commandem: archive_read storage_journal\n" {
			t.Fatal("review or setup token admitted content from a different operation domain")
		}
		cursorPreviewTestTreeUnchanged(t, before, fixture.base)
	}
	if position, err := stdin.Seek(0, io.SeekCurrent); err != nil || position != 0 {
		t.Fatal("explicit stored record read consumed stdin")
	}
	t.Log("delivery: genuine applied document and inactive rule compare with exact accepted proposal bytes under each unchanged privacy environment; poisoned source/request and stdin are unused, alternate token domains refuse, and the complete protected tree is preserved")
}
