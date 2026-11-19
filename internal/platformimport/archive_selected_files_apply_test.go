//go:build darwin || linux

package platformimport

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/privacy"
)

type selectedFilesArchiveFixture struct {
	sourceRoot  string
	archiveRoot string
	store       *ArchiveStore
	input       PreviewInput
	plan        Plan
	binding     SelectedFilesBinding
}

func selectedFilesArchiveFixtureAt(t *testing.T) selectedFilesArchiveFixture {
	t.Helper()
	sourceRoot, files, originals := selectedFilesFixture(t)
	archiveFSWrite(t, filepath.Join(sourceRoot, ".git"), []byte("gitdir: synthetic-selected-files-only"), 0o644)
	archiveFSWrite(t, filepath.Join(sourceRoot, "unselected-poison.json"), []byte("unselected invalid binary\x00"), 0o644)
	// Whole-second fixture timestamps keep the equal-mtime inode treatment
	// exact even on a filesystem with coarser Chtimes timestamp precision.
	stamp := time.Unix(1_700_000_000, 0)
	for _, file := range files {
		if err := os.Chtimes(filepath.Join(sourceRoot, file.Path), stamp, stamp); err != nil {
			t.Fatal(err)
		}
	}
	selected, err := ReadSelectedFiles(sourceRoot, files)
	if err != nil {
		t.Fatal(err)
	}
	// This is an admitted parent fixture, not a Cursor parser certificate.
	// Actual CRLF Markdown/MDC bytes come from the existing selected-file
	// fixture. Structured chat fields remain unknown and rules remain inert.
	artifact := healthyArtifact()
	conversation := &artifact.Conversations[0]
	conversation.Source = SourceRef{Path: files[0].Path, SHA256: previewHash(originals[files[0].Path]), Bytes: int64(len(originals[files[0].Path]))}
	conversation.Title, conversation.Representation = "", "document"
	conversation.Document, conversation.Turns = string(originals[files[0].Path]), nil
	for index := range conversation.Fidelity {
		field := &conversation.Fidelity[index]
		if field.Field != "text" {
			field.Grade, field.Losses = "unknown", []string{"unverified"}
		}
	}
	rule := &artifact.Rules[0]
	rule.Source = SourceRef{Path: files[1].Path, SHA256: previewHash(originals[files[1].Path]), Bytes: int64(len(originals[files[1].Path]))}
	rule.Content = string(originals[files[1].Path])
	archiveRoot := archivePrivateRoot(t)
	store, err := NewArchiveStore(archiveRoot)
	if err != nil {
		t.Fatal(err)
	}
	input := PreviewInput{Artifact: artifact, Sources: selected.Sources,
		Selection: Selection{Origin: artifact.Origin, Mappings: []ProjectMapping{
			{ItemID: conversation.ID, ProjectID: "selected-project"},
			{ItemID: rule.ID, ProjectID: "selected-project"},
		}}}
	input, plan := archiveObservedPlan(t, store, input)
	return selectedFilesArchiveFixture{sourceRoot, archiveRoot, store, input, plan,
		SelectedFilesBinding{Root: sourceRoot, Files: files, Digest: selected.BindingDigest}}
}

func retargetSelectedFilesArchiveSource(t *testing.T, fixture selectedFilesArchiveFixture) {
	t.Helper()
	name := filepath.Join(fixture.sourceRoot, fixture.binding.Files[0].Path)
	original, err := os.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	defer original.Close()
	before, err := original.Stat()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(name, name+".preserved-original"); err != nil {
		t.Fatal(err)
	}
	archiveFSWrite(t, name, fixture.input.Sources[0].Data, 0o644)
	// Keep bytes, size and modification time equal; the held original prevents
	// inode reuse, so the physical identity is the discriminating treatment.
	if err := os.Chtimes(name, before.ModTime(), before.ModTime()); err != nil {
		t.Fatal(err)
	}
	after, err := os.Lstat(name)
	if err != nil || os.SameFile(before, after) || before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()) {
		t.Fatal("equal-byte selected-file retarget did not deliver its distinct physical inode")
	}
}

