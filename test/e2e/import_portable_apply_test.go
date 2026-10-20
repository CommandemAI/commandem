//go:build darwin || linux

package e2e

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/platformimport"
)

type portableApplyResponse struct {
	Format        string                             `json:"format"`
	SchemaVersion int                                `json:"schema_version"`
	Mode          string                             `json:"mode"`
	ReviewDigest  string                             `json:"review_digest"`
	Receipt       platformimport.ArchiveApplyReceipt `json:"receipt"`
	Error         string                             `json:"error,omitempty"`
}

func portableApplyArgs(request, digest, mode string) []string {
	return []string{"import", "--apply-portable", request, "--review-digest", digest, "--privacy", mode, "--json"}
}

// portableApplyFixtureBudget bounds the real compiled binary against an
// actual hang, not against ordinary scheduling delay. Measured under heavy
// machine load (2026-10-20, load avg ~70-95 on 16 cores): a single
// --preview-cursor invocation over this fixture's near-max-size (64KiB
// rule + 2MiB Markdown) content needed only ~1.8s of actual CPU
// (cpu_user_ns=1720892000) yet was starved past the previous 10s bound
// without producing a single byte of output (stdout_bytes=0,
// elapsed_ns=10002857250) -- a scheduling-contention false timeout, not a
// hang. A deadline that exists only to catch a genuine infinite loop should
// be generous, not a tight SLA; this leaves ~50x the observed CPU need as
// headroom.
const portableApplyFixtureBudget = 90 * time.Second

func portableApplyRun(c *portablePreviewCLI, stdin []byte, environment []string, args ...string) (string, string, int) {
	c.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), portableApplyFixtureBudget)
	defer cancel()
	command := exec.CommandContext(ctx, binPath, args...)
	command.Dir, command.Env = c.source, append(c.env(), environment...)
	command.Stdin = bytes.NewReader(stdin)
	var output, diagnostics bytes.Buffer
	command.Stdout, command.Stderr = &output, &diagnostics
	started := time.Now()
	err := command.Run()
	elapsed := time.Since(started)
	code := 0
	if err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			c.t.Fatal("actual private apply binary could not run")
		}
		code = exit.ExitCode()
	}
	if ctx.Err() != nil {
		portableApplyLogResources(c.t, command.ProcessState, elapsed, output.Len(), diagnostics.Len(), true)
		c.t.Fatal("actual apply exceeded its bounded fixture invocation")
	}
	portableApplyLogResources(c.t, command.ProcessState, elapsed, output.Len(), diagnostics.Len(), false)
	return output.String(), diagnostics.String(), code
}

// Successful retention may change only the already-selected archive subtree.
// Source, request, native histories, registry, dotenv, startup and child evidence
// remain byte/mode/mtime/inode qualified by the accepted preview detector.
func portableApplyProtectedTree(c *portablePreviewCLI) map[string]portablePreviewTreeEntry {
	c.t.Helper()
	tree := portablePreviewTree(c.t, c.base)
	store, err := filepath.Rel(c.base, c.store)
	if err != nil || store == "." || strings.HasPrefix(store, "..") {
		c.t.Fatal("archive exception is not a narrow fixture subtree")
	}
	for name := range tree {
		if name == store || strings.HasPrefix(name, store+string(filepath.Separator)) {
			delete(tree, name)
		}
	}
	return tree
}

func portableApplyAssertProtected(c *portablePreviewCLI, before map[string]portablePreviewTreeEntry) {
	c.t.Helper()
	if !portablePreviewTreesEqual(before, portableApplyProtectedTree(c)) {
		c.t.Fatal("actual apply changed protected sources, request, native histories, registry, dotenv, startup or fake-child evidence")
	}
}

func portableApplyRefused(c *portablePreviewCLI, stdin []byte, environment []string, category string, exit int, args ...string) {
	c.t.Helper()
	before := portablePreviewTree(c.t, c.base)
	output, diagnostics, code := portableApplyRun(c, stdin, environment, args...)
	c.assertUnchanged(before)
	if code != exit || output != "" || diagnostics != "commandem: portable_apply "+category+"\n" {
		c.t.Fatalf("actual apply preflight did not refuse cleanly: exit=%d stdout_empty=%v stderr=%q", code, output == "", diagnostics)
	}
	c.assertPrivateOutput(diagnostics)
}

