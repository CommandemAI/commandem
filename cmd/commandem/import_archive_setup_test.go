//go:build darwin || linux

package main

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/platformimport"
)

func TestArchiveSetupModeDetector(t *testing.T) {
	for _, test := range []struct {
		name string
		args []string
		want bool
	}{
		{"ordinary", []string{"import", "--json"}, false},
		{"selected", []string{"import", "--setup-archive=/synthetic-root", "--json"}, true},
		{"missing", []string{"import", "--setup-archive"}, true},
		{"blank", []string{"import", "--setup-archive="}, true},
		{"prefix", []string{"--setup-archive", "/synthetic-root", "--json", "import"}, true},
		{"prefix_dash", []string{"--setup-archive", "-", "--json", "import"}, true},
		{"prefix_delimiter", []string{"--setup-archive", "--", "--json", "import"}, true},
		{"prefix_command_value", []string{"--setup-archive", "import", "--json", "import"}, true},
		{"privacy_delimiter_value", []string{"--privacy", "--", "--setup-archive", "-", "--json", "import"}, true},
		{"mode_only", []string{"--setup-archive", "/synthetic-root", "--json"}, true},
		{"mixed_native", []string{"import", "--apply", "--setup-archive=/synthetic-root", "--json"}, true},
		{"literal", []string{"import", "--", "--setup-archive=/synthetic-root"}, false},
		{"other_verb", []string{"status", "--setup-archive=/synthetic-root"}, false},
		{"message_text", []string{"tell", "fixture-project", "--setup-archive"}, false},
		{"near_spelling", []string{"import", "--setup-archive-extra=/synthetic-root"}, false},
		{"privacy_operand", []string{"--privacy", "--setup-archive", "--json", "import"}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			if archiveSetupRequested(test.args) != test.want {
				t.Fatal("setup mode selected the wrong startup boundary or consumed an operand incorrectly")
			}
		})
	}
}

func TestArchiveSetupImportFamilyOperands(t *testing.T) {
	for _, family := range []struct {
		name string
		mode func([]string) bool
	}{
		{portableImportPreviewFlag, portableImportPreviewRequested},
		{portableImportApplyFlag, portableImportApplyRequested},
		{cursorImportPreviewFlag, cursorImportPreviewRequested},
		{cursorImportApplyFlag, cursorImportApplyRequested},
	} {
		t.Run(family.name, func(t *testing.T) {
			for _, operand := range []string{"-", "--", "import"} {
				args := []string{"--setup-archive", operand, "--" + family.name, "-", "--json", "import"}
				if !family.mode(args) || !archiveSetupRequested(args) {
					t.Fatal("an import-family classifier mistook the setup string operand for a command or delimiter")
				}
			}
			if family.mode([]string{"--setup-archive", "--" + family.name, "--json", "import"}) {
				t.Fatal("a consumed setup operand selected another import mode")
			}
			if archiveSetupRequested([]string{"--" + family.name, "--setup-archive", "--json", "import"}) {
				t.Fatal("a consumed import-family operand selected setup")
			}
		})
	}
}

func TestArchiveSetupStartupCredentialControl(t *testing.T) {
	for _, args := range [][]string{
		{"import", "--setup-archive=", "--privacy=standard", "--json"},
		{"--setup-archive", "--", "--json", "import"},
		{"--privacy", "--", "--setup-archive", "-", "--json", "import"},
		{"import", "--setup-archive=", "--preview-portable=-", "--json"},
	} {
		portableImportStartupCredentialControl(t, args)
	}
}

func archiveSetupTestArgs(root, mode string) []string {
	return []string{"import", "--setup-archive=" + root, "--privacy=" + mode, "--json"}
}

