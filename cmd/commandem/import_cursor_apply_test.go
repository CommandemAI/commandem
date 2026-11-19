//go:build darwin || linux

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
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
)

func cursorApplyTestArgs(request, token, mode string) []string {
	return []string{"import", "--apply-cursor=" + request, "--review-digest=" + token, "--privacy=" + mode, "--json"}
}

func TestCursorImportApplyModeDetector(t *testing.T) {
	for _, test := range []struct {
		name string
		args []string
		want bool
	}{
		{"ordinary", []string{"import", "--apply", "--json"}, false},
		{"preview_only", []string{"import", "--preview-cursor=request.json", "--json"}, false},
		{"selected", []string{"import", "--apply-cursor=request.json", "--json"}, true},
		{"missing", []string{"import", "--apply-cursor"}, true},
		{"blank", []string{"import", "--apply-cursor="}, true},
		{"json_prefix", []string{"--json", "import", "--apply-cursor=request.json"}, true},
		{"mode_prefix", []string{"--apply-cursor", "request.json", "--json", "import"}, true},
		{"stdin_prefix", []string{"--apply-cursor", "-", "import", "--json"}, true},
		{"delimiter_operand", []string{"--apply-cursor", "--", "--json", "import"}, true},
		{"mode_only_prefix", []string{"--apply-cursor", "request.json", "--json"}, true},
		{"mixed_native_apply", []string{"import", "--apply-cursor=-", "--apply", "--json"}, true},
		{"mode_before_literal", []string{"import", "--apply-cursor=-", "--", "--apply"}, true},
		{"literal_only", []string{"import", "--", "--apply-cursor=-"}, false},
		{"tell_text", []string{"tell", "fixture-project", "--apply-cursor"}, false},
		{"other_verb", []string{"status", "--apply-cursor=request.json"}, false},
		{"near_spelling", []string{"import", "--apply-cursor-extra=request.json"}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			if cursorImportApplyRequested(test.args) != test.want {
				t.Fatal("reviewed Cursor mode selected the wrong startup boundary")
			}
		})
	}
	detectors := []struct {
		name string
		run  func([]string) bool
	}{
		{"preview-cursor", cursorImportPreviewRequested},
		{"apply-cursor", cursorImportApplyRequested},
		{"preview-portable", portableImportPreviewRequested},
		{"apply-portable", portableImportApplyRequested},
	}
	for _, detector := range detectors {
		for _, family := range []string{"preview-cursor", "apply-cursor", "preview-portable", "apply-portable", "review-digest", "privacy"} {
			for _, operand := range []string{"import", "--", "-"} {
				t.Run(detector.name+"_"+family+"_operand_"+operand, func(t *testing.T) {
					args := []string{"--" + family, operand, "--" + detector.name, "-", "--json", "import"}
					if !detector.run(args) {
						t.Fatal("family string operand hid the selected standalone refusal route")
					}
				})
			}
			if family != detector.name {
				t.Run(detector.name+"_as_"+family+"_operand", func(t *testing.T) {
					if detector.run([]string{"--" + family, "--" + detector.name, "--json", "import"}) {
						t.Fatal("family string value was mistaken for an import mode")
					}
				})
			}
		}
	}
}