func portableApplyDecode(c *portablePreviewCLI, output, diagnostics string, code int, digest, category string, complete bool, outcomes ...string) portableApplyResponse {
	c.t.Helper()
	c.assertPrivateOutput(output + diagnostics)
	decoder := json.NewDecoder(strings.NewReader(output))
	decoder.DisallowUnknownFields()
	var response portableApplyResponse
	if err := decoder.Decode(&response); err != nil {
		c.t.Fatal("called writer did not emit a content-free structured apply receipt")
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		c.t.Fatal("apply receipt contains trailing output")
	}
	expectedExit, expectedDiagnostics := 0, ""
	if category != "" {
		expectedExit, expectedDiagnostics = 1, "commandem: portable_apply "+category+"\n"
	}
	if code != expectedExit || diagnostics != expectedDiagnostics || response.Format != "commandem.portable-import-apply" || response.SchemaVersion != 1 || response.Mode != "create_only" ||
		response.ReviewDigest != digest || response.Error != category || response.Receipt.Complete != complete || len(response.Receipt.Items) != len(outcomes) {
		c.t.Fatalf("apply receipt does not match real completion/error outcome: exit=%d complete=%v error=%q", code, response.Receipt.Complete, response.Error)
	}
	if len(response.Receipt.OperationID) != 64 {
		c.t.Fatal("apply receipt lacks its generated operation identity")
	}
	if _, err := hex.DecodeString(response.Receipt.OperationID); err != nil || strings.ToLower(response.Receipt.OperationID) != response.Receipt.OperationID {
		c.t.Fatal("apply operation identity is not SHA-256")
	}
	for index, outcome := range response.Receipt.Items {
		if outcome.Index != index || outcome.Outcome != outcomes[index] || len(outcome.ArchiveID) != 64 {
			c.t.Fatal("apply receipt invented an item outcome or leaked a nongenerated identity")
		}
		if _, err := hex.DecodeString(outcome.ArchiveID); err != nil || strings.ToLower(outcome.ArchiveID) != outcome.ArchiveID {
			c.t.Fatal("apply item identity is not a generated lowercase SHA-256")
		}
	}
	return response
}

func portableApplyAssertArchives(c *portablePreviewCLI, store *platformimport.ArchiveStore, input platformimport.PreviewInput, plan platformimport.Plan, receipt platformimport.ArchiveApplyReceipt) {
	c.t.Helper()
	if receipt.OperationID != plan.Digest() {
		c.t.Fatal("CLI confused the outer review token with the core storage operation")
	}
	entries := plan.Entries()
	expectedFiles := map[string]bool{
		".platform-import.lock": true,
		platformimport.PrivateArchiveNamespace + "/_operations/" + plan.Digest() + "/intent.json":   true,
		platformimport.PrivateArchiveNamespace + "/_operations/" + plan.Digest() + "/complete.json": true,
	}
	for index, entry := range entries {
		expectedFiles[entry.Destination] = true
		expectedFiles[platformimport.PrivateArchiveNamespace+"/_proofs/"+portablePreviewHash([]byte(entry.Destination))+".json"] = true
		data, err := os.ReadFile(filepath.Join(c.store, entry.Destination))
		if err != nil || !bytes.Equal(data, entry.Bytes) || receipt.Items[index].ArchiveID != entry.ArchiveID {
			c.t.Fatal("actual apply did not retain exactly the reviewed normalized inert payload")
		}
	}
	before := portablePreviewTree(c.t, c.store)
	proofs, files := 0, 0
	for name, entry := range before {
		if entry.info.IsDir() {
			if entry.info.Mode().Perm() != 0o700 {
				c.t.Fatal("actual archive directory is not private 0700")
			}
		} else if !entry.info.Mode().IsRegular() || entry.info.Mode().Perm() != 0o600 {
			c.t.Fatal("actual archive file is not ordinary private 0600")
		}
		if entry.info.Mode().IsRegular() {
			files++
			if !expectedFiles[filepath.ToSlash(name)] {
				c.t.Fatal("actual apply retained an unreviewed payload or unexpected side file")
			}
		}
		if strings.HasPrefix(filepath.ToSlash(name), platformimport.PrivateArchiveNamespace+"/_proofs/") && entry.info.Mode().IsRegular() {
			proofs++
		}
		for _, source := range c.sources {
			if bytes.Equal(entry.data, source.Data) {
				c.t.Fatal("actual apply persisted a raw selected export")
			}
		}
	}
	if proofs != len(entries) || files != len(expectedFiles) {
		c.t.Fatal("created archives lack exactly their genuine proofs and completed operation records")
	}
	observed, err := store.Observe(input.Artifact, input.Selection)
	if err != nil || len(observed.Entries) != len(entries) {
		c.t.Fatal("real archive API could not observe actual completed CLI retention")
	}
	for index, item := range observed.Entries {
		if !item.Present || item.Owner != platformimport.ArchiveOwner || item.ArchiveID != entries[index].ArchiveID || item.ContentSHA256 != entries[index].ContentSHA256 {
			c.t.Fatal("payload ownership was not independently qualified by actual store commit evidence")
		}
	}
	if !portablePreviewTreesEqual(before, portablePreviewTree(c.t, c.store)) {
		c.t.Fatal("post-apply genuine ownership observation performed a filesystem write")
	}
}