func TestArchiveSetupInvocationAndPrivacyRefuseWithoutEffects(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(base, "synthetic-private-root-canary")
	// Setup has no request operand: even rejected invocations must leave stdin
	// alone, and a real missing leaf makes an accidental creation observable.
	inputPath := filepath.Join(base, "synthetic-stdin-canary")
	if err := os.WriteFile(inputPath, []byte("synthetic-private-input-canary"), 0o600); err != nil {
		t.Fatal(err)
	}
	input, err := os.Open(inputPath)
	if err != nil {
		t.Fatal(err)
	}
	oldInput := os.Stdin
	os.Stdin = input
	t.Cleanup(func() { os.Stdin = oldInput; _ = input.Close() })
	before := cursorPreviewTestTree(t, base)
	valid := archiveSetupTestArgs(root, "standard")
	for _, test := range []struct {
		name string
		args []string
		env  map[string]string
		code string
	}{
		{"missing_setup", []string{"import", "--privacy=standard", "--json"}, nil, "invalid_invocation"},
		{"missing_root_value", []string{"import", "--setup-archive"}, nil, "invalid_invocation"},
		{"blank_root", archiveSetupTestArgs("", "standard"), nil, "invalid_invocation"},
		{"missing_privacy", []string{"import", "--setup-archive=" + root, "--json"}, nil, "invalid_invocation"},
		{"blank_privacy", archiveSetupTestArgs(root, " \t "), nil, "invalid_invocation"},
		{"missing_json", valid[:len(valid)-1], nil, "invalid_invocation"},
		{"json_false", append(archiveSetupTestArgs(root, "standard"), "--json=false"), nil, "invalid_invocation"},
		{"native_apply", append(archiveSetupTestArgs(root, "standard"), "--apply=false"), nil, "invalid_invocation"},
		{"portable_preview", append(archiveSetupTestArgs(root, "standard"), "--preview-portable=-"), nil, "invalid_invocation"},
		{"portable_apply", append(archiveSetupTestArgs(root, "standard"), "--apply-portable=-"), nil, "invalid_invocation"},
		{"cursor_preview", append(archiveSetupTestArgs(root, "standard"), "--preview-cursor=-"), nil, "invalid_invocation"},
		{"cursor_apply", append(archiveSetupTestArgs(root, "standard"), "--apply-cursor=-"), nil, "invalid_invocation"},
		{"review_token", append(archiveSetupTestArgs(root, "standard"), "--review-digest="+strings.Repeat("a", 64)), nil, "invalid_invocation"},
		{"unknown_flag", append(archiveSetupTestArgs(root, "standard"), "--synthetic-private-flag-canary"), nil, "invalid_invocation"},
		{"workspace_flag", append(archiveSetupTestArgs(root, "standard"), "--all-workspaces"), nil, "invalid_invocation"},
		{"extra_position", append(archiveSetupTestArgs(root, "standard"), "synthetic-private-position-canary"), nil, "invalid_invocation"},
		{"incognito", archiveSetupTestArgs(root, "incognito"), nil, "retention"},
		{"unknown_mode", archiveSetupTestArgs(root, "synthetic-private-mode-canary"), nil, "retention"},
		{"ambient_unknown", valid, map[string]string{"COMMANDEM_PRIVACY_MODE": "synthetic-private-mode-canary"}, "retention"},
		{"ambient_incognito", archiveSetupTestArgs(root, "strict"), map[string]string{"COMMANDEM_PRIVACY_MODE": "incognito"}, "retention"},
		{"ambient_downgrade", valid, map[string]string{"COMMANDEM_PRIVACY_MODE": "strict"}, "retention"},
		{"chat_incognito", archiveSetupTestArgs(root, "strict"), map[string]string{"COMMANDEM_CHAT_INCOGNITO": "1"}, "retention"},
	} {
		t.Run(test.name, func(t *testing.T) {
			var output, diagnostics bytes.Buffer
			status := runArchiveSetup(test.args, &output, &diagnostics, portableApplyTestLookup(test.env))
			position, err := input.Seek(0, io.SeekCurrent)
			if status != 2 || output.Len() != 0 || diagnostics.String() != "commandem: archive_setup "+test.code+"\n" || err != nil || position != 0 {
				t.Fatal("invalid flags/privacy emitted a receipt, read stdin or exposed an untrusted operand")
			}
			cursorPreviewTestTreeUnchanged(t, before, base)
		})
	}
	t.Log("delivery: invalid invocation/privacy leaves a real missing leaf absent, the complete synthetic tree unchanged, and stdin unread; core counting controls separately qualify zero pre-admission I/O")
}

