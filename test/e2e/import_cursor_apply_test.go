//go:build darwin || linux

package e2e

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/platformimport"
)

type cursorApplyResponse struct {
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

func cursorApplyArgs(request, digest, mode string) []string {
	return []string{"import", "--apply-cursor", request, "--review-digest", digest, "--privacy", mode, "--json"}
}

func cursorApplyArchivePlan(c *cursorPreviewCLI) (*platformimport.ArchiveStore, platformimport.PreviewInput, platformimport.Plan) {
	c.t.Helper()
	_, input, preview := c.expectedPreview()
	plan, err := platformimport.AdmitPlan(preview, preview.Digest(), input)
	if err != nil {
		c.t.Fatal("healthy actual Cursor mapping did not admit the distinct core plan")
	}
	store, err := platformimport.NewArchiveStore(c.store)
	if err != nil {
		c.t.Fatal(err)
	}
	return store, input, plan
}

func cursorApplyRefused(c *cursorPreviewCLI, stdin []byte, environment []string, category string, exit int, args ...string) {
	c.t.Helper()
	before := portablePreviewTree(c.t, c.base)
	output, diagnostics, code := portableApplyRun(c.portablePreviewCLI, stdin, environment, args...)
	// Inspect effects before diagnostics: removing only the token comparison
	// must turn the wrong-token control RED on real archive installation.
	c.assertUnchanged(before)
	if code != exit || output != "" || diagnostics != "commandem: cursor_apply "+category+"\n" {
		c.t.Fatalf("actual Cursor apply preflight did not refuse cleanly: exit=%d stdout_empty=%v stderr=%q", code, output == "", diagnostics)
	}
	c.assertCursorPrivateOutput(diagnostics)
}

func cursorApplyDecode(c *cursorPreviewCLI, output, diagnostics string, code int, digest, category string, complete bool, outcomes ...string) cursorApplyResponse {
	c.t.Helper()
	c.assertCursorPrivateOutput(output + diagnostics)
	decoder := json.NewDecoder(strings.NewReader(output))
	decoder.DisallowUnknownFields()
	var response cursorApplyResponse
	if err := decoder.Decode(&response); err != nil {
		c.t.Fatal("actual Cursor writer did not emit its content-free structured receipt")
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		c.t.Fatal("actual Cursor apply emitted trailing output")
	}
	expectedExit, expectedDiagnostics := 0, ""
	if category != "" {
		expectedExit, expectedDiagnostics = 1, "commandem: cursor_apply "+category+"\n"
	}
	if code != expectedExit || diagnostics != expectedDiagnostics || response.Format != "commandem.cursor-import-apply" || response.SchemaVersion != 1 || response.Mode != "create_only" ||
		response.ReviewDigest != digest || response.Error != category || response.Receipt.Complete != complete || len(response.Receipt.Items) != len(outcomes) ||
		response.Qualification.ChatSchema != "unqualified_opaque_markdown" || response.Qualification.RuleActivation != "inactive" {
		c.t.Fatalf("actual Cursor apply receipt drifted from its real outcome or qualification: exit=%d complete=%v error=%q", code, response.Receipt.Complete, response.Error)
	}
	if len(response.Receipt.OperationID) != 64 || strings.ToLower(response.Receipt.OperationID) != response.Receipt.OperationID {
		c.t.Fatal("actual Cursor receipt lacks its generated core operation identity")
	}
	if _, err := hex.DecodeString(response.Receipt.OperationID); err != nil {
		c.t.Fatal("actual Cursor operation identity is not SHA-256")
	}
	for index, item := range response.Receipt.Items {
		if item.Index != index || item.Outcome != outcomes[index] || len(item.ArchiveID) != 64 || strings.ToLower(item.ArchiveID) != item.ArchiveID {
			c.t.Fatal("actual Cursor receipt invented an item outcome or nongenerated identity")
		}
		if _, err := hex.DecodeString(item.ArchiveID); err != nil {
			c.t.Fatal("actual Cursor archive identity is not SHA-256")
		}
	}
	return response
}

// Removing only the new main route must make canonical_standard RED on the
// independent protected-tree assertion. The request and token are healthy;
// ordinary startup would purge the calibrated abandoned Incognito evidence.
func TestImportCursorApplyStartupPrivateArchives(t *testing.T) {
	t.Parallel()
	for _, scenario := range []struct{ name, mode, order string }{
		{"canonical_standard", "standard", "import_first"},
		{"canonical_strict", "strict", "prefix_stdin"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			fixture := newCursorPreviewCLI(t, "canonical")
			fixture.calibrateDetectors()
			review := fixture.preview(nil, nil, cursorPreviewArgs(fixture.requestPath)...)
			store, input, plan := cursorApplyArchivePlan(fixture)
			if input.Artifact.Rules[0].Active || input.Artifact.Conversations[0].Representation != "document" || len(input.Artifact.Conversations[0].Turns) != 0 {
				t.Fatal("actual mapped inputs activated rules or invented structured native history")
			}
			args := cursorApplyArgs(fixture.requestPath, review.ReviewDigest, scenario.mode)
			var stdin []byte
			var environment []string
			if scenario.mode == "strict" {
				environment = []string{"COMMANDEM_PRIVACY_MODE=strict"}
			}
			if scenario.order == "prefix_stdin" {
				args = []string{"--apply-cursor", "-", "--review-digest", review.ReviewDigest, "--privacy", scenario.mode, "import", "--json"}
				stdin = portablePreviewJSON(t, fixture.selected)
			}
			before := portableApplyProtectedTree(fixture.portablePreviewCLI)
			output, diagnostics, code := portableApplyRun(fixture.portablePreviewCLI, stdin, environment, args...)
			portableApplyAssertProtected(fixture.portablePreviewCLI, before)
			response := cursorApplyDecode(fixture, output, diagnostics, code, review.ReviewDigest, "", true, "created", "created")
			if response.Receipt.OperationID == response.ReviewDigest {
				t.Fatal("actual Cursor apply promoted its outer review token to the core operation identity")
			}
			portableApplyAssertArchives(fixture.portablePreviewCLI, store, input, plan, response.Receipt)
			events, err := os.ReadFile(fixture.events)
			if err != nil || string(events) != "fake-child-event\n" {
				t.Fatal("actual Cursor apply launched a pinned child beyond calibration")
			}
			t.Log("delivery: actual source-specific review admitted two exact inert mapped archives and genuine private proofs/intent/completion; protected source/native/startup trees and calibrated child evidence unchanged")
		})
	}
}