func TestImportPortableApplyStartupPrivateArchives(t *testing.T) {
	t.Parallel()
	for _, scenario := range []struct{ name, startup, mode, order string }{
		{"canonical_standard", "canonical", "standard", "import_first"},
		{"canonical_strict", "canonical", "strict", "json_prefix"},
		{"legacy_standard", "legacy", "standard", "import_first"},
		{"legacy_strict", "legacy", "strict", "prefix_stdin"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			fixture := newPortablePreviewCLI(t, scenario.startup)
			fixture.calibrateDetectors()
			review := fixture.preview(nil, "import", "--preview-portable", fixture.requestPath, "--json")
			store, input, plan := fixture.archivePlan()
			args := portableApplyArgs(fixture.requestPath, review.ReviewDigest, scenario.mode)
			var stdin []byte
			var environment []string
			if scenario.mode == "strict" {
				environment = []string{"COMMANDEM_PRIVACY_MODE=strict"}
			}
			if scenario.order == "json_prefix" {
				args = []string{"--json", "import", "--privacy=strict", "--review-digest=" + review.ReviewDigest, "--apply-portable=" + fixture.requestPath}
			} else if scenario.order == "prefix_stdin" {
				args = []string{"--apply-portable", "-", "--review-digest", review.ReviewDigest, "--privacy", scenario.mode, "import", "--json"}
				stdin = portablePreviewJSON(t, fixture.request)
			}
			before := portableApplyProtectedTree(fixture)
			output, diagnostics, code := portableApplyRun(fixture, stdin, environment, args...)
			portableApplyAssertProtected(fixture, before)
			response := portableApplyDecode(fixture, output, diagnostics, code, review.ReviewDigest, "", true, "created", "created")
			portableApplyAssertArchives(fixture, store, input, plan, response.Receipt)
			events, err := os.ReadFile(fixture.events)
			if err != nil || string(events) != "fake-child-event\n" {
				t.Fatal("actual apply launched a fake child beyond the single calibrated event")
			}
			t.Log("delivery: actual reviewed CLI wrote exactly two proof-qualified private archives; protected trees and calibrated child evidence unchanged")
		})
	}
}

// Compiling out only the outer token comparison must make this actual tree
// assertion RED: this otherwise healthy request is eligible to create archives.
func TestImportPortableApplyWrongReviewDigestNoWrites(t *testing.T) {
	t.Parallel()
	fixture := newPortablePreviewCLI(t, "canonical")
	review := fixture.preview(nil, "import", "--preview-portable", fixture.requestPath, "--json")
	wrong := strings.Repeat("0", 64)
	if wrong == review.ReviewDigest {
		wrong = strings.Repeat("1", 64)
	}
	t.Log("delivery: actual healthy preview completed; supplied well-formed apply token differs from that observed review")
	portableApplyRefused(fixture, nil, nil, "review_changed", 1, portableApplyArgs(fixture.requestPath, wrong, "standard")...)
	t.Log("delivery: well-formed wrong token reached healthy actual selection and refused before any writer effect")
}