func TestPortableArchiveSelectedFilesHealthyModesAndFreshNoops(t *testing.T) {
	for _, mode := range []privacy.Mode{privacy.ModeStandard, privacy.ModeStrict} {
		t.Run(string(mode), func(t *testing.T) {
			fixture := selectedFilesArchiveFixtureAt(t)
			originals := archiveTree(t, fixture.sourceRoot)
			// The physical refresh, rather than these supplied stale slices,
			// establishes actual selected bytes for the retained reviewed Plan.
			fixture.input.Sources = []SourceSnapshot{{Path: "untrusted-supplied.md", Data: []byte("synthetic caller-only stale bytes")}}
			assertions := clonePreviewInput(t, fixture.input)
			receipt, err := fixture.store.ApplySelectedFiles(context.Background(), fixture.plan, fixture.input, fixture.binding, mode)
			if err != nil {
				t.Fatal(err)
			}
			assertArchiveOutcomes(t, receipt, true, "created", "created")
			for _, entry := range fixture.plan.Entries() {
				data, err := os.ReadFile(filepath.Join(fixture.archiveRoot, entry.Destination))
				if err != nil || !bytes.Equal(data, entry.Bytes) || previewHash(data) != entry.ContentSHA256 {
					t.Fatal("selected-file apply did not publish its exact reviewed normalized payload")
				}
				var record archiveRecord
				if json.Unmarshal(data, &record) != nil || record.Origin.Platform != "cursor" ||
					record.Rule != nil && record.Rule.Active ||
					record.Conversation != nil && (record.Conversation.Representation != "document" || len(record.Conversation.Turns) != 0) {
					t.Fatal("retained selected-file archive lost its inert document/rule boundary")
				}
				proofData, err := os.ReadFile(filepath.Join(fixture.archiveRoot, proofName(entry.Destination)))
				var proof archiveProof
				if err != nil || decodeStorage(proofData, &proof) != nil || proof.OperationID != receipt.OperationID || proof.ContentHash != entry.ContentSHA256 {
					t.Fatal("selected-file archive lacks exact private operation proof")
				}
			}
			completeData, err := os.ReadFile(filepath.Join(fixture.archiveRoot, operationName(receipt.OperationID), "complete.json"))
			var complete ArchiveApplyReceipt
			if err != nil || json.Unmarshal(completeData, &complete) != nil || !reflect.DeepEqual(complete, receipt) {
				t.Fatal("selected-file completion receipt was not durably recorded")
			}
			for _, item := range archiveTree(t, fixture.archiveRoot) {
				if err := archivePrivateInfo(item.info, item.info.IsDir(), 1); err != nil {
					t.Fatal("owned selected-file storage is not ordinary current-user private state")
				}
			}
			if !reflect.DeepEqual(fixture.input, assertions) {
				t.Fatal("physical source refresh changed caller assertions")
			}
			assertArchiveTreeUnchanged(t, originals, archiveTree(t, fixture.sourceRoot))
			beforeReplay := archiveTree(t, fixture.archiveRoot)
			_, err = fixture.store.ApplySelectedFiles(context.Background(), fixture.plan, fixture.input, fixture.binding, mode)
			assertArchiveReplayRefusal(t, err)
			assertArchiveTreeUnchanged(t, beforeReplay, archiveTree(t, fixture.archiveRoot))
			selected, err := ReadSelectedFiles(fixture.binding.Root, fixture.binding.Files)
			if err != nil {
				t.Fatal(err)
			}
			fixture.input.Sources = selected.Sources
			input, freshNoop := archiveObservedPlan(t, fixture.store, fixture.input)
			if freshNoop.Summary().AlreadyPresent != 2 || freshNoop.Summary().Creates != 0 {
				t.Fatal("newly reviewed committed selected-file archives were not owned no-ops")
			}
			receipt, err = fixture.store.ApplySelectedFiles(context.Background(), freshNoop, input, fixture.binding, mode)
			if err != nil {
				t.Fatal(err)
			}
			assertArchiveOutcomes(t, receipt, true, "already_present", "already_present")
			afterNoop := archiveTree(t, fixture.archiveRoot)
			for name, old := range beforeReplay {
				current, exists := afterNoop[name]
				if !exists || !os.SameFile(old.info, current.info) || !bytes.Equal(old.data, current.data) {
					t.Fatal("fresh no-op replaced previous archive or ownership evidence")
				}
			}
			assertArchiveTreeUnchanged(t, originals, archiveTree(t, fixture.sourceRoot))
			t.Log("delivery: actual selected CRLF Markdown/MDC rereads publish exact private inert archives in Standard/Strict; old review refuses and fresh owned review no-ops")
		})
	}
}