// A well-formed wrong token is the discriminating real-binary admission
// control. Omitting only constant-time token comparison must create archives
// and fail the full-tree assertion before any output assertion is considered.
func TestImportCursorApplyWrongReviewDigestNoWrites(t *testing.T) {
	t.Parallel()
	fixture := newCursorPreviewCLI(t, "canonical")
	fixture.calibrateDetectors()
	review := fixture.preview(nil, nil, cursorPreviewArgs(fixture.requestPath)...)
	wrong := strings.Repeat("0", 64)
	if wrong == review.ReviewDigest {
		wrong = strings.Repeat("1", 64)
	}
	t.Log("delivery: actual healthy Cursor preview completed; otherwise valid apply carries a well-formed unequal token")
	cursorApplyRefused(fixture, nil, nil, "review_changed", 1, cursorApplyArgs(fixture.requestPath, wrong, "standard")...)
	t.Log("delivery: wrong source-specific token refused without archive, source or startup effects")
}

func TestImportCursorApplyInvocationAndPrivacyRefusals(t *testing.T) {
	t.Parallel()
	for _, defect := range []string{"missing_digest", "malformed_digest", "missing_privacy", "blank_privacy", "missing_json", "native_apply", "extra_positional", "incognito", "unknown", "ambient_incognito", "ambient_unknown", "ambient_blank", "ambient_strict_standard", "chat_incognito"} {
		t.Run(defect, func(t *testing.T) {
			fixture := newCursorPreviewCLI(t, "canonical")
			// The nonexistent request makes invocation/privacy precedence
			// observable without pretending to instrument request reads.
			args := cursorApplyArgs(filepath.Join(fixture.base, "missing-request"), strings.Repeat("a", 64), "standard")
			category := "invalid_invocation"
			var environment []string
			switch defect {
			case "missing_digest":
				args = append(args[:3], args[5:]...)
			case "malformed_digest":
				args[4] = strings.Repeat("A", 64)
			case "missing_privacy":
				args = append(args[:5], args[7:]...)
			case "blank_privacy":
				args[6] = " "
			case "missing_json":
				args = args[:7]
			case "native_apply":
				args = append(args, "--apply")
			case "extra_positional":
				args = append(args, "private-unsupported-argument-canary")
			case "incognito", "unknown":
				args[6], category = defect, "retention"
			case "ambient_incognito", "ambient_unknown":
				environment = []string{"COMMANDEM_PRIVACY_MODE=" + strings.TrimPrefix(defect, "ambient_")}
				category = "retention"
			case "ambient_blank":
				environment, category = []string{"COMMANDEM_PRIVACY_MODE= "}, "retention"
			case "ambient_strict_standard":
				environment, category = []string{"COMMANDEM_PRIVACY_MODE=strict"}, "retention"
			case "chat_incognito":
				args[6] = "strict"
				environment, category = []string{"COMMANDEM_CHAT_INCOGNITO=1"}, "retention"
			}
			cursorApplyRefused(fixture, nil, environment, category, 2, args...)
			t.Log("delivery: actual binary invocation or retention refusal precedes missing request access and preserves every protected tree")
		})
	}
}