func TestImportPortableApplyFamilyOperandsKeepPreviewReadOnly(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"review-digest", "privacy"} {
		t.Run(name, func(t *testing.T) {
			fixture := newPortablePreviewCLI(t, "canonical")
			fixture.calibrateDetectors()
			before := portablePreviewTree(t, fixture.base)
			output, diagnostics, code := portableApplyRun(fixture, nil, nil,
				"import", "--"+name, "--", "--preview-portable", "-", "--json")
			fixture.assertUnchanged(before)
			if code != 2 || output != "" || diagnostics != "commandem: portable_preview invalid_invocation\n" {
				t.Fatal("known family string operand missed preview refusal before startup")
			}
			t.Log("delivery: registered string consumed '--'; actual preview refused the irrelevant apply operand without startup or retention")
		})
	}
}

func TestImportPortableApplyInvocationAndPrivacyRefusals(t *testing.T) {
	t.Parallel()
	for _, defect := range []string{"missing_digest", "short_digest", "uppercase_digest", "missing_privacy", "blank_privacy", "missing_json", "extra_apply", "extra_positional", "incognito", "unknown", "ambient_incognito", "ambient_unknown", "ambient_strict_standard", "chat_incognito"} {
		t.Run(defect, func(t *testing.T) {
			fixture := newPortablePreviewCLI(t, "canonical")
			// A missing request ensures privacy refusal precedes all request IO.
			args := portableApplyArgs(filepath.Join(fixture.base, "missing-request"), strings.Repeat("a", 64), "standard")
			category := "invalid_invocation"
			var environment []string
			switch defect {
			case "missing_digest":
				args = append(args[:3], args[5:]...)
			case "short_digest":
				args[4] = "aa"
			case "uppercase_digest":
				args[4] = strings.Repeat("A", 64)
			case "missing_privacy":
				args = append(args[:5], args[7:]...)
			case "blank_privacy":
				args[6] = " "
			case "missing_json":
				args = args[:7]
			case "extra_apply":
				args = append(args, "--apply")
			case "extra_positional":
				args = append(args, "private-unsupported-argument")
			case "incognito", "unknown":
				args[6], category = defect, "retention"
			case "ambient_incognito", "ambient_unknown":
				environment = []string{"COMMANDEM_PRIVACY_MODE=" + strings.TrimPrefix(defect, "ambient_")}
				category = "retention"
			case "ambient_strict_standard":
				environment, category = []string{"COMMANDEM_PRIVACY_MODE=strict"}, "retention"
			case "chat_incognito":
				args[6] = "strict"
				environment, category = []string{"COMMANDEM_CHAT_INCOGNITO=1"}, "retention"
			}
			portableApplyRefused(fixture, nil, environment, category, 2, args...)
		})
	}
}