func TestCursorImportApplyRefusesBeforeRequestRead(t *testing.T) {
	token := strings.Repeat("a", 64)
	for _, test := range []struct {
		name string
		args []string
	}{
		{"missing_mode", []string{"import", "--review-digest=" + token, "--privacy=standard", "--json"}},
		{"missing_mode_value", []string{"import", "--apply-cursor"}},
		{"blank_mode", cursorApplyTestArgs("", token, "standard")},
		{"missing_token", []string{"import", "--apply-cursor=-", "--privacy=standard", "--json"}},
		{"blank_token", cursorApplyTestArgs("-", "", "standard")},
		{"short_token", cursorApplyTestArgs("-", strings.Repeat("a", 63), "standard")},
		{"long_token", cursorApplyTestArgs("-", strings.Repeat("a", 65), "standard")},
		{"uppercase_token", cursorApplyTestArgs("-", strings.Repeat("A", 64), "standard")},
		{"nonhex_token", cursorApplyTestArgs("-", strings.Repeat("g", 64), "standard")},
		{"token_whitespace", cursorApplyTestArgs("-", " "+token, "standard")},
		{"missing_privacy", []string{"import", "--apply-cursor=-", "--review-digest=" + token, "--json"}},
		{"blank_privacy", cursorApplyTestArgs("-", token, "")},
		{"whitespace_privacy", cursorApplyTestArgs("-", token, " \t ")},
		{"missing_json", []string{"import", "--apply-cursor=-", "--review-digest=" + token, "--privacy=standard"}},
		{"json_false", append(cursorApplyTestArgs("-", token, "standard"), "--json=false")},
		{"native_apply", append(cursorApplyTestArgs("-", token, "standard"), "--apply")},
		{"native_apply_false", append(cursorApplyTestArgs("-", token, "standard"), "--apply=false")},
		{"cursor_preview", append(cursorApplyTestArgs("-", token, "standard"), "--preview-cursor=-")},
		{"portable_preview", append(cursorApplyTestArgs("-", token, "standard"), "--preview-portable=-")},
		{"portable_apply", append(cursorApplyTestArgs("-", token, "standard"), "--apply-portable=-")},
		{"unknown_flag", append(cursorApplyTestArgs("-", token, "standard"), "--unknown")},
		{"workspace_flag", append(cursorApplyTestArgs("-", token, "standard"), "--all-workspaces")},
		{"extra_positional", append(cursorApplyTestArgs("-", token, "standard"), "private-position-canary")},
		{"literal_extra", append(cursorApplyTestArgs("-", token, "standard"), "--", "--apply")},
		{"other_verb", []string{"tell", "fixture-project", "--apply-cursor=-", "--review-digest=" + token, "--privacy=standard", "--json"}},
		{"mixed_help", []string{"import", "--apply-cursor=-", "--help", "--preview-cursor=-"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			reader := &portableApplyCountingReader{}
			var output, diagnostics bytes.Buffer
			code := runCursorImportApply(test.args, reader, &output, &diagnostics, portableApplyTestLookup(nil))
			if code != 2 || reader.reads != 0 || output.Len() != 0 || diagnostics.String() != "commandem: cursor_apply invalid_invocation\n" {
				t.Fatal("invalid invocation read request input, emitted private data or changed its category")
			}
		})
	}
	// All other modes must also reject a changed apply-cursor flag. These calls
	// use counting readers, so refusal cannot be supplied by request parsing.
	for _, mode := range []string{"preview-cursor", "preview-portable", "apply-portable"} {
		t.Run("other_mode_"+mode, func(t *testing.T) {
			reader := &portableApplyCountingReader{}
			var output, diagnostics bytes.Buffer
			args := []string{"import", "--" + mode + "=-", "--apply-cursor=-", "--json"}
			code := 0
			switch mode {
			case "preview-cursor":
				code = runCursorImportPreview(args, reader, &output, &diagnostics)
			case "preview-portable":
				code = runPortableImportPreview(args, reader, &output, &diagnostics)
			case "apply-portable":
				code = runPortableImportApply(args, reader, &output, &diagnostics, portableApplyTestLookup(nil))
			}
			if code != 2 || output.Len() != 0 || reader.reads != 0 || !strings.HasSuffix(diagnostics.String(), " invalid_invocation\n") {
				t.Fatal("mixed Cursor apply entered another import mode or read its request")
			}
		})
	}
	t.Log("delivery: explicit malformed/missing token and privacy, mixed modes and unsupported invocation refuse before any request Read call")
}

func TestCursorImportApplyUsesAcceptedPrivacyAdmission(t *testing.T) {
	for _, test := range []struct {
		name, mode string
		env        map[string]string
	}{
		{"standard", "standard", nil},
		{"strict", "strict", nil},
		{"normalized", " StRiCt ", nil},
		{"incognito", "incognito", nil},
		{"unknown", "private-mode-canary", nil},
		{"ambient_standard", "strict", map[string]string{"COMMANDEM_PRIVACY_MODE": "standard"}},
		{"ambient_strict", "strict", map[string]string{"COMMANDEM_PRIVACY_MODE": "strict"}},
		{"strict_downgrade", "standard", map[string]string{"COMMANDEM_PRIVACY_MODE": "strict"}},
		{"ambient_incognito", "strict", map[string]string{"COMMANDEM_PRIVACY_MODE": "incognito"}},
		{"ambient_unknown", "standard", map[string]string{"COMMANDEM_PRIVACY_MODE": "private-mode-canary"}},
		{"ambient_whitespace", "strict", map[string]string{"COMMANDEM_PRIVACY_MODE": " \t "}},
		{"chat_incognito", "strict", map[string]string{"COMMANDEM_CHAT_INCOGNITO": "1"}},
		{"chat_unknown", "standard", map[string]string{"COMMANDEM_CHAT_INCOGNITO": "true"}},
		{"chat_zero", "standard", map[string]string{"COMMANDEM_CHAT_INCOGNITO": "0"}},
		{"chat_empty", "strict", map[string]string{"COMMANDEM_CHAT_INCOGNITO": ""}},
	} {
		t.Run(test.name, func(t *testing.T) {
			lookup := portableApplyTestLookup(test.env)
			_, admissionErr := portableImportApplyPrivacy(test.mode, lookup)
			reader := &portableApplyCountingReader{}
			var output, diagnostics bytes.Buffer
			code := runCursorImportApply(cursorApplyTestArgs("-", strings.Repeat("a", 64), test.mode), reader, &output, &diagnostics, lookup)
			wantCategory, wantReads := "request_read", 1
			if admissionErr != nil {
				wantCategory, wantReads = "retention", 0
			}
			if code != 2 || reader.reads != wantReads || output.Len() != 0 || diagnostics.String() != "commandem: cursor_apply "+wantCategory+"\n" {
				t.Fatal("Cursor apply diverged from accepted environment-only retention admission")
			}
		})
	}
	t.Log("delivery: inherited mode and Incognito decisions match accepted admission; allowed privacy reaches the actual reader, disallowed retention does not")
}