// Decode the new wire contract independently of production JSON tags.
type archiveSetupTestResponse struct {
	Format        string `json:"format"`
	SchemaVersion int    `json:"schema_version"`
	Mode          string `json:"mode"`
	Receipt       struct {
		Outcome       string `json:"outcome"`
		Created       bool   `json:"created"`
		Ready         bool   `json:"ready"`
		BindingDigest string `json:"binding_digest,omitempty"`
	} `json:"receipt"`
	Error string `json:"error,omitempty"`
}

func archiveSetupTestDecode(t *testing.T, output, diagnostics string, status int) archiveSetupTestResponse {
	t.Helper()
	var result archiveSetupTestResponse
	decoder := json.NewDecoder(strings.NewReader(output))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&result) != nil || decoder.Decode(&struct{}{}) != io.EOF || result.Format != "commandem.archive-root-setup" || result.SchemaVersion != 1 || result.Mode != "explicit_setup" {
		t.Fatal("setup did not emit exactly one versioned content-free result")
	}
	wantStatus, wantDiagnostic := 0, ""
	if result.Error != "" {
		wantStatus, wantDiagnostic = 1, "commandem: archive_setup "+result.Error+"\n"
	}
	if status != wantStatus || diagnostics != wantDiagnostic {
		t.Fatal("setup receipt disagreed with its process outcome or fixed diagnostic category")
	}
	return result
}

func TestArchiveSetupResultPreservesPartialOutcome(t *testing.T) {
	const canary = "synthetic-private-error-and-path-canary"
	ready := platformimport.ArchiveSetupReceipt{Outcome: "created", Created: true, Ready: true, BindingDigest: strings.Repeat("a", 64)}
	partial := platformimport.ArchiveSetupReceipt{Outcome: "created_not_ready", Created: true}
	for _, test := range []struct {
		name    string
		receipt platformimport.ArchiveSetupReceipt
		err     error
		code    string
	}{
		{"ready", ready, nil, ""},
		{"partial_known", partial, fmt.Errorf("%s: %w", canary, &platformimport.ValidationError{Code: "storage_sync", Field: "/" + canary}), "storage_sync"},
		{"partial_unknown", partial, errors.New(canary), "setup_failed"},
		{"not_created", platformimport.ArchiveSetupReceipt{Outcome: "not_created"}, errors.New(canary), "setup_failed"},
		{"incomplete_without_error", partial, nil, "setup_incomplete"},
		{"error_cannot_claim_ready", ready, errors.New(canary), "setup_failed"},
		{"unsafe_error_category", partial, &platformimport.ValidationError{Code: "/" + canary, Field: canary}, "setup_failed"},
	} {
		t.Run(test.name, func(t *testing.T) {
			var output, diagnostics bytes.Buffer
			status := writeArchiveSetupResult(&output, &diagnostics, test.receipt, test.err)
			result := archiveSetupTestDecode(t, output.String(), diagnostics.String(), status)
			wantReady, wantDigest := test.receipt.Ready, test.receipt.BindingDigest
			if test.code != "" {
				wantReady, wantDigest = false, ""
			}
			if result.Error != test.code || result.Receipt.Outcome != test.receipt.Outcome || result.Receipt.Created != test.receipt.Created || result.Receipt.Ready != wantReady || result.Receipt.BindingDigest != wantDigest || strings.Contains(output.String()+diagnostics.String(), canary) {
				t.Fatal("converter concealed a partial creation, retained an unproven binding or exposed raw cause")
			}
		})
	}
	output := &cursorPreviewTestFailWriter{}
	var diagnostics bytes.Buffer
	if writeArchiveSetupResult(output, &diagnostics, partial, errors.New(canary)) != 1 || output.writes != 1 || diagnostics.String() != "commandem: archive_setup output_failed\n" {
		t.Fatal("failed result transport exposed raw cause or concealed its own failure")
	}
	t.Log("delivery: converter fixtures preserve actual Outcome/Created and force Ready=false with no binding on error; physical post-create interruptions are qualified by the core filesystem controls")
}