func TestPortableArchiveSelectedFilesBindingAdmission(t *testing.T) {
	for _, test := range []struct {
		name, code string
		mutate     func(*SelectedFilesBinding)
	}{
		{"missing_digest", "source_binding", func(b *SelectedFilesBinding) { b.Digest = "" }},
		{"wrong_digest", "source_changed", func(b *SelectedFilesBinding) { b.Digest = strings.Repeat("0", 64) }},
		{"relative_root", "source_binding", func(b *SelectedFilesBinding) { b.Root = "." }},
		{"empty_files", "source_count", func(b *SelectedFilesBinding) { b.Files = nil }},
		{"too_many_files", "source_count", func(b *SelectedFilesBinding) { b.Files = make([]SelectedFile, MaxEntries+1) }},
		{"traversal", "source_path", func(b *SelectedFilesBinding) { b.Files[0].Path = "../outside.md" }},
		{"glob", "source_path", func(b *SelectedFilesBinding) { b.Files[0].Path = "exports/*.md" }},
		{"duplicate", "source_duplicate", func(b *SelectedFilesBinding) { b.Files[1] = b.Files[0] }},
		{"zero_cap", "source_bytes", func(b *SelectedFilesBinding) { b.Files[0].MaxBytes = 0 }},
		{"over_cap", "source_bytes", func(b *SelectedFilesBinding) { b.Files[0].MaxBytes = MaxChatBytes + 1 }},
		{"below_actual_bytes", "source_bytes", func(b *SelectedFilesBinding) { b.Files[0].MaxBytes = 1 }},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture := selectedFilesArchiveFixtureAt(t)
			test.mutate(&fixture.binding)
			before, originals := archiveTree(t, fixture.archiveRoot), archiveTree(t, fixture.sourceRoot)
			receipt, err := fixture.store.ApplySelectedFiles(context.Background(), fixture.plan, fixture.input, fixture.binding, privacy.ModeStandard)
			assertArchiveRefusal(t, err, test.code)
			assertArchiveOutcomes(t, receipt, false)
			assertSelectedArchiveNoIntent(t, fixture.archiveRoot, fixture.plan)
			assertArchiveTreeUnchanged(t, before, archiveTree(t, fixture.archiveRoot))
			assertArchiveTreeUnchanged(t, originals, archiveTree(t, fixture.sourceRoot))
		})
	}
	t.Run("invalid_list_before_root_io", func(t *testing.T) {
		fixture := selectedFilesArchiveFixtureAt(t)
		fixture.binding.Root = filepath.Join(fixture.sourceRoot, "missing-source-root")
		fixture.binding.Files[0].Path = "../outside.md"
		before := archiveTree(t, fixture.archiveRoot)
		_, err := fixture.store.ApplySelectedFiles(context.Background(), fixture.plan, fixture.input, fixture.binding, privacy.ModeStandard)
		assertArchiveRefusal(t, err, "source_path")
		assertArchiveTreeUnchanged(t, before, archiveTree(t, fixture.archiveRoot))
	})
	fixture := selectedFilesArchiveFixtureAt(t)
	serialized, err := json.Marshal(fixture.binding)
	if err != nil || string(serialized) != "{}" {
		t.Fatal("selected-file binding can serialize private roots or source declarations")
	}
}