func TestCursorImportApplyStartupCredentialControl(t *testing.T) {
	portableImportStartupCredentialControl(t, []string{"import", "--apply-cursor=-", "--privacy=standard", "--json"})
}

func TestCursorImportApplyPrefixStartupCredentialControl(t *testing.T) {
	portableImportStartupCredentialControl(t, []string{"--apply-cursor", "-", "--privacy", "standard", "--json", "import"})
}

func TestCursorImportApplyFamilyOperandStartupCredentialControl(t *testing.T) {
	for _, name := range []string{"preview-cursor", "apply-cursor", "preview-portable", "apply-portable", "review-digest", "privacy"} {
		t.Run(name, func(t *testing.T) {
			portableImportStartupCredentialControl(t, []string{"--" + name, "--", "--apply-cursor", "-", "--json", "import"})
		})
	}
}

func TestCursorImportApplyHelpDoesNotReadRequest(t *testing.T) {
	reader := &portableApplyCountingReader{}
	var output, diagnostics bytes.Buffer
	code := runCursorImportApply([]string{"import", "--apply-cursor=private-request-canary", "-h"}, reader, &output, &diagnostics, portableApplyTestLookup(nil))
	if code != 0 || reader.reads != 0 || diagnostics.Len() != 0 ||
		!strings.Contains(output.String(), "commandem import --apply-cursor REQUEST.json|- --review-digest SHA256 --privacy standard|strict --json") ||
		!strings.Contains(output.String(), "opaque Markdown") || !strings.Contains(output.String(), "inactive rules") || strings.Contains(output.String(), "private-request-canary") {
		t.Fatal("standalone help read its request or lost the fixed source qualification")
	}
}

// Decode independently of production response tags, including its fixed source
// qualification. Per-item receipt assertions below are storage outcomes only.
type cursorApplyTestResponse struct {
	Format        string `json:"format"`
	SchemaVersion int    `json:"schema_version"`
	Mode          string `json:"mode"`
	ReviewDigest  string `json:"review_digest"`
	Qualification struct {
		ChatSchema     string `json:"chat_schema"`
		RuleActivation string `json:"rule_activation"`
	} `json:"qualification"`
	Receipt platformimport.ArchiveApplyReceipt `json:"receipt"`
	Error   string                             `json:"error,omitempty"`
}

func cursorApplyTestDecode(t *testing.T, output, diagnostics string, exit int, token, category string, complete bool, outcomes ...string) cursorApplyTestResponse {
	t.Helper()
	var response cursorApplyTestResponse
	decoder := json.NewDecoder(strings.NewReader(output))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&response) != nil || decoder.Decode(&struct{}{}) != io.EOF {
		t.Fatal("called writer did not emit exactly one versioned structured receipt")
	}
	wantExit, wantDiagnostic := 0, ""
	if category != "" {
		wantExit, wantDiagnostic = 1, "commandem: cursor_apply "+category+"\n"
	}
	if exit != wantExit || diagnostics != wantDiagnostic || response.Format != "commandem.cursor-import-apply" || response.SchemaVersion != 1 ||
		response.Mode != "create_only" || response.ReviewDigest != token || response.Error != category || response.Receipt.Complete != complete ||
		response.Qualification.ChatSchema != "unqualified_opaque_markdown" || response.Qualification.RuleActivation != "inactive" || len(response.Receipt.Items) != len(outcomes) {
		t.Fatal("structured apply result changed its source qualification or concealed actual completion/error")
	}
	if !portableReviewDigestValid(response.Receipt.OperationID) {
		t.Fatal("apply receipt lacks its generated core operation digest")
	}
	for index, item := range response.Receipt.Items {
		if item.Index != index || item.Outcome != outcomes[index] || !portableReviewDigestValid(item.ArchiveID) {
			t.Fatal("apply receipt changed per-item outcomes or exposed nongenerated identity")
		}
	}
	return response
}

func cursorApplyTestProtectedTree(t *testing.T, fixture cursorPreviewTestFixture) map[string]cursorPreviewTestTreeEntry {
	t.Helper()
	entries := cursorPreviewTestTree(t, fixture.base)
	for name := range entries {
		if name == fixture.request.ArchiveRoot || strings.HasPrefix(name, fixture.request.ArchiveRoot+string(filepath.Separator)) {
			delete(entries, name)
		}
	}
	return entries
}

func cursorApplyTestTreesEqual(before, after map[string]cursorPreviewTestTreeEntry) bool {
	if len(before) != len(after) {
		return false
	}
	for path, old := range before {
		current, exists := after[path]
		if !exists || !os.SameFile(old.info, current.info) || old.info.Mode() != current.info.Mode() || old.info.Size() != current.info.Size() ||
			!old.info.ModTime().Equal(current.info.ModTime()) || !bytes.Equal(old.data, current.data) {
			return false
		}
	}
	return true
}