func TestImportCursorApplyFamilyOperandsAndMixedModesRefuseBeforeStartup(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"apply-cursor", "review-digest", "privacy", "preview-cursor", "apply-portable", "preview-portable"} {
		t.Run(name, func(t *testing.T) {
			fixture := newCursorPreviewCLI(t, "canonical")
			fixture.calibrateDetectors()
			args := []string{"--" + name, "--"}
			if name != "apply-cursor" {
				args = append(args, "--apply-cursor", "-")
			}
			if name != "review-digest" {
				args = append(args, "--review-digest", strings.Repeat("a", 64))
			}
			if name != "privacy" {
				args = append(args, "--privacy", "standard")
			}
			args = append(args, "import", "--json")
			before := portablePreviewTree(t, fixture.base)
			output, diagnostics, code := portableApplyRun(fixture.portablePreviewCLI, nil, nil, args...)
			fixture.assertUnchanged(before)
			if code == 0 || output != "" || strings.Count(diagnostics, "\n") != 1 || !strings.HasSuffix(diagnostics, "\n") {
				t.Fatal("known import family operand reached startup or failed to refuse with clean stdout")
			}
			cause := ""
			for _, prefix := range []string{"commandem: cursor_apply ", "commandem: cursor_preview ", "commandem: portable_apply ", "commandem: portable_preview "} {
				if strings.HasPrefix(diagnostics, prefix) {
					cause = strings.TrimSuffix(strings.TrimPrefix(diagnostics, prefix), "\n")
					break
				}
			}
			if cause == "" {
				t.Fatal("mixed import mode missed a standalone categorical refusal")
			}
			for _, char := range cause {
				if !(char >= 'a' && char <= 'z') && !(char >= '0' && char <= '9') && char != '_' {
					t.Fatal("standalone family refusal emitted raw OS context")
				}
			}
			fixture.assertCursorPrivateOutput(diagnostics)
			t.Log("delivery: actual prefix invocation consumes same-family '--' literally and remains behind standalone refusal; calibrated source/store/native/startup trees unchanged")
		})
	}
}

func TestImportCursorApplyStaleSelectionRefusals(t *testing.T) {
	t.Parallel()
	for _, drift := range []string{"source_bytes", "source_inode", "mapping", "source_root_inode", "archive_root", "archive_root_inode", "destination"} {
		t.Run(drift, func(t *testing.T) {
			fixture := newCursorPreviewCLI(t, "canonical")
			review := fixture.preview(nil, nil, cursorPreviewArgs(fixture.requestPath)...)
			switch drift {
			case "source_bytes":
				name := filepath.Join(fixture.source, fixture.selected.Sources[1].Path)
				portablePreviewWrite(t, name, append(append([]byte(nil), fixture.sources[1].Data...), []byte("changed selected bytes\n")...), 0o644)
			case "source_inode":
				name := filepath.Join(fixture.source, fixture.selected.Sources[1].Path)
				old, err := os.Open(name)
				if err != nil {
					t.Fatal(err)
				}
				defer old.Close()
				info, err := old.Stat()
				if err != nil || os.Rename(name, name+".retained-old-inode") != nil {
					t.Fatal("could not deliver a held-inode replacement")
				}
				portablePreviewWrite(t, name, fixture.sources[1].Data, info.Mode().Perm())
				if err := os.Chtimes(name, info.ModTime(), info.ModTime()); err != nil {
					t.Fatal(err)
				}
				replacement, err := os.Lstat(name)
				if err != nil || os.SameFile(info, replacement) || !info.ModTime().Equal(replacement.ModTime()) {
					t.Fatal("physical drift did not deliver equal bytes/mtime with a distinct held inode")
				}
			case "mapping":
				fixture.selected.ProjectID += "-changed"
				fixture.writeRequest()
			case "source_root_inode", "archive_root_inode":
				root := fixture.source
				if drift == "archive_root_inode" {
					root = fixture.store
				}
				old, err := os.Open(root)
				if err != nil {
					t.Fatal(err)
				}
				defer old.Close()
				info, err := old.Stat()
				if err != nil || os.Rename(root, root+"-retained-old") != nil || os.Mkdir(root, 0o700) != nil {
					t.Fatal("could not deliver a physical selected root replacement")
				}
				if drift == "source_root_inode" {
					for _, source := range fixture.sources {
						portablePreviewWrite(t, filepath.Join(root, source.Path), source.Data, 0o644)
					}
				}
				replacement, err := os.Lstat(root)
				if err != nil || os.SameFile(info, replacement) {
					t.Fatal("root drift did not deliver a distinct held directory inode")
				}
			case "archive_root":
				fixture.selected.ArchiveRoot = filepath.Join(fixture.base, "other-private-archive")
				if err := os.Mkdir(fixture.selected.ArchiveRoot, 0o700); err != nil {
					t.Fatal(err)
				}
				fixture.writeRequest()
			case "destination":
				_, _, plan := cursorApplyArchivePlan(fixture)
				entry := plan.Entries()[0]
				portablePreviewWrite(t, filepath.Join(fixture.store, entry.Destination), entry.Bytes, 0o600)
			}
			cursorApplyRefused(fixture, nil, nil, "review_changed", 1, cursorApplyArgs(fixture.requestPath, review.ReviewDigest, "standard")...)
			t.Log("delivery: actual source/mapping/root/destination drift invalidates the old source-specific review and preserves the changed evidence")
		})
	}
}

