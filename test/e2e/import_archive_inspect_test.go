//go:build darwin || linux

package e2e

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/platformimport"
)

type archiveInspectCLIResponse struct {
	Format        string                                    `json:"format"`
	SchemaVersion int                                       `json:"schema_version"`
	Mode          string                                    `json:"mode"`
	Inspection    platformimport.ArchiveOperationInspection `json:"inspection"`
}

func archiveInspectCLIArgs(root, operation string) []string {
	return []string{"import", "--inspect-archive", root, "--operation-id", operation, "--json"}
}

// Actual accepted preview/apply, not invented journal structs or a fixture
// shell that prints successful-looking metadata. No native/provider call.
func archiveInspectCLIApply(c *portablePreviewCLI) (portablePreviewResponse, platformimport.Plan, platformimport.ArchiveApplyReceipt) {
	c.t.Helper()
	review := c.preview(nil, "import", "--preview-portable", c.requestPath, "--json")
	store, input, plan := c.archivePlan()
	before := portableApplyProtectedTree(c)
	output, diagnostics, code := portableApplyRun(c, nil, nil, portableApplyArgs(c.requestPath, review.ReviewDigest, "standard")...)
	portableApplyAssertProtected(c, before)
	response := portableApplyDecode(c, output, diagnostics, code, review.ReviewDigest, "", true, "created", "created")
	portableApplyAssertArchives(c, store, input, plan, response.Receipt)
	if response.Receipt.OperationID == review.ReviewDigest {
		c.t.Fatal("actual apply did not discriminate core operation from outer review token")
	}
	return review, plan, response.Receipt
}

func archiveInspectCLIRead(c *portablePreviewCLI, environment []string, receipt platformimport.ArchiveApplyReceipt, args ...string) platformimport.ArchiveOperationInspection {
	c.t.Helper()
	before := portablePreviewTree(c.t, c.base)
	output, diagnostics, code := portableApplyRun(c, []byte("private-unread-inspection-stdin-canary"), environment, args...)
	// This effects assertion precedes parsing. A compiled-out main boundary must
	// become RED on startup cleanup even if the normal parser subsequently errs.
	c.assertUnchanged(before)
	c.assertPrivateOutput(output + diagnostics)
	decoder := json.NewDecoder(strings.NewReader(output))
	decoder.DisallowUnknownFields()
	var response archiveInspectCLIResponse
	if err := decoder.Decode(&response); err != nil {
		c.t.Fatal("actual exact-operation inspector did not emit a bounded typed response")
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		c.t.Fatal("inspection emitted trailing or partial unrelated output")
	}
	if code != 0 || diagnostics != "" || response.Format != "commandem.archive-operation-inspection" || response.SchemaVersion != 1 || response.Mode != "read_only" || response.Inspection.OperationID != receipt.OperationID || len(response.Inspection.Items) != len(receipt.Items) {
		c.t.Fatal("inspection did not select the actual operation or versioned read-only contract")
	}
	exactChoice := func(value string, choices ...string) bool {
		for _, choice := range choices {
			if value == choice {
				return true
			}
		}
		return false
	}
	for index, item := range response.Inspection.Items {
		if item.Index != index || item.ArchiveID != receipt.Items[index].ArchiveID || !exactChoice(item.Disposition, "create", "already_present", "duplicate") || !exactChoice(item.State, "absent", "unverified_present", "owned_matching") {
			c.t.Fatal("inspection invented item order, identities, declared dispositions or current state")
		}
		if item.State == "owned_matching" {
			if len(item.OwnershipOperationID) != 64 {
				c.t.Fatal("current ownership lacks its actual creating operation identity")
			}
		} else if item.OwnershipOperationID != "" {
			c.t.Fatal("unverified/absent state invented a current ownership operation")
		}
	}
	return response.Inspection
}

func archiveInspectCLIRefused(c *portablePreviewCLI, exit int, args ...string) {
	c.t.Helper()
	before := portablePreviewTree(c.t, c.base)
	output, diagnostics, code := portableApplyRun(c, nil, nil, args...)
	c.assertUnchanged(before)
	c.assertPrivateOutput(output + diagnostics)
	if code != exit || output != "" || !strings.HasPrefix(diagnostics, "commandem: archive_inspect ") || strings.Count(diagnostics, "\n") != 1 || !strings.HasSuffix(diagnostics, "\n") {
		c.t.Fatalf("inspection refusal was not clean/all-or-error: exit=%d stdout_empty=%v", code, output == "")
	}
	category := strings.TrimSuffix(strings.TrimPrefix(diagnostics, "commandem: archive_inspect "), "\n")
	if category == "" {
		c.t.Fatal("inspection lost the fixed refusal cause")
	}
	for _, char := range category {
		if !(char >= 'a' && char <= 'z') && !(char >= '0' && char <= '9') && char != '_' {
			c.t.Fatal("inspection refusal exposed raw paths/errors instead of a category")
		}
	}
}