func cursorApplyTestPrivateOutput(t *testing.T, fixture cursorPreviewTestFixture, output string) {
	t.Helper()
	for _, canary := range []string{fixture.base, fixture.request.SourceRoot, fixture.request.ArchiveRoot,
		fixture.request.OwnerID, fixture.request.WorkspaceID, fixture.request.ProjectID,
		"selected-rule-canary", "selected-chat-canary", "synthetic-private-rule", "synthetic-private-chat",
		"execution-canary", "inert-command-canary", "no-fetch-canary", "unselected-poison", "never-resolve-canary"} {
		if strings.Contains(output, canary) {
			t.Fatal("apply result exposed a root, source label, private prose or mapping identity")
		}
	}
}

func cursorApplyTestHash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func TestCursorImportApplySharedPreparationPreservesPreview(t *testing.T) {
	fixture := newCursorPreviewTestFixture(t)
	before := cursorPreviewTestTree(t, fixture.base)
	_, core, input := cursorPreviewTestCore(t, fixture)
	files := []platformimport.SelectedFile{{Path: fixture.request.Sources[0].Path, MaxBytes: platformimport.MaxRuleBytes}, {Path: fixture.request.Sources[1].Path, MaxBytes: platformimport.MaxChatBytes}}
	selected, err := platformimport.ReadSelectedFiles(fixture.request.SourceRoot, files)
	if err != nil {
		t.Fatal(err)
	}
	// This is the accepted source-specific wire calculation, independently
	// frozen here so sharing preparation cannot silently re-version the token.
	token := cursorApplyTestHash(cursorPreviewTestJSON(t, struct {
		Version  int                                 `json:"version"`
		Request  platformimport.CursorPreviewRequest `json:"request"`
		Snapshot string                              `json:"snapshot"`
		Core     string                              `json:"core"`
	}{1, fixture.request, selected.BindingDigest, core.Digest()}))
	for _, path := range []string{"-", fixture.requestPath} {
		prepared, failure := prepareCursorImport(path, bytes.NewReader(cursorPreviewTestJSON(t, fixture.request)))
		if failure != nil || !reflect.DeepEqual(prepared.request, fixture.request) || !reflect.DeepEqual(prepared.input, input) ||
			!reflect.DeepEqual(prepared.selected, selected) || prepared.preview.Digest() != core.Digest() || prepared.digest != token || prepared.store == nil {
			t.Fatal("shared preparation changed the accepted request, selected physical binding, mapped input or digests")
		}
	}
	response, encoded := cursorPreviewTestRun(t, fixture)
	if response.ReviewDigest != token || !reflect.DeepEqual(response.Preview.Items, core.Items()) || !reflect.DeepEqual(response.Preview.Summary, core.Summary()) {
		t.Fatal("preview no longer matches the accepted mapped preparation and source-specific review token")
	}
	wantWire := cursorPreviewTestResponse{Format: "commandem.cursor-import-preview", SchemaVersion: 1, Mode: "read_only", ReviewDigest: token}
	wantWire.Qualification.ChatSchema, wantWire.Qualification.RuleActivation = "unqualified_opaque_markdown", "inactive"
	wantWire.Preview.Items, wantWire.Preview.Summary = core.Items(), core.Summary()
	if encoded != string(cursorPreviewTestJSON(t, wantWire))+"\n" {
		t.Fatal("sharing Cursor preparation changed accepted preview bytes")
	}
	cursorPreviewTestTreeUnchanged(t, before, fixture.base)
	t.Log("delivery: independent accepted request/core/physical-token calculation and exact preview wire remain unchanged through shared file/stdin preparation")
}

func cursorApplyTestArchives(t *testing.T, fixture cursorPreviewTestFixture, input platformimport.PreviewInput, plan platformimport.Plan, receipt platformimport.ArchiveApplyReceipt) {
	t.Helper()
	if receipt.OperationID != plan.Digest() {
		t.Fatal("outer Cursor review token was confused with the core storage operation")
	}
	operation := platformimport.PrivateArchiveNamespace + "/_operations/" + plan.Digest()
	wantFiles := map[string]bool{".platform-import.lock": true, operation + "/intent.json": true, operation + "/complete.json": true}
	for index, entry := range plan.Entries() {
		wantFiles[entry.Destination] = true
		wantFiles[platformimport.PrivateArchiveNamespace+"/_proofs/"+cursorApplyTestHash([]byte(entry.Destination))+".json"] = true
		data, err := os.ReadFile(filepath.Join(fixture.request.ArchiveRoot, entry.Destination))
		if err != nil || !bytes.Equal(data, entry.Bytes) || receipt.Items[index].ArchiveID != entry.ArchiveID {
			t.Fatal("actual apply did not retain the exact reviewed normalized inert payload")
		}
	}
	files := 0
	for path, entry := range cursorPreviewTestTree(t, fixture.request.ArchiveRoot) {
		if entry.info.IsDir() {
			if entry.info.Mode().Perm() != 0o700 {
				t.Fatal("archive directory lost private 0700 permissions")
			}
			continue
		}
		name, err := filepath.Rel(fixture.request.ArchiveRoot, path)
		if err != nil || !entry.info.Mode().IsRegular() || entry.info.Mode().Perm() != 0o600 || !wantFiles[filepath.ToSlash(name)] {
			t.Fatal("apply wrote an unexpected file, raw export or nonprivate archive object")
		}
		files++
		for _, source := range input.Sources {
			if bytes.Equal(source.Data, entry.data) {
				t.Fatal("apply persisted a raw selected source copy")
			}
		}
	}
	if files != len(wantFiles) {
		t.Fatal("actual archives lack exact payload/proof/intent/completion records")
	}
	completed, err := os.ReadFile(filepath.Join(fixture.request.ArchiveRoot, operation, "complete.json"))
	var recorded platformimport.ArchiveApplyReceipt
	if err != nil || json.Unmarshal(completed, &recorded) != nil || !reflect.DeepEqual(recorded, receipt) {
		t.Fatal("durable completion does not match the actual CLI receipt")
	}
	store, err := platformimport.NewArchiveStore(fixture.request.ArchiveRoot)
	if err != nil {
		t.Fatal(err)
	}
	before := cursorPreviewTestTree(t, fixture.request.ArchiveRoot)
	observed, err := store.Observe(input.Artifact, input.Selection)
	if err != nil || len(observed.Entries) != len(plan.Entries()) {
		t.Fatal("real storage observation did not qualify completed archive ownership")
	}
	for index, entry := range plan.Entries() {
		actual := observed.Entries[index]
		if !actual.Present || actual.Owner != platformimport.ArchiveOwner || actual.ArchiveID != entry.ArchiveID || actual.ContentSHA256 != entry.ContentSHA256 {
			t.Fatal("archive bytes were not independently qualified by genuine commit proof")
		}
	}
	cursorPreviewTestTreeUnchanged(t, before, fixture.request.ArchiveRoot)
}