func TestImportCursorApplyFreshNoopAndUsedReview(t *testing.T) {
	t.Parallel()
	fixture := newCursorPreviewCLI(t, "canonical")
	first := fixture.preview(nil, nil, cursorPreviewArgs(fixture.requestPath)...)
	store, input, plan := cursorApplyArchivePlan(fixture)
	before := portableApplyProtectedTree(fixture.portablePreviewCLI)
	output, diagnostics, code := portableApplyRun(fixture.portablePreviewCLI, nil, nil, cursorApplyArgs(fixture.requestPath, first.ReviewDigest, "standard")...)
	portableApplyAssertProtected(fixture.portablePreviewCLI, before)
	created := cursorApplyDecode(fixture, output, diagnostics, code, first.ReviewDigest, "", true, "created", "created")
	portableApplyAssertArchives(fixture.portablePreviewCLI, store, input, plan, created.Receipt)
	cursorApplyRefused(fixture, nil, nil, "review_changed", 1, cursorApplyArgs(fixture.requestPath, first.ReviewDigest, "standard")...)
	fresh := fixture.preview(nil, nil, cursorPreviewArgs(fixture.requestPath)...)
	if fresh.ReviewDigest == first.ReviewDigest || fresh.Preview.Summary.AlreadyPresent != 2 || fresh.Preview.Summary.Creates != 0 || fresh.Preview.Summary.Conflicts != 0 {
		t.Fatal("actual committed Cursor archives did not require a fresh owned no-op review")
	}
	committed := portablePreviewTree(t, fixture.store)
	before = portableApplyProtectedTree(fixture.portablePreviewCLI)
	output, diagnostics, code = portableApplyRun(fixture.portablePreviewCLI, nil, nil, cursorApplyArgs(fixture.requestPath, fresh.ReviewDigest, "strict")...)
	portableApplyAssertProtected(fixture.portablePreviewCLI, before)
	noop := cursorApplyDecode(fixture, output, diagnostics, code, fresh.ReviewDigest, "", true, "already_present", "already_present")
	if noop.Receipt.OperationID == created.Receipt.OperationID {
		t.Fatal("fresh Cursor no-op reused the create operation identity")
	}
	after := portablePreviewTree(t, fixture.store)
	for name, entry := range committed {
		if entry.info.Mode().IsRegular() {
			current, ok := after[name]
			if !ok || !portablePreviewTreesEqual(map[string]portablePreviewTreeEntry{name: entry}, map[string]portablePreviewTreeEntry{name: current}) {
				t.Fatal("fresh Cursor no-op modified a prior payload, proof or operation record")
			}
		}
	}
	used := portablePreviewTree(t, fixture.base)
	output, diagnostics, code = portableApplyRun(fixture.portablePreviewCLI, nil, nil, cursorApplyArgs(fixture.requestPath, fresh.ReviewDigest, "strict")...)
	fixture.assertUnchanged(used)
	replay := cursorApplyDecode(fixture, output, diagnostics, code, fresh.ReviewDigest, "storage_operation_exists", false, "not_attempted", "not_attempted")
	if replay.Receipt.OperationID != noop.Receipt.OperationID {
		t.Fatal("used Cursor review refusal invented another operation identity")
	}
	t.Log("delivery: stale create token refused; fresh committed review generated exact owned no-ops; repeating that used core review returned its unchanged operation refusal and no filesystem effects")
}

