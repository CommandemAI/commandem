//go:build darwin || linux

package platformimport

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/filelock"
	"github.com/CommandemAI/commandem/internal/privacy"
)

func selectedArchiveFixture(t *testing.T) (selectedSourceFixture, string, *ArchiveStore, PreviewInput, Plan, SelectedSourceBinding) {
	t.Helper()
	fixture := selectedSourceFixtureAt(t)
	// Selected originals may be ordinary public-mode files inside Git. The
	// separately selected archive root must retain its private non-Git contract.
	archiveFSWrite(t, filepath.Join(fixture.root, ".git"), []byte("gitdir: synthetic-selected-only"), 0o644)
	selected, err := ReadSelectedImport(fixture.root, "portable.json")
	if err != nil {
		t.Fatal(err)
	}
	archiveRoot := archivePrivateRoot(t)
	store, err := NewArchiveStore(archiveRoot)
	if err != nil {
		t.Fatal(err)
	}
	input := PreviewInput{Artifact: selected.Artifact, Sources: selected.Sources,
		Selection: Selection{Origin: selected.Artifact.Origin, Mappings: []ProjectMapping{
			{ItemID: selected.Artifact.Conversations[0].ID, ProjectID: "selected-project"},
			{ItemID: selected.Artifact.Rules[0].ID, ProjectID: "selected-project"},
		}}}
	input, plan := archiveObservedPlan(t, store, input)
	binding := SelectedSourceBinding{Root: fixture.root, ArtifactPath: "portable.json", Digest: selected.BindingDigest}
	return fixture, archiveRoot, store, input, plan, binding
}

func retargetSelectedArchiveSource(t *testing.T, fixture selectedSourceFixture) {
	t.Helper()
	name := filepath.Join(fixture.root, fixture.artifact.Conversations[0].Source.Path)
	old, err := os.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	original, err := old.Stat()
	if err != nil {
		t.Fatal(err)
	}
	// Preserve the original and hold its inode while creating the equal-byte
	// replacement, so the treatment cannot accidentally reuse its identity.
	if err := os.Rename(name, name+".preserved-original"); err != nil {
		t.Fatal(err)
	}
	archiveFSWrite(t, name, fixture.data[fixture.artifact.Conversations[0].Source.Path], 0o644)
	replacement, err := os.Lstat(name)
	if err != nil || os.SameFile(original, replacement) {
		t.Fatal("equal-byte selected retarget did not deliver a distinct physical inode")
	}
}

func assertSelectedArchiveNoIntent(t *testing.T, root string, plan Plan) {
	t.Helper()
	assertArchiveNotInstalled(t, root, plan)
	if _, err := os.Lstat(filepath.Join(root, operationName(plan.Digest()))); !os.IsNotExist(err) {
		t.Fatal("selected-source refusal created an operation directory or intent")
	}
}

func assertSelectedArchiveLockHeld(t *testing.T, root string) {
	t.Helper()
	lock, err := os.OpenFile(filepath.Join(root, archiveLockName), os.O_RDWR, 0)
	if err != nil {
		t.Fatal("source treatment did not reach the created importer lock")
	}
	defer lock.Close()
	locked, err := filelock.TryLock(lock)
	if err != nil {
		t.Fatal("source treatment could not measure the actual held importer lock")
	}
	if locked {
		_ = filelock.Unlock(lock)
		t.Fatal("source treatment did not occur under the held importer lock")
	}
}

func TestPortableArchiveSelectedHealthyModesAndFreshNoops(t *testing.T) {
	for _, mode := range []privacy.Mode{privacy.ModeStandard, privacy.ModeStrict} {
		t.Run(string(mode), func(t *testing.T) {
			fixture, root, store, input, plan, binding := selectedArchiveFixture(t)
			originals := archiveTree(t, fixture.root)
			assertions := clonePreviewInput(t, input)
			receipt, err := store.ApplySelected(context.Background(), plan, input, binding, mode)
			if err != nil {
				t.Fatal(err)
			}
			assertArchiveOutcomes(t, receipt, true, "created", "created")
			for _, entry := range plan.Entries() {
				data, err := os.ReadFile(filepath.Join(root, entry.Destination))
				if err != nil || !bytes.Equal(data, entry.Bytes) {
					t.Fatal("selected apply did not publish the exact reviewed normalized archive")
				}
			}
			assertArchiveTreeUnchanged(t, originals, archiveTree(t, fixture.root))
			if !reflect.DeepEqual(input, assertions) {
				t.Fatal("selected refresh mutated the caller's input assertions")
			}
			beforeReplay := archiveTree(t, root)
			_, err = store.ApplySelected(context.Background(), plan, input, binding, mode)
			assertArchiveReplayRefusal(t, err)
			assertArchiveTreeUnchanged(t, beforeReplay, archiveTree(t, root))
			input, freshNoop := archiveObservedPlan(t, store, input)
			if freshNoop.Summary().AlreadyPresent != 2 || freshNoop.Summary().Creates != 0 {
				t.Fatal("fresh reviewed committed items were not owned no-ops")
			}
			receipt, err = store.ApplySelected(context.Background(), freshNoop, input, binding, mode)
			if err != nil {
				t.Fatal(err)
			}
			assertArchiveOutcomes(t, receipt, true, "already_present", "already_present")
			assertArchiveTreeUnchanged(t, originals, archiveTree(t, fixture.root))
			t.Log("delivery: actual ordinary 0644/Git originals reread before and under lock; Standard/Strict publish exact private archives, stale review refuses, fresh committed review no-ops and originals remain unchanged")
		})
	}
}