func TestCursorImportApplyActualPrivateArchives(t *testing.T) {
	for _, scenario := range []struct{ name, mode, order string }{
		{"standard_file", "standard", "file"},
		{"strict_file_json_prefix", "strict", "json_prefix"},
		{"standard_stdin_prefix", "standard", "stdin_prefix"},
		{"strict_stdin", "strict", "stdin"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			fixture := newCursorPreviewTestFixture(t)
			review, _ := cursorPreviewTestRun(t, fixture)
			artifact, core, input := cursorPreviewTestCore(t, fixture)
			plan, err := platformimport.AdmitPlan(core, core.Digest(), input)
			if err != nil {
				t.Fatal(err)
			}
			if len(artifact.Rules) != 1 || artifact.Rules[0].Active || artifact.Conversations[0].Representation != "document" || len(artifact.Conversations[0].Turns) != 0 {
				t.Fatal("healthy fixture did not deliver the accepted inert mapping")
			}
			args := cursorApplyTestArgs(fixture.requestPath, review.ReviewDigest, scenario.mode)
			reader := &portableApplyCountingReader{}
			var requestInput io.Reader = reader
			if scenario.order == "stdin" || scenario.order == "stdin_prefix" {
				requestInput = bytes.NewReader(cursorPreviewTestJSON(t, fixture.request))
				args = cursorApplyTestArgs("-", review.ReviewDigest, scenario.mode)
			}
			if scenario.order == "stdin_prefix" {
				args = []string{"--apply-cursor", "-", "--review-digest", review.ReviewDigest, "--privacy", scenario.mode, "import", "--json"}
			} else if scenario.order == "json_prefix" {
				args = []string{"--json", "import", "--privacy=strict", "--review-digest=" + review.ReviewDigest, "--apply-cursor=" + fixture.requestPath}
			}
			before := cursorApplyTestProtectedTree(t, fixture)
			var output, diagnostics bytes.Buffer
			code := runCursorImportApply(args, requestInput, &output, &diagnostics, portableApplyTestLookup(map[string]string{"COMMANDEM_PRIVACY_MODE": scenario.mode}))
			if reader.reads != 0 || !cursorApplyTestTreesEqual(before, cursorApplyTestProtectedTree(t, fixture)) {
				t.Fatal("apply changed selected originals, request or unrelated state, or read stdin for a file request")
			}
			cursorApplyTestPrivateOutput(t, fixture, output.String()+diagnostics.String())
			response := cursorApplyTestDecode(t, output.String(), diagnostics.String(), code, review.ReviewDigest, "", true, "created", "created")
			cursorApplyTestArchives(t, fixture, input, plan, response.Receipt)
		})
	}
	t.Log("delivery: Standard/Strict, file/stdin and supported prefix orders retain exactly mapped private payloads/proofs/completion while preserving all source and unrelated bytes/metadata")
}

func cursorApplyTestRefused(t *testing.T, fixture cursorPreviewTestFixture, token, category string, status int, data []byte) {
	t.Helper()
	before := cursorPreviewTestTree(t, fixture.base)
	var output, diagnostics bytes.Buffer
	code := runCursorImportApply(cursorApplyTestArgs("-", token, "standard"), bytes.NewReader(data), &output, &diagnostics, portableApplyTestLookup(nil))
	cursorPreviewTestTreeUnchanged(t, before, fixture.base)
	if code != status || output.Len() != 0 || diagnostics.String() != "commandem: cursor_apply "+category+"\n" {
		t.Fatal("pre-writer refusal did not preserve the tree and emit only its categorical result")
	}
	cursorApplyTestPrivateOutput(t, fixture, diagnostics.String())
}