func archiveSetupTestFixture(t *testing.T, parentMode os.FileMode) (base, parent, root string) {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	parent = filepath.Join(base, "synthetic-safe-parent")
	root = filepath.Join(parent, "synthetic-private-root-canary")
	if err := os.Mkdir(parent, parentMode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(parent, parentMode); err != nil {
		t.Fatal(err)
	}
	writeImportFixture(t, filepath.Join(base, "synthetic-source", "private-input-canary.md"), "synthetic-private-source-body-canary\n")
	writeImportFixture(t, filepath.Join(base, "unrelated-state", ".env"), "SYNTHETIC_SETUP_WITNESS=never-resolve-canary\n")
	writeImportFixture(t, filepath.Join(base, "unrelated-state", "settings.toml"), "privacy_mode = 'incognito'\n")
	return base, parent, root
}

func archiveSetupTestEmptyPrivateRoot(t *testing.T, root string) {
	t.Helper()
	info, err := os.Lstat(root)
	entries, readErr := os.ReadDir(root)
	if err != nil || readErr != nil || info.Mode() != os.ModeDir|0o700 || len(entries) != 0 {
		t.Fatal("directory-only setup did not retain exactly one empty exact0700 leaf")
	}
	if _, err := platformimport.NewArchiveStore(root); err != nil {
		t.Fatal("created root did not pass the unchanged archive constructor")
	}
}

func TestArchiveSetupCreatesOneLeafAndExistingReadyIsReadOnly(t *testing.T) {
	for _, test := range []struct {
		name       string
		parentMode os.FileMode
		privacy    string
	}{
		{"standard_ordinary_parent", 0o755, "standard"},
		{"strict_private_parent", 0o700, "strict"},
	} {
		t.Run(test.name, func(t *testing.T) {
			base, parent, root := archiveSetupTestFixture(t, test.parentMode)
			before := cursorPreviewTestTree(t, base)
			input, err := os.Open(filepath.Join(base, "synthetic-source", "private-input-canary.md"))
			if err != nil {
				t.Fatal(err)
			}
			oldInput := os.Stdin
			os.Stdin = input
			t.Cleanup(func() { os.Stdin = oldInput; _ = input.Close() })
			var output, diagnostics bytes.Buffer
			status := runArchiveSetup(archiveSetupTestArgs(root, test.privacy), &output, &diagnostics, portableApplyTestLookup(nil))
			result := archiveSetupTestDecode(t, output.String(), diagnostics.String(), status)
			digest, err := hex.DecodeString(result.Receipt.BindingDigest)
			if result.Error != "" || result.Receipt.Outcome != "created" || !result.Receipt.Created || !result.Receipt.Ready || err != nil || len(digest) != 32 || strings.ToLower(result.Receipt.BindingDigest) != result.Receipt.BindingDigest || strings.Contains(output.String(), base) || strings.Contains(output.String(), "canary") {
				t.Fatal("actual setup lost its creation/readiness outcome or exposed synthetic private metadata")
			}
			archiveSetupTestEmptyPrivateRoot(t, root)
			after := cursorPreviewTestTree(t, base)
			if len(after) != len(before)+1 || !os.SameFile(before[parent].info, after[parent].info) || before[parent].info.Mode() != after[parent].info.Mode() {
				t.Fatal("one-leaf setup changed parent identity/mode or created unrelated entries")
			}
			for path, previous := range before {
				current, exists := after[path]
				if !exists || path != parent && !cursorApplyTestTreesEqual(map[string]cursorPreviewTestTreeEntry{path: previous}, map[string]cursorPreviewTestTreeEntry{path: current}) {
					t.Fatal("setup damaged a source or unrelated state outside the admitted parent")
				}
			}
			// Directory admission also permits ordinary pre-existing content;
			// readiness does not claim importer ownership of that content.
			if err := os.WriteFile(filepath.Join(root, "ordinary-occupant-canary"), []byte("private-occupant-bytes-canary"), 0o600); err != nil {
				t.Fatal(err)
			}
			beforeNoop := cursorPreviewTestTree(t, base)
			output.Reset()
			diagnostics.Reset()
			status = runArchiveSetup(archiveSetupTestArgs(root, test.privacy), &output, &diagnostics, portableApplyTestLookup(nil))
			noop := archiveSetupTestDecode(t, output.String(), diagnostics.String(), status)
			if noop.Error != "" || noop.Receipt.Outcome != "already_ready" || noop.Receipt.Created || !noop.Receipt.Ready || noop.Receipt.BindingDigest != result.Receipt.BindingDigest || strings.Contains(output.String(), "canary") || strings.Contains(output.String(), base) {
				t.Fatal("existing-root setup replaced its binding, claimed a creation or exposed existing content")
			}
			cursorPreviewTestTreeUnchanged(t, beforeNoop, base)
			if position, err := input.Seek(0, io.SeekCurrent); err != nil || position != 0 {
				t.Fatal("directory setup read stdin as an import request")
			}
		})
	}
	t.Log("delivery: actual standard/strict calls create one empty private leaf and no payload/lock/journal; actual populated existing-root calls retain exact bytes, modes, timestamps and identity")
}

func TestArchiveSetupUnsafeRootsRefuseWithoutRepair(t *testing.T) {
	for _, test := range []struct {
		name string
		code string
	}{
		{"relative", "storage_path"},
		{"filesystem_root", "storage_path"},
		{"credential_path", "storage_path"},
		{"missing_parent", "storage_root"},
		{"ordinary_file", "storage_root"},
		{"broad_directory", "storage_mode"},
		{"symlink", "storage_root"},
		{"git_parent", "storage_git"},
		{"writable_parent", "storage_mode"},
	} {
		t.Run(test.name, func(t *testing.T) {
			base, parent, root := archiveSetupTestFixture(t, 0o700)
			switch test.name {
			case "relative":
				root = "synthetic-private-root-canary"
			case "filesystem_root":
				root = string(os.PathSeparator)
			case "credential_path":
				root = filepath.Join(parent, "sk-"+strings.Repeat("a", 48))
			case "missing_parent":
				root = filepath.Join(parent, "missing-parent-canary", "synthetic-private-root-canary")
			case "ordinary_file":
				writeImportFixture(t, root, "private-occupant-bytes-canary")
			case "broad_directory":
				if err := os.Mkdir(root, 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.Chmod(root, 0o755); err != nil {
					t.Fatal(err)
				}
			case "symlink":
				if err := os.Symlink(parent, root); err != nil {
					t.Fatal(err)
				}
			case "git_parent":
				writeImportFixture(t, filepath.Join(parent, ".git"), "gitdir: synthetic-private-git-canary\n")
			case "writable_parent":
				if err := os.Chmod(parent, 0o770); err != nil {
					t.Fatal(err)
				}
			}
			before := cursorPreviewTestTree(t, base)
			var output, diagnostics bytes.Buffer
			status := runArchiveSetup(archiveSetupTestArgs(root, "standard"), &output, &diagnostics, portableApplyTestLookup(nil))
			result := archiveSetupTestDecode(t, output.String(), diagnostics.String(), status)
			if result.Error != test.code || result.Receipt.Outcome != "not_created" || result.Receipt.Created || result.Receipt.Ready || result.Receipt.BindingDigest != "" || strings.Contains(output.String()+diagnostics.String(), base) || strings.Contains(output.String()+diagnostics.String(), "canary") || strings.Contains(output.String()+diagnostics.String(), "sk-"+strings.Repeat("a", 48)) {
				t.Fatal("unsafe root refusal repaired an occupant, concealed its outcome or exposed a private path")
			}
			cursorPreviewTestTreeUnchanged(t, before, base)
		})
	}
	t.Log("delivery: actual missing ancestors, occupants, symlink, Git marker and writable parent refuse with exact preserved bytes/modes/identities; setup never repairs or recursively creates")
}

func TestArchiveSetupOutputFailureRetainsCreatedDirectory(t *testing.T) {
	base, _, root := archiveSetupTestFixture(t, 0o700)
	protected := cursorPreviewTestTree(t, filepath.Join(base, "synthetic-source"))
	output := &cursorPreviewTestFailWriter{}
	var diagnostics bytes.Buffer
	status := runArchiveSetup(archiveSetupTestArgs(root, "strict"), output, &diagnostics, portableApplyTestLookup(nil))
	if status != 1 || output.writes != 1 || diagnostics.String() != "commandem: archive_setup output_failed\n" {
		t.Fatal("failed output transport reported success or exposed its private cause")
	}
	archiveSetupTestEmptyPrivateRoot(t, root)
	cursorPreviewTestTreeUnchanged(t, protected, filepath.Join(base, "synthetic-source"))
	t.Log("delivery: actual successful leaf creation remains independently observable after the output writer fails; no rollback is inferred")
}