func TestPortableArchiveSelectedFilesPrivacyBeforeRefresh(t *testing.T) {
	for _, mode := range []privacy.Mode{privacy.ModeIncognito, "unknown", ""} {
		t.Run(string(mode), func(t *testing.T) {
			fixture := selectedFilesArchiveFixtureAt(t)
			fixture.binding.Files = nil
			fixture.binding.Digest = "invalid-private-binding-canary"
			before, originals := archiveTree(t, fixture.archiveRoot), archiveTree(t, fixture.sourceRoot)
			_, err := fixture.store.ApplySelectedFiles(context.Background(), fixture.plan, fixture.input, fixture.binding, mode)
			assertArchiveRefusal(t, err, "storage_retention")
			assertArchiveTreeUnchanged(t, before, archiveTree(t, fixture.archiveRoot))
			assertArchiveTreeUnchanged(t, originals, archiveTree(t, fixture.sourceRoot))
		})
	}
}

func TestPortableArchiveSelectedFilesPreflightPhysicalDrift(t *testing.T) {
	for _, mutation := range []string{"equal_byte_inode", "bytes", "mode", "root_inode", "leaf_symlink"} {
		t.Run(mutation, func(t *testing.T) {
			fixture := selectedFilesArchiveFixtureAt(t)
			name := filepath.Join(fixture.sourceRoot, fixture.binding.Files[0].Path)
			code := "source_changed"
			preservedRoot := ""
			switch mutation {
			case "equal_byte_inode":
				retargetSelectedFilesArchiveSource(t, fixture)
			case "bytes":
				data := append([]byte(nil), fixture.input.Sources[0].Data...)
				data[0] = 'X'
				archiveFSWrite(t, name, data, 0o644)
			case "mode":
				if err := os.Chmod(name, 0o600); err != nil {
					t.Fatal(err)
				}
			case "root_inode":
				preservedRoot = filepath.Join(archiveFSRoot(t), "preserved-source-root")
				if err := os.Rename(fixture.sourceRoot, preservedRoot); err != nil {
					t.Fatal(err)
				}
				if err := os.Mkdir(fixture.sourceRoot, 0o755); err != nil {
					t.Fatal(err)
				}
				for _, source := range fixture.input.Sources {
					if err := os.MkdirAll(filepath.Dir(filepath.Join(fixture.sourceRoot, source.Path)), 0o755); err != nil {
						t.Fatal(err)
					}
					archiveFSWrite(t, filepath.Join(fixture.sourceRoot, source.Path), source.Data, 0o644)
				}
			case "leaf_symlink":
				if err := os.Rename(name, name+".preserved-original"); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(name+".preserved-original", name); err != nil {
					t.Fatal(err)
				}
				code = "source_type"
			}
			before, originals := archiveTree(t, fixture.archiveRoot), archiveTree(t, fixture.sourceRoot)
			var preservedOriginals map[string]archiveTreeEntry
			if preservedRoot != "" {
				preservedOriginals = archiveTree(t, preservedRoot)
			}
			receipt, err := fixture.store.ApplySelectedFiles(context.Background(), fixture.plan, fixture.input, fixture.binding, privacy.ModeStandard)
			assertArchiveRefusal(t, err, code)
			assertArchiveOutcomes(t, receipt, false)
			assertSelectedArchiveNoIntent(t, fixture.archiveRoot, fixture.plan)
			assertArchiveTreeUnchanged(t, before, archiveTree(t, fixture.archiveRoot))
			assertArchiveTreeUnchanged(t, originals, archiveTree(t, fixture.sourceRoot))
			if preservedRoot != "" {
				assertArchiveTreeUnchanged(t, preservedOriginals, archiveTree(t, preservedRoot))
			}
		})
	}
}