// The request is otherwise healthy and eligible for creation. Omitting only
// the outer constant-time token comparison must make this real tree assertion
// RED; a request/schema preflight failure cannot satisfy the control.
func TestCursorImportApplyWrongReviewDigestNoWrites(t *testing.T) {
	fixture := newCursorPreviewTestFixture(t)
	review, _ := cursorPreviewTestRun(t, fixture)
	wrong := strings.Repeat("0", 64)
	if wrong == review.ReviewDigest {
		wrong = strings.Repeat("1", 64)
	}
	t.Log("delivery: real healthy selected preview completed; supplied well-formed apply token differs from the observed review")
	cursorApplyTestRefused(t, fixture, wrong, "review_changed", 1, cursorPreviewTestJSON(t, fixture.request))
}

func TestCursorImportApplyStaleSelectionAndSourceRefusals(t *testing.T) {
	for _, drift := range []string{"source_bytes", "source_inode", "source_root_inode", "archive_root_inode", "owner", "workspace", "project", "selection_order", "destination", "malformed_rule", "known_credential", "missing_source"} {
		t.Run(drift, func(t *testing.T) {
			fixture := newCursorPreviewTestFixture(t)
			review, _ := cursorPreviewTestRun(t, fixture)
			category := "review_changed"
			chatPath := filepath.Join(fixture.request.SourceRoot, fixture.request.Sources[1].Path)
			switch drift {
			case "source_bytes":
				data, err := os.ReadFile(chatPath)
				if err != nil {
					t.Fatal(err)
				}
				writeImportFixture(t, chatPath, string(data)+"Changed neutral content.\n")
			case "source_inode":
				old, err := os.Open(chatPath)
				if err != nil {
					t.Fatal(err)
				}
				defer old.Close()
				info, err := old.Stat()
				if err != nil {
					t.Fatal(err)
				}
				data, err := os.ReadFile(chatPath)
				if err != nil || os.Rename(chatPath, chatPath+".retained-old-inode") != nil {
					t.Fatal("could not deliver equal-byte source retarget")
				}
				writeImportFixture(t, chatPath, string(data))
				if err := os.Chtimes(chatPath, info.ModTime(), info.ModTime()); err != nil {
					t.Fatal(err)
				}
				current, err := os.Lstat(chatPath)
				if err != nil || os.SameFile(info, current) || !info.ModTime().Equal(current.ModTime()) {
					t.Fatal("physical source retarget did not preserve bytes/mtime on a distinct inode")
				}
			case "source_root_inode", "archive_root_inode":
				root := fixture.request.SourceRoot
				if drift == "archive_root_inode" {
					root = fixture.request.ArchiveRoot
				}
				if err := os.Rename(root, root+".retained-old-root"); err != nil {
					t.Fatal(err)
				}
				if err := os.Mkdir(root, 0o700); err != nil {
					t.Fatal(err)
				}
				if drift == "source_root_inode" {
					for _, source := range fixture.request.Sources {
						data, err := os.ReadFile(filepath.Join(root+".retained-old-root", source.Path))
						if err != nil {
							t.Fatal(err)
						}
						writeImportFixture(t, filepath.Join(root, source.Path), string(data))
					}
				}
			case "owner":
				fixture.request.OwnerID = "other-owner"
			case "workspace":
				fixture.request.WorkspaceID = "other-workspace"
			case "project":
				fixture.request.ProjectID = "other-project"
			case "selection_order":
				fixture.request.Sources[0], fixture.request.Sources[1] = fixture.request.Sources[1], fixture.request.Sources[0]
			case "destination":
				_, core, input := cursorPreviewTestCore(t, fixture)
				plan, err := platformimport.AdmitPlan(core, core.Digest(), input)
				if err != nil {
					t.Fatal(err)
				}
				entry := plan.Entries()[0]
				writeImportFixture(t, filepath.Join(fixture.request.ArchiveRoot, entry.Destination), string(entry.Bytes))
			case "malformed_rule":
				writeImportFixture(t, filepath.Join(fixture.request.SourceRoot, fixture.request.Sources[0].Path), "---\nalwaysApply: true\nmissing terminator\n")
				category = "invalid_frontmatter"
			case "known_credential":
				writeImportFixture(t, chatPath, "synthetic credential "+"ghp_"+strings.Repeat("A", 36))
				category = "secret"
			case "missing_source":
				fixture.request.Sources[1].Path = "exports/private-missing-source-canary.md"
				category = "source_read"
			}
			cursorApplyTestRefused(t, fixture, review.ReviewDigest, category, 1, cursorPreviewTestJSON(t, fixture.request))
		})
	}
}