func TestImportPortableApplyStaleSelectionRefusals(t *testing.T) {
	t.Parallel()
	for _, drift := range []string{"source_bytes_rehashed", "source_hash", "artifact", "mapping", "source_inode", "artifact_inode", "archive_root", "root_inode", "destination"} {
		t.Run(drift, func(t *testing.T) {
			fixture := newPortablePreviewCLI(t, "canonical")
			review := fixture.preview(nil, "import", "--preview-portable", fixture.requestPath, "--json")
			category := "review_changed"
			switch drift {
			case "source_bytes_rehashed", "source_hash":
				fixture.sources[0].Data[0] = 'S'
				portablePreviewWrite(t, filepath.Join(fixture.source, fixture.sources[0].Path), fixture.sources[0].Data, 0o644)
				if drift == "source_hash" {
					category = "source_hash"
				} else {
					fixture.artifact.Conversations[0].Source.SHA256 = portablePreviewHash(fixture.sources[0].Data)
					fixture.writeSelection()
				}
			case "artifact":
				fixture.artifact.Conversations[0].Title += "-changed"
				fixture.writeSelection()
			case "mapping":
				fixture.request.Mappings[0].ProjectID += "-changed"
				portablePreviewWrite(t, fixture.requestPath, portablePreviewJSON(t, fixture.request), 0o600)
			case "source_inode", "artifact_inode":
				path := filepath.Join(fixture.source, fixture.sources[0].Path)
				if drift == "artifact_inode" {
					path = filepath.Join(fixture.source, fixture.request.ArtifactPath)
				}
				old, err := os.Open(path)
				if err != nil {
					t.Fatal(err)
				}
				defer old.Close() // Pin the old inode so the replacement cannot reuse it.
				info, err := old.Stat()
				if err != nil {
					t.Fatal(err)
				}
				data, err := os.ReadFile(path)
				if err != nil || os.Rename(path, path+".retained-old-inode") != nil {
					t.Fatal("could not deliver a bounded equal-byte inode replacement")
				}
				portablePreviewWrite(t, path, data, info.Mode().Perm())
				if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
					t.Fatal(err)
				}
				replacement, err := os.Lstat(path)
				if err != nil || os.SameFile(info, replacement) || !replacement.ModTime().Equal(info.ModTime()) {
					t.Fatal("physical drift control did not deliver a distinct inode with equal bytes and mtime")
				}
			case "archive_root":
				fixture.request.ArchiveRoot = filepath.Join(fixture.base, "other-private-archive")
				if err := os.Mkdir(fixture.request.ArchiveRoot, 0o700); err != nil {
					t.Fatal(err)
				}
				portablePreviewWrite(t, fixture.requestPath, portablePreviewJSON(t, fixture.request), 0o600)
			case "root_inode":
				if err := os.Rename(fixture.store, fixture.store+"-retained-old"); err != nil {
					t.Fatal(err)
				}
				if err := os.Mkdir(fixture.store, 0o700); err != nil {
					t.Fatal(err)
				}
			case "destination":
				_, _, plan := fixture.archivePlan()
				entry := plan.Entries()[0]
				portablePreviewWrite(t, filepath.Join(fixture.store, entry.Destination), entry.Bytes, 0o600)
			}
			portableApplyRefused(fixture, nil, nil, category, 1, portableApplyArgs(fixture.requestPath, review.ReviewDigest, "standard")...)
		})
	}
}

func TestImportPortableApplyFreshNoopAndStaleReplay(t *testing.T) {
	t.Parallel()
	fixture := newPortablePreviewCLI(t, "canonical")
	first := fixture.preview(nil, "import", "--preview-portable", fixture.requestPath, "--json")
	store, input, plan := fixture.archivePlan()
	before := portableApplyProtectedTree(fixture)
	output, diagnostics, code := portableApplyRun(fixture, nil, nil, portableApplyArgs(fixture.requestPath, first.ReviewDigest, "standard")...)
	portableApplyAssertProtected(fixture, before)
	created := portableApplyDecode(fixture, output, diagnostics, code, first.ReviewDigest, "", true, "created", "created")
	portableApplyAssertArchives(fixture, store, input, plan, created.Receipt)
	portableApplyRefused(fixture, nil, nil, "review_changed", 1, portableApplyArgs(fixture.requestPath, first.ReviewDigest, "standard")...)
	fresh := fixture.preview(nil, "import", "--preview-portable", fixture.requestPath, "--json")
	if fresh.ReviewDigest == first.ReviewDigest || fresh.Preview.Summary.AlreadyPresent != 2 || fresh.Preview.Summary.Creates != 0 {
		t.Fatal("genuine committed occupancy did not require a detached fresh no-op review")
	}
	committed := portablePreviewTree(t, fixture.store)
	before = portableApplyProtectedTree(fixture)
	output, diagnostics, code = portableApplyRun(fixture, nil, nil, portableApplyArgs(fixture.requestPath, fresh.ReviewDigest, "strict")...)
	portableApplyAssertProtected(fixture, before)
	noop := portableApplyDecode(fixture, output, diagnostics, code, fresh.ReviewDigest, "", true, "already_present", "already_present")
	if noop.Receipt.OperationID == created.Receipt.OperationID {
		t.Fatal("fresh no-op receipt reused the original create operation")
	}
	after := portablePreviewTree(t, fixture.store)
	for name, entry := range committed {
		if !entry.info.IsDir() {
			current, ok := after[name]
			if !ok || !portablePreviewTreesEqual(map[string]portablePreviewTreeEntry{name: entry}, map[string]portablePreviewTreeEntry{name: current}) {
				t.Fatal("fresh no-op replaced or modified a prior payload, proof or operation record")
			}
		}
	}
	t.Log("delivery: stale create token refused with zero writes; separate fresh review produced honest no-ops without replacing committed bytes or proof")
}