// Omitting only the locked refresh in archive_apply.go must make this control
// RED. An initial-refresh-only wrapper mutant must also fail; the unchanged
// in-memory bytes alone cannot distinguish this delivered equal-byte retarget.
func TestPortableArchiveSelectedFilesUnderLockRetargetControl(t *testing.T) {
	fixture := selectedFilesArchiveFixtureAt(t)
	delivered := 0
	var originals map[string]archiveTreeEntry
	fixture.store.testFault = func(stage string, index int) error {
		if stage != "before_selected_refresh" {
			return nil
		}
		if index != -1 {
			t.Fatal("selected-files admission stage used an unexpected index")
		}
		assertSelectedArchiveLockHeld(t, fixture.archiveRoot)
		retargetSelectedFilesArchiveSource(t, fixture)
		selected, err := ReadSelectedFiles(fixture.binding.Root, fixture.binding.Files)
		if err != nil || selected.BindingDigest == fixture.binding.Digest || !bytes.Equal(selected.Sources[0].Data, fixture.input.Sources[0].Data) {
			t.Fatal("under-lock treatment did not deliver equal bytes with a changed physical batch binding")
		}
		originals = archiveTree(t, fixture.sourceRoot)
		delivered++
		return nil
	}
	receipt, err := fixture.store.ApplySelectedFiles(context.Background(), fixture.plan, fixture.input, fixture.binding, privacy.ModeStandard)
	if delivered != 1 {
		t.Fatal("selected-files retarget did not reach its exact actual held-lock admission stage")
	}
	t.Logf("delivery: retargets=%d; actual importer lock independently unacquirable; equal bytes/size/mtime, distinct held inode and different batch digest verified before refusal assertion", delivered)
	assertArchiveRefusal(t, err, "source_changed")
	assertArchiveOutcomes(t, receipt, false)
	assertSelectedArchiveNoIntent(t, fixture.archiveRoot, fixture.plan)
	for name := range archiveTree(t, fixture.archiveRoot) {
		if name != "." && name != archiveLockName {
			t.Fatal("locked selected-files refusal left more than the admitted lock")
		}
	}
	assertArchiveTreeUnchanged(t, originals, archiveTree(t, fixture.sourceRoot))
}

func TestPortableArchiveSelectedFilesBindingListIsFrozen(t *testing.T) {
	fixture := selectedFilesArchiveFixtureAt(t)
	originals := archiveTree(t, fixture.sourceRoot)
	delivered := 0
	fixture.store.testFault = func(stage string, index int) error {
		if stage == "before_selected_refresh" {
			assertSelectedArchiveLockHeld(t, fixture.archiveRoot)
			fixture.binding.Files[0] = SelectedFile{Path: "unselected-poison.json", MaxBytes: 1}
			delivered++
		}
		return nil
	}
	receipt, err := fixture.store.ApplySelectedFiles(context.Background(), fixture.plan, fixture.input, fixture.binding, privacy.ModeStandard)
	if delivered != 1 {
		t.Fatal("caller-list mutation was not delivered after wrapper entry under the held lock")
	}
	t.Log("delivery: caller's selected declaration was retargeted to an unselected poison file after entry; wrapper must retain its copied list")
	if err != nil {
		t.Fatal(err)
	}
	assertArchiveOutcomes(t, receipt, true, "created", "created")
	assertArchiveTreeUnchanged(t, originals, archiveTree(t, fixture.sourceRoot))
}