func TestPortableArchiveSelectedPreflightDriftHasNoWrites(t *testing.T) {
	for _, mutation := range []string{"equal_byte_inode", "source_bytes", "source_mode", "artifact_bytes"} {
		t.Run(mutation, func(t *testing.T) {
			fixture, root, store, input, plan, binding := selectedArchiveFixture(t)
			sourcePath := filepath.Join(fixture.root, fixture.artifact.Conversations[0].Source.Path)
			code := "source_changed"
			switch mutation {
			case "equal_byte_inode":
				retargetSelectedArchiveSource(t, fixture)
			case "source_bytes":
				data := append([]byte(nil), fixture.data[fixture.artifact.Conversations[0].Source.Path]...)
				data[0] = 'X'
				archiveFSWrite(t, sourcePath, data, 0o644)
				code = "source_hash"
			case "source_mode":
				if err := os.Chmod(sourcePath, 0o600); err != nil {
					t.Fatal(err)
				}
			case "artifact_bytes":
				archiveFSWrite(t, filepath.Join(fixture.root, "portable.json"), append(encoded(t, fixture.artifact), '\n'), 0o644)
			}
			originals, before := archiveTree(t, fixture.root), archiveTree(t, root)
			receipt, err := store.ApplySelected(context.Background(), plan, input, binding, privacy.ModeStandard)
			assertArchiveRefusal(t, err, code)
			assertArchiveOutcomes(t, receipt, false)
			assertArchiveTreeUnchanged(t, before, archiveTree(t, root))
			assertArchiveTreeUnchanged(t, originals, archiveTree(t, fixture.root))
			assertSelectedArchiveNoIntent(t, root, plan)
			t.Log("delivery: changed actual selected identity/bytes/mode/artifact refused before lock or operation creation; source and archive trees preserved")
		})
	}
}

// This is the discriminating admission control. Omitting only the locked
// refresh in archive_apply.go must make it RED while the delivered retarget
// and the successful preflight refresh remain intact.
func TestPortableArchiveSelectedUnderLockRetargetControl(t *testing.T) {
	fixture, root, store, input, plan, binding := selectedArchiveFixture(t)
	delivered := 0
	var originals map[string]archiveTreeEntry
	store.testFault = func(stage string, index int) error {
		if stage != "before_selected_refresh" {
			return nil
		}
		if index != -1 {
			t.Fatal("selected admission stage had an unexpected item index")
		}
		assertSelectedArchiveLockHeld(t, root)
		retargetSelectedArchiveSource(t, fixture)
		current, err := ReadSelectedImport(binding.Root, binding.ArtifactPath)
		if err != nil || current.BindingDigest == binding.Digest {
			t.Fatal("equal-byte source treatment did not change the actual physical binding")
		}
		originals = archiveTree(t, fixture.root)
		delivered++
		return nil
	}
	receipt, err := store.ApplySelected(context.Background(), plan, input, binding, privacy.ModeStandard)
	if delivered != 1 {
		t.Fatal("control did not deliver exactly one post-preflight source retarget under the actual importer lock")
	}
	t.Logf("delivery: retargets=%d; independent lock acquisition refused; equal-byte distinct inode and changed physical binding verified before outcome assertion", delivered)
	assertArchiveRefusal(t, err, "source_changed")
	assertArchiveOutcomes(t, receipt, false)
	assertSelectedArchiveNoIntent(t, root, plan)
	for name := range archiveTree(t, root) {
		if name != "." && name != archiveLockName {
			t.Fatal("under-lock source refusal left more than the admitted lock file")
		}
	}
	assertArchiveTreeUnchanged(t, originals, archiveTree(t, fixture.root))
	t.Log("delivery: valid physical-source preflight completed; separately measured held lock then witnessed equal-byte distinct-inode retarget; locked refresh refused before any intent or archive installation")
}