func TestCursorImportApplyMalformedRequestAndForeignDestinationRefuse(t *testing.T) {
	fixture := newCursorPreviewTestFixture(t)
	review, _ := cursorPreviewTestRun(t, fixture)
	malformed := strings.Replace(string(cursorPreviewTestJSON(t, fixture.request)), `"reviewed":true`, `"reviewed":true,"private-member-canary":true`, 1)
	cursorApplyTestRefused(t, fixture, review.ReviewDigest, "cursor_request_unknown_field", 2, []byte(malformed))
	_, core, input := cursorPreviewTestCore(t, fixture)
	plan, err := platformimport.AdmitPlan(core, core.Digest(), input)
	if err != nil {
		t.Fatal(err)
	}
	entry := plan.Entries()[0]
	writeImportFixture(t, filepath.Join(fixture.request.ArchiveRoot, entry.Destination), string(entry.Bytes))
	fresh, _ := cursorPreviewTestRun(t, fixture)
	if fresh.Preview.Summary.Conflicts != 1 || fresh.Preview.Items[0].Conflict != "foreign_destination" {
		t.Fatal("fresh actual preview did not discriminate exact-byte foreign occupancy")
	}
	cursorApplyTestRefused(t, fixture, fresh.ReviewDigest, "preview_conflicts", 1, cursorPreviewTestJSON(t, fixture.request))
}

func TestCursorImportApplyWriterFailureIsStructuredAndIncomplete(t *testing.T) {
	fixture := newCursorPreviewTestFixture(t)
	obstruction := filepath.Join(fixture.request.ArchiveRoot, platformimport.PrivateArchiveNamespace, "_staging")
	writeImportFixture(t, obstruction, "synthetic ordinary-file staging obstruction")
	if err := os.Chmod(obstruction, 0o600); err != nil {
		t.Fatal(err)
	}
	review, _ := cursorPreviewTestRun(t, fixture)
	_, core, input := cursorPreviewTestCore(t, fixture)
	plan, err := platformimport.AdmitPlan(core, core.Digest(), input)
	if err != nil {
		t.Fatal(err)
	}
	protected := cursorApplyTestProtectedTree(t, fixture)
	before := cursorPreviewTestTree(t, fixture.request.ArchiveRoot)[obstruction]
	var output, diagnostics bytes.Buffer
	code := runCursorImportApply(cursorApplyTestArgs("-", review.ReviewDigest, "standard"), bytes.NewReader(cursorPreviewTestJSON(t, fixture.request)), &output, &diagnostics, portableApplyTestLookup(nil))
	cursorApplyTestPrivateOutput(t, fixture, output.String()+diagnostics.String())
	cursorApplyTestDecode(t, output.String(), diagnostics.String(), code, review.ReviewDigest, "storage_type", false, "not_attempted", "not_attempted")
	current := cursorPreviewTestTree(t, fixture.request.ArchiveRoot)[obstruction]
	if !cursorApplyTestTreesEqual(map[string]cursorPreviewTestTreeEntry{obstruction: before}, map[string]cursorPreviewTestTreeEntry{obstruction: current}) ||
		!cursorApplyTestTreesEqual(protected, cursorApplyTestProtectedTree(t, fixture)) {
		t.Fatal("called writer failure changed obstruction, source or unrelated state")
	}
	for _, entry := range plan.Entries() {
		if _, err := os.Lstat(filepath.Join(fixture.request.ArchiveRoot, entry.Destination)); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("not-attempted receipt concealed an actual published payload")
		}
	}
	t.Log("delivery: actual writer reaches staging obstruction and emits nonzero structured incomplete receipt; this pre-publication failure is not an after-one-item interruption")
}

func TestCursorImportApplyResultPreservesHonestPartialReceipt(t *testing.T) {
	const canary = "synthetic-private-cause-canary"
	token := strings.Repeat("a", 64)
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
	}{
		{"complete", complete, nil, ""},
		{"known_error", partial, fmt.Errorf("%s: %w", canary, &platformimport.ValidationError{Code: "storage_interrupted", Field: "/" + canary}), "storage_interrupted"},
		{"unknown_error", partial, errors.New(canary), "apply_failed"},
		{"incomplete_without_error", partial, nil, "apply_incomplete"},
		{"error_cannot_claim_complete", complete, errors.New(canary), "apply_failed"},
	} {
		t.Run(test.name, func(t *testing.T) {
			var output, diagnostics bytes.Buffer
			code := writeCursorImportApplyResult(&output, &diagnostics, token, test.receipt, test.err)
			outcomes := make([]string, len(test.receipt.Items))
			for index, item := range test.receipt.Items {
				outcomes[index] = item.Outcome
			}
			response := cursorApplyTestDecode(t, output.String(), diagnostics.String(), code, token, test.code, test.code == "", outcomes...)
			wanted := test.receipt
			if test.code != "" {
				wanted.Complete = false
			}
			if !reflect.DeepEqual(response.Receipt, wanted) || strings.Contains(output.String()+diagnostics.String(), canary) {
				t.Fatal("receipt conversion concealed partial outcomes, changed identity or leaked raw cause")
			}
			failedOutput := &cursorPreviewTestFailWriter{}
			diagnostics.Reset()
			if writeCursorImportApplyResult(failedOutput, &diagnostics, token, test.receipt, test.err) != 1 || failedOutput.writes != 1 ||
				diagnostics.String() != "commandem: cursor_apply output_failed\n" {
				t.Fatal("failed receipt transport hid output failure behind a storage result or exposed its raw cause")
			}
		})
	}
	t.Log("delivery: converter fixtures preserve exact partial outcomes and force nonzero/Complete=false for known, unknown and incomplete errors; they do not simulate filesystem publication")
}