func TestImportPortableApplyForeignOccupancyAndMissingRoot(t *testing.T) {
	t.Parallel()
	for _, condition := range []string{"foreign_equal_bytes", "missing_root"} {
		t.Run(condition, func(t *testing.T) {
			fixture := newPortablePreviewCLI(t, "canonical")
			review := fixture.preview(nil, "import", "--preview-portable", fixture.requestPath, "--json")
			category := "archive_setup_required"
			if condition == "foreign_equal_bytes" {
				_, _, plan := fixture.archivePlan()
				entry := plan.Entries()[0]
				portablePreviewWrite(t, filepath.Join(fixture.store, entry.Destination), entry.Bytes, 0o600)
				review = fixture.preview(nil, "import", "--preview-portable", fixture.requestPath, "--json")
				if review.Preview.Summary.Conflicts != 1 || review.Preview.Items[0].Conflict != "foreign_destination" {
					t.Fatal("foreign exact payload was confused with genuine storage ownership")
				}
				category = "preview_conflicts"
			} else {
				fixture.request.ArchiveRoot = filepath.Join(fixture.base, "not-provisioned-archive")
				portablePreviewWrite(t, fixture.requestPath, portablePreviewJSON(t, fixture.request), 0o600)
			}
			portableApplyRefused(fixture, nil, nil, category, 1, portableApplyArgs(fixture.requestPath, review.ReviewDigest, "standard")...)
		})
	}
}

func TestImportPortableApplyWriterFailureReceipt(t *testing.T) {
	t.Parallel()
	fixture := newPortablePreviewCLI(t, "canonical")
	obstruction := filepath.Join(fixture.store, platformimport.PrivateArchiveNamespace, "_staging")
	portablePreviewWrite(t, obstruction, []byte("synthetic ordinary-file staging obstruction"), 0o600)
	review := fixture.preview(nil, "import", "--preview-portable", fixture.requestPath, "--json")
	_, _, plan := fixture.archivePlan()
	before := portableApplyProtectedTree(fixture)
	blocked := portablePreviewTree(t, fixture.store)[filepath.Join(platformimport.PrivateArchiveNamespace, "_staging")]
	output, diagnostics, code := portableApplyRun(fixture, nil, nil, portableApplyArgs(fixture.requestPath, review.ReviewDigest, "standard")...)
	portableApplyAssertProtected(fixture, before)
	portableApplyDecode(fixture, output, diagnostics, code, review.ReviewDigest, "storage_type", false, "not_attempted", "not_attempted")
	after := portablePreviewTree(t, fixture.store)
	current := after[filepath.Join(platformimport.PrivateArchiveNamespace, "_staging")]
	if !portablePreviewTreesEqual(map[string]portablePreviewTreeEntry{"obstruction": blocked}, map[string]portablePreviewTreeEntry{"obstruction": current}) {
		t.Fatal("real writer failure changed the foreign staging obstruction")
	}
	for _, entry := range plan.Entries() {
		if _, err := os.Lstat(filepath.Join(fixture.store, entry.Destination)); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("pre-publication obstruction receipt claimed not-attempted after publishing a target")
		}
	}
	t.Log("delivery: actual writer reached unsafe staging and returned nonzero structured incomplete receipt; this is not an after-one-create partial certificate")
}

func TestImportPortableApplyDelimiterAndPreviewIsolation(t *testing.T) {
	t.Parallel()
	for _, startup := range []string{"canonical", "legacy"} {
		t.Run(startup, func(t *testing.T) {
			fixture := newPortablePreviewCLI(t, startup)
			fixture.calibrateDetectors()
			portableApplyRefused(fixture, nil, nil, "source_read", 2, "--apply-portable", "--", "--review-digest", strings.Repeat("a", 64), "--privacy", "standard", "--json", "import")
			fixture.refusal(nil, "invalid_invocation", "import", "--preview-portable", fixture.requestPath, "--apply", "--json")
		})
	}
}