func TestPortableArchiveSelectedUnderLockBytesAndModeRefuse(t *testing.T) {
	for _, mutation := range []string{"source_bytes", "source_mode"} {
		t.Run(mutation, func(t *testing.T) {
			fixture, root, store, input, plan, binding := selectedArchiveFixture(t)
			delivered := 0
			var originals map[string]archiveTreeEntry
			store.testFault = func(stage string, index int) error {
				if stage != "before_selected_refresh" {
					return nil
				}
				if index != -1 {
					t.Fatal("source drift did not reach its admission stage")
				}
				assertSelectedArchiveLockHeld(t, root)
				name := filepath.Join(fixture.root, fixture.artifact.Conversations[0].Source.Path)
				if mutation == "source_bytes" {
					data := append([]byte(nil), fixture.data[fixture.artifact.Conversations[0].Source.Path]...)
					data[0] = 'X'
					archiveFSWrite(t, name, data, 0o644)
				} else if err := os.Chmod(name, 0o600); err != nil {
					t.Fatal(err)
				}
				originals = archiveTree(t, fixture.root)
				delivered++
				return nil
			}
			receipt, err := store.ApplySelected(context.Background(), plan, input, binding, privacy.ModeStandard)
			if delivered != 1 {
				t.Fatal("control did not deliver post-preflight source drift under the held lock")
			}
			code := "source_changed"
			if mutation == "source_bytes" {
				code = "source_hash"
			}
			assertArchiveRefusal(t, err, code)
			assertArchiveOutcomes(t, receipt, false)
			assertSelectedArchiveNoIntent(t, root, plan)
			assertArchiveTreeUnchanged(t, originals, archiveTree(t, fixture.root))
			t.Log("delivery: bytes or mode changed only after successful physical preflight and under measured lock; fresh selected admission refused before intent/install and preserved the changed original")
		})
	}
}

// Calibrate why selected admission is needed without changing the original
// Apply API's documented supplied-byte semantics. An equal-byte retarget is
// invisible to a caller that only carries its already reviewed byte slices.
func TestPortableArchiveSelectedTrustedBytesCalibration(t *testing.T) {
	fixture, root, store, input, plan, binding := selectedArchiveFixture(t)
	retargetSelectedArchiveSource(t, fixture)
	current, err := ReadSelectedImport(binding.Root, binding.ArtifactPath)
	if err != nil || current.BindingDigest == binding.Digest {
		t.Fatal("trusted-byte calibration did not deliver a changed physical selection")
	}
	originals := archiveTree(t, fixture.root)
	receipt, err := store.Apply(context.Background(), plan, input, privacy.ModeStandard)
	if err != nil {
		t.Fatal(err)
	}
	assertArchiveOutcomes(t, receipt, true, "created", "created")
	for _, entry := range plan.Entries() {
		data, err := os.ReadFile(filepath.Join(root, entry.Destination))
		if err != nil || !bytes.Equal(data, entry.Bytes) {
			t.Fatal("trusted-byte calibration did not actually materialize its reviewed slices")
		}
	}
	assertArchiveTreeUnchanged(t, originals, archiveTree(t, fixture.root))
	t.Log("delivery: actual distinct-inode source retarget changes physical binding, while old Apply still intentionally accepts and publishes its unchanged supplied bytes; only selected admission establishes physical freshness")
}

func TestPortableArchiveSelectedPrivacyAndBindingRefusals(t *testing.T) {
	for _, mode := range []privacy.Mode{privacy.ModeIncognito, "unknown", ""} {
		t.Run("privacy/"+string(mode), func(t *testing.T) {
			fixture, root, store, input, plan, binding := selectedArchiveFixture(t)
			before, originals := archiveTree(t, root), archiveTree(t, fixture.root)
			// Invalid binding would produce source_binding if refresh were
			// incorrectly run before the operation's retention admission.
			binding.Digest = "private-invalid-binding-canary"
			_, err := store.ApplySelected(context.Background(), plan, input, binding, mode)
			assertArchiveRefusal(t, err, "storage_retention")
			assertArchiveTreeUnchanged(t, before, archiveTree(t, root))
			assertArchiveTreeUnchanged(t, originals, archiveTree(t, fixture.root))
		})
	}
	for _, mutation := range []string{"missing_digest", "wrong_digest", "relative_root", "artifact_traversal", "mapping"} {
		t.Run("binding/"+mutation, func(t *testing.T) {
			fixture, root, store, input, plan, binding := selectedArchiveFixture(t)
			code := "source_binding"
			switch mutation {
			case "missing_digest":
				binding.Digest = ""
			case "wrong_digest":
				binding.Digest = strings.Repeat("0", 64)
				code = "source_changed"
			case "relative_root":
				binding.Root = "."
			case "artifact_traversal":
				binding.ArtifactPath = "../portable.json"
			case "mapping":
				input.Selection.Mappings[0].ProjectID = "different-selected-project"
				code = "preview_changed"
			}
			before, originals := archiveTree(t, root), archiveTree(t, fixture.root)
			_, err := store.ApplySelected(context.Background(), plan, input, binding, privacy.ModeStandard)
			assertArchiveRefusal(t, err, code)
			assertArchiveTreeUnchanged(t, before, archiveTree(t, root))
			assertArchiveTreeUnchanged(t, originals, archiveTree(t, fixture.root))
		})
	}
	_, _, _, _, _, binding := selectedArchiveFixture(t)
	serialized, err := json.Marshal(binding)
	if err != nil || string(serialized) != "{}" {
		t.Fatal("physical source binding can serialize private source paths")
	}
}