func TestPortableArchiveSelectedFilesPlanAndForeignDriftRefuse(t *testing.T) {
	for _, mutation := range []string{"mapping", "parser", "document", "foreign_equal_bytes", "archive_root_mode"} {
		t.Run(mutation, func(t *testing.T) {
			fixture := selectedFilesArchiveFixtureAt(t)
			code := "preview_changed"
			switch mutation {
			case "mapping":
				fixture.input.Selection.Mappings[0].ProjectID = "changed-project"
			case "parser":
				fixture.input.Artifact.Parser.Version = "changed-parser"
			case "document":
				fixture.input.Artifact.Conversations[0].Document += " changed"
			case "foreign_equal_bytes":
				entry := fixture.plan.Entries()[0]
				archiveWriteFixture(t, filepath.Join(fixture.archiveRoot, entry.Destination), entry.Bytes)
			case "archive_root_mode":
				if err := os.Chmod(fixture.archiveRoot, 0o755); err != nil {
					t.Fatal(err)
				}
				code = "storage_mode"
			}
			before, originals := archiveTree(t, fixture.archiveRoot), archiveTree(t, fixture.sourceRoot)
			receipt, err := fixture.store.ApplySelectedFiles(context.Background(), fixture.plan, fixture.input, fixture.binding, privacy.ModeStandard)
			assertArchiveRefusal(t, err, code)
			assertArchiveOutcomes(t, receipt, false)
			assertArchiveTreeUnchanged(t, before, archiveTree(t, fixture.archiveRoot))
			assertArchiveTreeUnchanged(t, originals, archiveTree(t, fixture.sourceRoot))
		})
	}
}

func TestPortableArchiveSelectedFilesInterruptedReceipts(t *testing.T) {
	for _, test := range []struct {
		stage    string
		index    int
		outcomes []string
	}{
		{"before_publish", 1, []string{"created", "not_attempted"}},
		{"after_publish", 0, []string{"installed_pending", "not_attempted"}},
		{"before_complete", -1, []string{"created", "created"}},
	} {
		t.Run(test.stage, func(t *testing.T) {
			fixture := selectedFilesArchiveFixtureAt(t)
			originals := archiveTree(t, fixture.sourceRoot)
			delivered := 0
			fixture.store.testFault = func(stage string, index int) error {
				if stage == test.stage && (test.index < 0 || index == test.index) {
					delivered++
					return errors.New("synthetic selected-files interrupted write")
				}
				return nil
			}
			receipt, err := fixture.store.ApplySelectedFiles(context.Background(), fixture.plan, fixture.input, fixture.binding, privacy.ModeStandard)
			if delivered != 1 {
				t.Fatal("selected-files interruption did not reach its exact real writer stage")
			}
			t.Logf("delivery: exact selected-files writer interruption at stage=%s index=%d reached once before outcome assertion", test.stage, test.index)
			assertArchiveRefusal(t, err, "storage_interrupted")
			assertArchiveOutcomes(t, receipt, false, test.outcomes...)
			for index, outcome := range test.outcomes {
				entry := fixture.plan.Entries()[index]
				data, readErr := os.ReadFile(filepath.Join(fixture.archiveRoot, entry.Destination))
				if outcome == "not_attempted" {
					if !os.IsNotExist(readErr) {
						t.Fatal("not-attempted selected-file archive was published")
					}
				} else if readErr != nil || !bytes.Equal(data, entry.Bytes) {
					t.Fatal("retained partial selected-file archive differs from its reviewed bytes")
				}
			}
			if _, err := os.Lstat(filepath.Join(fixture.archiveRoot, operationName(fixture.plan.Digest()), "complete.json")); !os.IsNotExist(err) {
				t.Fatal("interrupted selected-file operation recorded false completion")
			}
			fixture.store.testFault = nil
			before := archiveTree(t, fixture.archiveRoot)
			_, err = fixture.store.ApplySelectedFiles(context.Background(), fixture.plan, fixture.input, fixture.binding, privacy.ModeStandard)
			assertArchiveReplayRefusal(t, err)
			assertArchiveTreeUnchanged(t, before, archiveTree(t, fixture.archiveRoot))
			assertArchiveTreeUnchanged(t, originals, archiveTree(t, fixture.sourceRoot))
		})
	}
}