// canonical/import_first is the qualifying real-main omission selector.
func TestImportArchiveInspectStartupBoundaryControls(t *testing.T) {
	t.Parallel()
	for _, startup := range []string{"canonical", "legacy"} {
		t.Run(startup, func(t *testing.T) {
			for _, order := range []string{"import_first", "prefix"} {
				t.Run(order, func(t *testing.T) {
					fixture := newPortablePreviewCLI(t, startup)
					fixture.calibrateDetectors()
					_, _, receipt := archiveInspectCLIApply(fixture)
					args := archiveInspectCLIArgs(fixture.store, receipt.OperationID)
					if order == "prefix" {
						args = []string{"--operation-id=" + receipt.OperationID, "--json", "--inspect-archive", fixture.store, "import"}
					}
					observed := archiveInspectCLIRead(fixture, nil, receipt, args...)
					if !observed.CompletionRecorded {
						t.Fatal("actual completed operation lost its historical completion")
					}
					for _, item := range observed.Items {
						if item.State != "owned_matching" || item.OwnershipOperationID != receipt.OperationID {
							t.Fatal("actual completed operation lacks current proof-qualified ownership")
						}
					}
					t.Log("delivery: actual preview/apply selected core receipt.operation_id; calibrated actual binary inspection preserved complete store, sources, native/startup and fake-provider evidence")
				})
			}
		})
	}
}

func TestImportArchiveInspectReadOnlyRetentionEnvironments(t *testing.T) {
	t.Parallel()
	fixture := newPortablePreviewCLI(t, "canonical")
	fixture.calibrateDetectors()
	_, _, receipt := archiveInspectCLIApply(fixture)
	for _, mode := range []string{"standard", "strict", "incognito", "unknown"} {
		t.Run(mode, func(t *testing.T) {
			observed := archiveInspectCLIRead(fixture, []string{"COMMANDEM_PRIVACY_MODE=" + mode}, receipt, archiveInspectCLIArgs(fixture.store, receipt.OperationID)...)
			if !observed.CompletionRecorded || observed.Items[0].State != "owned_matching" {
				t.Fatal("read-only inspection invented retention/privacy state or lost valid evidence")
			}
		})
	}
	t.Log("delivery: retained metadata read required no new retention mode or ambient preference resolution; all four environments gained zero persistent state")
}

func TestImportArchiveInspectCurrentOwnershipNotHistoricalCompletion(t *testing.T) {
	t.Parallel()
	for _, treatment := range []string{"changed_same_inode", "equal_bytes_new_inode", "absent", "malformed_proof"} {
		t.Run(treatment, func(t *testing.T) {
			fixture := newPortablePreviewCLI(t, "canonical")
			_, plan, receipt := archiveInspectCLIApply(fixture)
			entry := plan.Entries()[0]
			name := filepath.Join(fixture.store, entry.Destination)
			info, err := os.Lstat(name)
			if err != nil {
				t.Fatal(err)
			}
			expected := "unverified_present"
			switch treatment {
			case "changed_same_inode":
				if err := os.WriteFile(name, append(append([]byte{}, entry.Bytes...), ' '), 0o600); err != nil {
					t.Fatal(err)
				}
				stamp := time.Unix(1700000000, 123000000)
				if err := os.Chtimes(name, stamp, stamp); err != nil {
					t.Fatal(err)
				}
				current, err := os.Lstat(name)
				if err != nil || !os.SameFile(info, current) || info.ModTime().Equal(current.ModTime()) {
					t.Fatal("changed-byte/mtime same-inode delivery failed")
				}
			case "equal_bytes_new_inode", "absent":
				if err := os.Rename(name, name+".retained-fixture-original"); err != nil {
					t.Fatal(err)
				}
				if treatment == "equal_bytes_new_inode" {
					portablePreviewWrite(t, name, entry.Bytes, 0o600)
					current, err := os.Lstat(name)
					if err != nil || os.SameFile(info, current) {
						t.Fatal("equal-byte distinct-inode delivery failed")
					}
				} else {
					expected = "absent"
				}
			case "malformed_proof":
				proof := filepath.Join(fixture.store, platformimport.PrivateArchiveNamespace, "_proofs", portablePreviewHash([]byte(entry.Destination))+".json")
				portablePreviewWrite(t, proof, []byte(`{"private-malformed-proof-canary":true}`), 0o600)
			}
			t.Log("delivery before verdict: historical complete.json retained while the actual selected target/proof treatment was delivered")
			if treatment == "malformed_proof" {
				archiveInspectCLIRefused(fixture, 1, archiveInspectCLIArgs(fixture.store, receipt.OperationID)...)
				return
			}
			observed := archiveInspectCLIRead(fixture, nil, receipt, archiveInspectCLIArgs(fixture.store, receipt.OperationID)...)
			if !observed.CompletionRecorded || observed.Items[0].State != expected || observed.Items[0].OwnershipOperationID != "" || observed.Items[1].State != "owned_matching" {
				t.Fatal("historical completion incorrectly certified changed/foreign/absent current occupancy")
			}
		})
	}
}