func TestImportCursorApplyForeignOccupancyAndMissingRoot(t *testing.T) {
	t.Parallel()
	for _, condition := range []string{"foreign_equal_bytes", "missing_root", "known_credential"} {
		t.Run(condition, func(t *testing.T) {
			fixture := newCursorPreviewCLI(t, "canonical")
			review := fixture.preview(nil, nil, cursorPreviewArgs(fixture.requestPath)...)
			category := "archive_setup_required"
			switch condition {
			case "foreign_equal_bytes":
				_, _, plan := cursorApplyArchivePlan(fixture)
				entry := plan.Entries()[0]
				portablePreviewWrite(t, filepath.Join(fixture.store, entry.Destination), entry.Bytes, 0o600)
				review = fixture.preview(nil, nil, cursorPreviewArgs(fixture.requestPath)...)
				if review.Preview.Summary.Conflicts != 1 || review.Preview.Items[0].Conflict != "foreign_destination" || review.Preview.Summary.AlreadyPresent != 0 {
					t.Fatal("actual foreign exact bytes were confused with genuine Cursor archive ownership")
				}
				category = "preview_conflicts"
			case "missing_root":
				fixture.selected.ArchiveRoot = filepath.Join(fixture.base, "not-provisioned-archive")
				fixture.writeRequest()
			case "known_credential":
				name := filepath.Join(fixture.source, fixture.selected.Sources[1].Path)
				portablePreviewWrite(t, name, []byte("synthetic credential: sk-ant-"+strings.Repeat("q", 32)), 0o644)
				category = "secret"
			}
			cursorApplyRefused(fixture, nil, nil, category, 1, cursorApplyArgs(fixture.requestPath, review.ReviewDigest, "standard")...)
			t.Log("delivery: real foreign exact bytes, absent setup or known credential refuse without archive installation or partial output")
		})
	}
}

func TestImportCursorApplyWriterFailureReceipt(t *testing.T) {
	t.Parallel()
	fixture := newCursorPreviewCLI(t, "canonical")
	obstruction := filepath.Join(fixture.store, platformimport.PrivateArchiveNamespace, "_staging")
	portablePreviewWrite(t, obstruction, []byte("synthetic ordinary-file staging obstruction"), 0o600)
	review := fixture.preview(nil, nil, cursorPreviewArgs(fixture.requestPath)...)
	_, _, plan := cursorApplyArchivePlan(fixture)
	before := portableApplyProtectedTree(fixture.portablePreviewCLI)
	name := filepath.Join(platformimport.PrivateArchiveNamespace, "_staging")
	blocked := portablePreviewTree(t, fixture.store)[name]
	output, diagnostics, code := portableApplyRun(fixture.portablePreviewCLI, nil, nil, cursorApplyArgs(fixture.requestPath, review.ReviewDigest, "standard")...)
	portableApplyAssertProtected(fixture.portablePreviewCLI, before)
	response := cursorApplyDecode(fixture, output, diagnostics, code, review.ReviewDigest, "storage_type", false, "not_attempted", "not_attempted")
	if response.Receipt.OperationID != plan.Digest() {
		t.Fatal("actual Cursor writer failure lost the admitted core operation identity")
	}
	after := portablePreviewTree(t, fixture.store)
	current := after[name]
	if !portablePreviewTreesEqual(map[string]portablePreviewTreeEntry{"obstruction": blocked}, map[string]portablePreviewTreeEntry{"obstruction": current}) {
		t.Fatal("actual Cursor writer failure replaced its foreign staging obstruction")
	}
	for _, entry := range plan.Entries() {
		if _, err := os.Lstat(filepath.Join(fixture.store, entry.Destination)); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("actual pre-publication obstruction retained a target despite not-attempted receipt")
		}
	}
	if _, err := os.Lstat(filepath.Join(fixture.store, platformimport.PrivateArchiveNamespace, "_operations", plan.Digest(), "complete.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("incomplete Cursor writer persisted a completed operation")
	}
	t.Log("delivery: actual binary reached the writer's ordinary-file staging obstruction and returned nonzero incomplete not-attempted outcomes; no after-one-item interruption or rollback certificate is claimed")
}