func TestCursorImportApplyOutputFailureDoesNotUndoCreatedArchives(t *testing.T) {
	fixture := newCursorPreviewTestFixture(t)
	review, _ := cursorPreviewTestRun(t, fixture)
	_, core, input := cursorPreviewTestCore(t, fixture)
	plan, err := platformimport.AdmitPlan(core, core.Digest(), input)
	if err != nil {
		t.Fatal(err)
	}
	before := cursorApplyTestProtectedTree(t, fixture)
	output := &cursorPreviewTestFailWriter{}
	var diagnostics bytes.Buffer
	code := runCursorImportApply(cursorApplyTestArgs("-", review.ReviewDigest, "strict"), bytes.NewReader(cursorPreviewTestJSON(t, fixture.request)), output, &diagnostics, portableApplyTestLookup(nil))
	if code != 1 || output.writes != 1 || diagnostics.String() != "commandem: cursor_apply output_failed\n" ||
		!cursorApplyTestTreesEqual(before, cursorApplyTestProtectedTree(t, fixture)) {
		t.Fatal("failed output transport claimed success, leaked raw cause or damaged protected inputs")
	}
	// Qualify committed files independently. A broken output pipe cannot be
	// interpreted as rollback or absence of retained material.
	receipt := platformimport.ArchiveApplyReceipt{OperationID: plan.Digest(), Complete: true}
	for index, entry := range plan.Entries() {
		receipt.Items = append(receipt.Items, platformimport.ArchiveItemOutcome{Index: index, ArchiveID: entry.ArchiveID, Outcome: "created"})
	}
	cursorApplyTestArchives(t, fixture, input, plan, receipt)
	t.Log("delivery: actual writer committed both genuine archives before the delivered output writer failed; transport exits nonzero and retention remains independently observable")
}

func TestCursorImportApplyFreshNoopRequiresNewReview(t *testing.T) {
	fixture := newCursorPreviewTestFixture(t)
	first, _ := cursorPreviewTestRun(t, fixture)
	var output, diagnostics bytes.Buffer
	code := runCursorImportApply(cursorApplyTestArgs("-", first.ReviewDigest, "standard"), bytes.NewReader(cursorPreviewTestJSON(t, fixture.request)), &output, &diagnostics, portableApplyTestLookup(nil))
	created := cursorApplyTestDecode(t, output.String(), diagnostics.String(), code, first.ReviewDigest, "", true, "created", "created")
	cursorApplyTestRefused(t, fixture, first.ReviewDigest, "review_changed", 1, cursorPreviewTestJSON(t, fixture.request))
	fresh, _ := cursorPreviewTestRun(t, fixture)
	if fresh.ReviewDigest == first.ReviewDigest || fresh.Preview.Summary.AlreadyPresent != 2 || fresh.Preview.Summary.Creates != 0 {
		t.Fatal("actual committed occupancy did not require a fresh no-op review")
	}
	before := cursorPreviewTestTree(t, fixture.request.ArchiveRoot)
	protected := cursorApplyTestProtectedTree(t, fixture)
	output.Reset()
	diagnostics.Reset()
	code = runCursorImportApply(cursorApplyTestArgs("-", fresh.ReviewDigest, "strict"), bytes.NewReader(cursorPreviewTestJSON(t, fixture.request)), &output, &diagnostics, portableApplyTestLookup(nil))
	noop := cursorApplyTestDecode(t, output.String(), diagnostics.String(), code, fresh.ReviewDigest, "", true, "already_present", "already_present")
	if noop.Receipt.OperationID == created.Receipt.OperationID || !cursorApplyTestTreesEqual(protected, cursorApplyTestProtectedTree(t, fixture)) {
		t.Fatal("fresh no-op reused the original operation or changed protected inputs")
	}
	after := cursorPreviewTestTree(t, fixture.request.ArchiveRoot)
	for name, entry := range before {
		if entry.info.Mode().IsRegular() {
			current, exists := after[name]
			if !exists || !cursorApplyTestTreesEqual(map[string]cursorPreviewTestTreeEntry{name: entry}, map[string]cursorPreviewTestTreeEntry{name: current}) {
				t.Fatal("fresh no-op replaced an existing payload, proof or operation record")
			}
		}
	}
	// The fresh no-op's unchanged observation token remains valid, but its
	// core operation has already been consumed. Writer replay must be honest.
	output.Reset()
	diagnostics.Reset()
	code = runCursorImportApply(cursorApplyTestArgs("-", fresh.ReviewDigest, "strict"), bytes.NewReader(cursorPreviewTestJSON(t, fixture.request)), &output, &diagnostics, portableApplyTestLookup(nil))
	cursorApplyTestDecode(t, output.String(), diagnostics.String(), code, fresh.ReviewDigest, "storage_operation_exists", false, "not_attempted", "not_attempted")
	cursorPreviewTestTreeUnchanged(t, after, fixture.request.ArchiveRoot)
}