func TestImportArchiveInspectSelectorDomainAndSourceIndependence(t *testing.T) {
	t.Parallel()
	fixture := newPortablePreviewCLI(t, "canonical")
	review, _, receipt := archiveInspectCLIApply(fixture)
	output, diagnostics, code := portableApplyRun(fixture, nil, nil, archiveSetupCLIArgs(fixture.store, "standard")...)
	setup := archiveSetupCLIDecode(fixture, output, diagnostics, code, "already_ready", false, true)
	if setup.Receipt.BindingDigest == receipt.OperationID || setup.Receipt.BindingDigest == review.ReviewDigest {
		t.Fatal("actual setup/review/operation digest fixture failed to discriminate domains")
	}
	for _, foreignSelector := range []string{review.ReviewDigest, setup.Receipt.BindingDigest, strings.Repeat("0", 64)} {
		if foreignSelector == receipt.OperationID {
			t.Fatal("unknown operation selector unexpectedly matched the actual operation")
		}
		archiveInspectCLIRefused(fixture, 1, archiveInspectCLIArgs(fixture.store, foreignSelector)...)
	}
	for _, source := range fixture.sources {
		portablePreviewWrite(t, filepath.Join(fixture.source, source.Path), []byte("private-source-poison-canary: not an archive and never a subprocess"), 0o644)
	}
	portablePreviewWrite(t, fixture.requestPath, []byte("private-invalid-request-canary"), 0o600)
	portablePreviewWrite(t, filepath.Join(fixture.source, fixture.request.ArtifactPath), []byte("private-invalid-artifact-canary"), 0o644)
	observed := archiveInspectCLIRead(fixture, nil, receipt, archiveInspectCLIArgs(fixture.store, receipt.OperationID)...)
	if !observed.CompletionRecorded || observed.Items[0].State != "owned_matching" {
		t.Fatal("exact archive inspection silently reopened selected originals/request")
	}
	t.Log("delivery: actual outer review/setup digests refused by exact selected-record lookup; poisoning original exports/request did not affect the archive-only inspection")
}

func TestImportArchiveInspectInvocationAndMissingEvidenceAreReadOnly(t *testing.T) {
	t.Parallel()
	for _, defect := range []string{"missing_root", "missing_id", "missing_mode", "short_id", "uppercase_id", "missing_json", "false_json", "privacy", "apply", "setup", "review", "portable", "cursor", "extra_positional", "unknown_flag", "missing_lock", "missing_root_directory"} {
		t.Run(defect, func(t *testing.T) {
			fixture := newPortablePreviewCLI(t, "canonical")
			args, expected := archiveInspectCLIArgs(fixture.store, strings.Repeat("a", 64)), 2
			switch defect {
			case "missing_root":
				args = []string{"import", "--inspect-archive", "--operation-id", strings.Repeat("a", 64), "--json"}
			case "missing_id":
				args = []string{"import", "--inspect-archive", fixture.store, "--json"}
			case "missing_mode":
				args = []string{"import", "--operation-id", strings.Repeat("a", 64), "--json"}
			case "short_id":
				args[4] = "aa"
			case "uppercase_id":
				args[4] = strings.Repeat("A", 64)
			case "missing_json":
				args = args[:len(args)-1]
			case "false_json":
				args[5] = "--json=false"
			case "privacy":
				args = append(args, "--privacy=incognito")
			case "apply":
				args = append(args, "--apply")
			case "setup":
				args = append(args, "--setup-archive="+fixture.store)
			case "review":
				args = append(args, "--review-digest="+strings.Repeat("b", 64))
			case "portable":
				args = append(args, "--preview-portable=-")
			case "cursor":
				args = append(args, "--apply-cursor=-")
			case "extra_positional":
				args = append(args, "unexpected-private-argument")
			case "unknown_flag":
				args = append(args, "--private-unknown-flag")
			case "missing_lock":
				expected = 1
			case "missing_root_directory":
				args[2], expected = filepath.Join(fixture.base, "private-missing-root-canary"), 1
			}
			archiveInspectCLIRefused(fixture, expected, args...)
		})
	}
}

func TestImportArchiveInspectStringOperandsDoNotFallThrough(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"inspect-archive", "operation-id", "setup-archive", "preview-portable", "apply-portable", "preview-cursor", "apply-cursor", "review-digest", "privacy"} {
		t.Run(name, func(t *testing.T) {
			for _, value := range []string{"-", "--", "import"} {
				fixture := newPortablePreviewCLI(t, "canonical")
				args := []string{"--" + name, value, "--inspect-archive=" + fixture.store, "--operation-id=" + strings.Repeat("a", 64), "--json", "import"}
				if name == "inspect-archive" || name == "operation-id" {
					args = []string{"--" + name, value, "--json", "import"}
				}
				archiveInspectCLIRefused(fixture, 2, args...)
			}
		})
	}
}
