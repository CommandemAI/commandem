//go:build darwin || linux

package platformimport

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/filelock"
	"github.com/CommandemAI/commandem/internal/privacy"
)

type archiveTreeEntry struct {
	info os.FileInfo
	data []byte
}

func archivePrivateRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(root, 0o700); err != nil {
		t.Fatal(err)
	}
	return root
}

func archiveTree(t *testing.T, root string) map[string]archiveTreeEntry {
	t.Helper()
	result := map[string]archiveTreeEntry{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		observation := archiveTreeEntry{info: info}
		if info.Mode().IsRegular() {
			observation.data, err = os.ReadFile(path)
			if err != nil {
				return err
			}
		} else if info.Mode()&os.ModeSymlink != 0 {
			target, err := os.Readlink(path)
			if err != nil {
				return err
			}
			observation.data = []byte(target)
		}
		result[rel] = observation
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func assertArchiveTreeUnchanged(t *testing.T, before, after map[string]archiveTreeEntry) {
	t.Helper()
	if len(before) != len(after) {
		t.Fatalf("filesystem entry count changed: before=%d after=%d", len(before), len(after))
	}
	for key, old := range before {
		current, exists := after[key]
		if !exists || !os.SameFile(old.info, current.info) || old.info.Size() != current.info.Size() ||
			old.info.Mode() != current.info.Mode() || !old.info.ModTime().Equal(current.info.ModTime()) || !bytes.Equal(old.data, current.data) {
			t.Fatal("filesystem bytes, identity, size, mode or modification time changed")
		}
	}
}

func archiveWriteFixture(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func archiveObservedPlan(t *testing.T, store *ArchiveStore, input PreviewInput) (PreviewInput, Plan) {
	t.Helper()
	observed, err := store.Observe(input.Artifact, input.Selection)
	if err != nil {
		t.Fatal(err)
	}
	input.Destinations = observed
	preview := mustPreview(t, input)
	plan, err := AdmitPlan(preview, preview.Digest(), input)
	if err != nil {
		t.Fatal(err)
	}
	return input, plan
}

func archiveStoreFixture(t *testing.T) (string, *ArchiveStore, PreviewInput, Plan) {
	t.Helper()
	root := archivePrivateRoot(t)
	store, err := NewArchiveStore(root)
	if err != nil {
		t.Fatal(err)
	}
	input, plan := archiveObservedPlan(t, store, previewFixture())
	return root, store, input, plan
}

func assertArchiveRefusal(t *testing.T, err error, code string) {
	t.Helper()
	if err == nil {
		t.Fatal("unsafe storage operation was admitted")
	}
	var refusal *ValidationError
	if !errors.As(err, &refusal) {
		t.Fatalf("storage error is not a categorical ValidationError: %T", err)
	}
	if code != "" && refusal.Code != code {
		t.Fatalf("wrong categorical refusal: got=%s want=%s", refusal.Code, code)
	}
}

func assertArchiveReplayRefusal(t *testing.T, err error) {
	t.Helper()
	assertArchiveRefusal(t, err, "")
	var refusal *ValidationError
	if !errors.As(err, &refusal) || !oneOf(refusal.Code, "preview_changed", "storage_operation_exists") {
		t.Fatal("operation replay did not refuse because its observation changed or its intent already exists")
	}
}

func assertArchiveOutcomes(t *testing.T, receipt ArchiveApplyReceipt, complete bool, expected ...string) {
	t.Helper()
	if receipt.Complete != complete || len(receipt.Items) != len(expected) {
		t.Fatalf("incorrect receipt completion/count: complete=%v items=%d", receipt.Complete, len(receipt.Items))
	}
	if !hash.MatchString(receipt.OperationID) {
		t.Fatal("operation receipt is missing its generated identity")
	}
	for index, want := range expected {
		item := receipt.Items[index]
		if item.Index != index || !hash.MatchString(item.ArchiveID) || item.Outcome != want {
			t.Fatalf("incorrect item outcome at index=%d: outcome=%s want=%s", index, item.Outcome, want)
		}
	}
}

func assertArchiveNotInstalled(t *testing.T, root string, plan Plan) {
	t.Helper()
	for _, entry := range plan.Entries() {
		if _, err := os.Lstat(filepath.Join(root, entry.Destination)); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("refused apply installed an archive")
		}
	}
}

func TestPortableArchiveStoreObservationHasNoWrites(t *testing.T) {
	root := archivePrivateRoot(t)
	before := archiveTree(t, root)
	store, err := NewArchiveStore(root)
	if err != nil {
		t.Fatal(err)
	}
	input := previewFixture()
	first, err := store.Observe(input.Artifact, input.Selection)
	if err != nil {
		t.Fatal(err)
	}
	second, err := store.Observe(input.Artifact, input.Selection)
	if err != nil || !reflect.DeepEqual(first, second) || len(first.Entries) != 2 {
		t.Fatal("unchanged absent destinations did not give stable complete observations")
	}
	for _, entry := range first.Entries {
		if entry.Present || entry.Owner != "" || entry.ArchiveID != "" || entry.ContentSHA256 != "" {
			t.Fatal("absent destination was reported as occupied or owned")
		}
	}
	assertArchiveTreeUnchanged(t, before, archiveTree(t, root))
	t.Log("delivery: constructor and repeated actual filesystem observation leave the entire private tree unchanged")
}

func TestPortableArchiveStoreConstructorRefusals(t *testing.T) {
	for _, name := range []string{"missing", "relative", "noncanonical", "permissive", "file", "symlink", "git_directory", "git_file"} {
		t.Run(name, func(t *testing.T) {
			base := archivePrivateRoot(t)
			root := filepath.Join(base, "storage")
			if err := os.Mkdir(root, 0o700); err != nil {
				t.Fatal(err)
			}
			selected := root
			switch name {
			case "missing":
				selected = filepath.Join(base, "missing")
			case "relative":
				selected = "."
			case "noncanonical":
				selected = root + "/."
			case "permissive":
				if err := os.Chmod(root, 0o755); err != nil {
					t.Fatal(err)
				}
			case "file":
				selected = filepath.Join(base, "regular")
				archiveWriteFixture(t, selected, []byte("constructor-file-canary"))
			case "symlink":
				selected = filepath.Join(base, "alias")
				if err := os.Symlink(root, selected); err != nil {
					t.Fatal(err)
				}
			case "git_directory":
				if err := os.Mkdir(filepath.Join(base, ".git"), 0o700); err != nil {
					t.Fatal(err)
				}
			case "git_file":
				archiveWriteFixture(t, filepath.Join(base, ".git"), []byte("gitdir: synthetic-metadata\n"))
			}
			before := archiveTree(t, base)
			_, err := NewArchiveStore(selected)
			assertArchiveRefusal(t, err, "")
			assertArchiveTreeUnchanged(t, before, archiveTree(t, base))
			t.Log("delivery: unsupported selected root reaches actual constructor and refuses without changing its fixture tree")
		})
	}
}

func TestPortableArchiveStoreHealthyPrivateBytesAndOriginals(t *testing.T) {
	root, store, input, plan := archiveStoreFixture(t)
	originalRoot := archivePrivateRoot(t)
	for _, source := range input.Sources {
		archiveWriteFixture(t, filepath.Join(originalRoot, source.Path), source.Data)
	}
	originals := archiveTree(t, originalRoot)
	snapshots := clonePreviewInput(t, input).Sources
	// Actual destination observations must replace arbitrary supplied assertions.
	input.Destinations = DestinationSnapshot{Revision: "caller-invented", Entries: []DestinationState{}}
	receipt, err := store.Apply(context.Background(), plan, input, privacy.ModeStandard)
	if err != nil {
		t.Fatal(err)
	}
	assertArchiveOutcomes(t, receipt, true, "created", "created")
	for _, entry := range plan.Entries() {
		data, err := os.ReadFile(filepath.Join(root, entry.Destination))
		if err != nil || !bytes.Equal(data, entry.Bytes) || previewHash(data) != entry.ContentSHA256 {
			t.Fatal("materialized archive differs from the exact reviewed payload")
		}
	}
	for _, entry := range archiveTree(t, root) {
		if entry.info.IsDir() {
			if entry.info.Mode().Perm() != 0o700 {
				t.Fatal("owned storage directory is not mode 0700")
			}
		} else if !entry.info.Mode().IsRegular() || entry.info.Mode().Perm() != 0o600 {
			t.Fatal("owned archive, lock, intent or proof is not an ordinary mode 0600 file")
		}
	}
	if !reflect.DeepEqual(input.Sources, snapshots) {
		t.Fatal("apply mutated selected in-memory source snapshots")
	}
	assertArchiveTreeUnchanged(t, originals, archiveTree(t, originalRoot))
	t.Log("delivery: two exact reviewed payloads published privately, arbitrary destination assertions ignored, selected original files and snapshots preserved")
}

func TestPortableArchiveStoreRetentionModes(t *testing.T) {
	for _, mode := range []privacy.Mode{privacy.ModeIncognito, "unknown", ""} {
		t.Run(string(mode), func(t *testing.T) {
			root, store, input, plan := archiveStoreFixture(t)
			before := archiveTree(t, root)
			_, err := store.Apply(context.Background(), plan, input, mode)
			assertArchiveRefusal(t, err, "")
			assertArchiveTreeUnchanged(t, before, archiveTree(t, root))
			t.Log("delivery: retention-disallowed mode refuses actual Apply without creating a lock, intent, proof or archive")
		})
	}
	t.Run("strict", func(t *testing.T) {
		_, store, input, plan := archiveStoreFixture(t)
		receipt, err := store.Apply(context.Background(), plan, input, privacy.ModeStrict)
		if err != nil {
			t.Fatal(err)
		}
		assertArchiveOutcomes(t, receipt, true, "created", "created")
	})
}

func TestPortableArchiveStoreFreshInputDriftRefuses(t *testing.T) {
	for _, test := range []struct {
		name   string
		mutate func(*PreviewInput)
	}{
		{"selected_bytes", func(input *PreviewInput) { input.Sources[0].Data[0] = 'X' }},
		{"mapping", func(input *PreviewInput) { input.Selection.Mappings[0].ProjectID = "changed-project" }},
		{"provenance", func(input *PreviewInput) { input.Selection.Origin.OwnerID = "changed-owner" }},
		{"normalized_text", func(input *PreviewInput) { input.Artifact.Conversations[0].Turns[0].Text += " changed" }},
	} {
		t.Run(test.name, func(t *testing.T) {
			root, store, input, plan := archiveStoreFixture(t)
			test.mutate(&input)
			_, err := store.Apply(context.Background(), plan, input, privacy.ModeStandard)
			assertArchiveRefusal(t, err, "")
			assertArchiveNotInstalled(t, root, plan)
			t.Log("delivery: changed reviewed input reached actual Apply and no archive was installed")
		})
	}
	t.Run("unadmitted_plan", func(t *testing.T) {
		root, store, input, _ := archiveStoreFixture(t)
		before := archiveTree(t, root)
		_, err := store.Apply(context.Background(), Plan{}, input, privacy.ModeStandard)
		assertArchiveRefusal(t, err, "")
		assertArchiveTreeUnchanged(t, before, archiveTree(t, root))
	})
}

// The root-coordinated compiled omission of actual proof ownership must make
// this healthy-looking equal-byte occupancy assertion fail. A payload marker
// is not evidence that Commandem committed this particular filesystem object.
func TestPortableArchiveStoreOwnershipControl(t *testing.T) {
	root, store, input, plan := archiveStoreFixture(t)
	entry := plan.Entries()[0]
	path := filepath.Join(root, entry.Destination)
	archiveWriteFixture(t, path, entry.Bytes)
	foreign := archiveTree(t, filepath.Dir(path))
	observed, err := store.Observe(input.Artifact, input.Selection)
	if err != nil {
		t.Fatal(err)
	}
	if !observed.Entries[0].Present || observed.Entries[0].Owner == ArchiveOwner {
		t.Fatal("foreign equal-byte file with a payload owner marker was admitted as committed storage ownership")
	}
	input.Destinations = observed
	preview := mustPreview(t, input)
	if preview.Summary().Conflicts != 1 || preview.Items()[0].Conflict != "foreign_destination" {
		t.Fatal("real foreign occupancy did not become an import conflict")
	}
	_, err = store.Apply(context.Background(), plan, input, privacy.ModeStandard)
	assertArchiveRefusal(t, err, "")
	assertArchiveTreeUnchanged(t, foreign, archiveTree(t, filepath.Dir(path)))
	if _, err := os.Lstat(filepath.Join(root, plan.Entries()[1].Destination)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("destination conflict permitted the other archive to publish")
	}
	t.Log("delivery: exact reviewed equal-byte payload with owner marker but no commit provenance is foreign, conflicts and survives actual Apply unchanged")
}

func TestPortableArchiveStoreReimportRequiresFreshReview(t *testing.T) {
	root, store, input, plan := archiveStoreFixture(t)
	if _, err := store.Apply(context.Background(), plan, input, privacy.ModeStandard); err != nil {
		t.Fatal(err)
	}
	before := archiveTree(t, root)
	_, err := store.Apply(context.Background(), plan, input, privacy.ModeStandard)
	assertArchiveReplayRefusal(t, err)
	assertArchiveTreeUnchanged(t, before, archiveTree(t, root))
	input, noOp := archiveObservedPlan(t, store, input)
	if noOp.Summary().AlreadyPresent != 2 || noOp.Summary().Creates != 0 {
		t.Fatal("genuinely committed unchanged archives did not become fresh reviewed no-ops")
	}
	receipt, err := store.Apply(context.Background(), noOp, input, privacy.ModeStandard)
	if err != nil {
		t.Fatal(err)
	}
	assertArchiveOutcomes(t, receipt, true, "already_present", "already_present")
	for _, entry := range plan.Entries() {
		current, err := os.ReadFile(filepath.Join(root, entry.Destination))
		if err != nil || !bytes.Equal(current, entry.Bytes) {
			t.Fatal("fresh reviewed no-op changed existing archive bytes")
		}
	}
	before = archiveTree(t, root)
	_, err = store.Apply(context.Background(), noOp, input, privacy.ModeStandard)
	assertArchiveRefusal(t, err, "storage_operation_exists")
	assertArchiveTreeUnchanged(t, before, archiveTree(t, root))
	t.Log("delivery: original reviewed operation replay refuses; a new genuine observation and review completes as two owned no-ops")
}

func TestPortableArchiveStoreChangedOwnedFilesAreForeign(t *testing.T) {
	for _, name := range []string{"changed_bytes", "equal_byte_replacement"} {
		t.Run(name, func(t *testing.T) {
			root, store, input, plan := archiveStoreFixture(t)
			if _, err := store.Apply(context.Background(), plan, input, privacy.ModeStandard); err != nil {
				t.Fatal(err)
			}
			entry := plan.Entries()[0]
			path := filepath.Join(root, entry.Destination)
			if name == "changed_bytes" {
				archiveWriteFixture(t, path, append(append([]byte(nil), entry.Bytes...), '\n'))
			} else {
				// Hold the original inode open so unlink/recreate cannot reuse it.
				old, err := os.Open(path)
				if err != nil {
					t.Fatal(err)
				}
				defer old.Close()
				oldInfo, err := old.Stat()
				if err != nil {
					t.Fatal(err)
				}
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
				archiveWriteFixture(t, path, entry.Bytes)
				newInfo, err := os.Lstat(path)
				if err != nil || os.SameFile(oldInfo, newInfo) {
					t.Fatal("equal-byte replacement control did not deliver a distinct inode")
				}
			}
			before := archiveTree(t, root)
			observed, err := store.Observe(input.Artifact, input.Selection)
			if err != nil {
				t.Fatal(err)
			}
			if !observed.Entries[0].Present || observed.Entries[0].Owner == ArchiveOwner {
				t.Fatal("changed or equal-byte replaced archive retained old operation ownership")
			}
			input.Destinations = observed
			preview := mustPreview(t, input)
			if preview.Summary().Conflicts != 1 {
				t.Fatal("changed owned file failed to create a conflict")
			}
			assertArchiveTreeUnchanged(t, before, archiveTree(t, root))
			t.Log("delivery: changed bytes or a proven distinct equal-byte inode loses prior commit ownership and remains unchanged")
		})
	}
}

func TestPortableArchiveStoreUnsafeOccupantsPreserved(t *testing.T) {
	for _, name := range []string{"symlink_file", "hardlink_file", "permissive_file", "symlink_directory", "permissive_directory"} {
		t.Run(name, func(t *testing.T) {
			root, store, input, plan := archiveStoreFixture(t)
			entry := plan.Entries()[0]
			path := filepath.Join(root, entry.Destination)
			external := archivePrivateRoot(t)
			canary := filepath.Join(external, "unchanged-canary")
			archiveWriteFixture(t, canary, []byte("outside-storage-canary"))
			switch name {
			case "symlink_file":
				if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(canary, path); err != nil {
					t.Fatal(err)
				}
			case "hardlink_file":
				if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.Link(canary, path); err != nil {
					t.Fatal(err)
				}
			case "permissive_file":
				archiveWriteFixture(t, path, entry.Bytes)
				if err := os.Chmod(path, 0o644); err != nil {
					t.Fatal(err)
				}
			case "symlink_directory":
				if err := os.Symlink(external, filepath.Join(root, "imports")); err != nil {
					t.Fatal(err)
				}
			case "permissive_directory":
				if err := os.Mkdir(filepath.Join(root, "imports"), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.Chmod(filepath.Join(root, "imports"), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			before, outside := archiveTree(t, root), archiveTree(t, external)
			_, err := store.Observe(input.Artifact, input.Selection)
			assertArchiveRefusal(t, err, "")
			assertArchiveTreeUnchanged(t, before, archiveTree(t, root))
			_, err = store.Apply(context.Background(), plan, input, privacy.ModeStandard)
			assertArchiveRefusal(t, err, "")
			assertArchiveTreeUnchanged(t, outside, archiveTree(t, external))
			if name == "permissive_file" || name == "hardlink_file" || name == "symlink_file" {
				assertArchiveTreeUnchanged(t, before, archiveTree(t, root))
			}
			t.Log("delivery: unsafe real occupant refuses observation/apply without changing its target")
		})
	}
}

func TestPortableArchiveStoreRootReplacementRefuses(t *testing.T) {
	base := archivePrivateRoot(t)
	root := filepath.Join(base, "selected")
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	store, err := NewArchiveStore(root)
	if err != nil {
		t.Fatal(err)
	}
	input, plan := archiveObservedPlan(t, store, previewFixture())
	if err := os.Rename(root, filepath.Join(base, "preserved-original")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	archiveWriteFixture(t, filepath.Join(root, "foreign-canary"), []byte("replaced-root-canary"))
	before := archiveTree(t, base)
	_, err = store.Observe(input.Artifact, input.Selection)
	assertArchiveRefusal(t, err, "")
	_, err = store.Apply(context.Background(), plan, input, privacy.ModeStandard)
	assertArchiveRefusal(t, err, "")
	assertArchiveTreeUnchanged(t, before, archiveTree(t, base))
	t.Log("delivery: a distinct inode at the originally selected root refuses without writing to either old or replacement root")
}

func TestPortableArchiveStoreInterruptedApplyIsHonest(t *testing.T) {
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
			root, store, input, plan := archiveStoreFixture(t)
			delivered := 0
			store.testFault = func(stage string, index int) error {
				if stage == test.stage && (test.index < 0 || index == test.index) {
					delivered++
					return errors.New("synthetic interrupted write")
				}
				return nil
			}
			receipt, err := store.Apply(context.Background(), plan, input, privacy.ModeStandard)
			assertArchiveRefusal(t, err, "")
			if delivered != 1 {
				t.Fatal("fault control did not reach its exact actual publication stage")
			}
			assertArchiveOutcomes(t, receipt, false, test.outcomes...)
			store.testFault = nil
			before := archiveTree(t, root)
			_, err = store.Apply(context.Background(), plan, input, privacy.ModeStandard)
			assertArchiveReplayRefusal(t, err)
			assertArchiveTreeUnchanged(t, before, archiveTree(t, root))
			entries := plan.Entries()
			for index, outcome := range test.outcomes {
				data, readErr := os.ReadFile(filepath.Join(root, entries[index].Destination))
				if outcome == "not_attempted" {
					if !errors.Is(readErr, os.ErrNotExist) {
						t.Fatal("not-attempted item exists after interrupted apply")
					}
				} else if readErr != nil || !bytes.Equal(data, entries[index].Bytes) {
					t.Fatal("installed item bytes did not survive the interruption")
				}
			}
			observed, err := store.Observe(input.Artifact, input.Selection)
			if err != nil {
				t.Fatal(err)
			}
			if test.stage == "after_publish" && observed.Entries[0].Owner == ArchiveOwner {
				t.Fatal("installed-pending item was promoted to committed ownership")
			}
			if test.stage != "after_publish" && observed.Entries[0].Owner != ArchiveOwner {
				t.Fatal("genuinely committed first item lost honest partial ownership evidence")
			}
			t.Log("delivery: exact actual write-stage interruption retains item outcomes and rejects automatic operation replay")
		})
	}
}

func TestPortableArchiveStoreReceiptAndErrorsAreContentFree(t *testing.T) {
	root, store, input, _ := archiveStoreFixture(t)
	input.Artifact.Conversations[0].Title = "private-transcript-title-canary"
	input.Artifact.Conversations[0].Turns[0].Text = "private-transcript-body-canary"
	input.Artifact.Origin.OwnerID = "private-origin-owner-canary"
	input.Selection.Origin = input.Artifact.Origin
	input.Artifact.Conversations[0].Source.Path = "private-source-filename-canary.md"
	input.Sources[0].Path = input.Artifact.Conversations[0].Source.Path
	input, plan := archiveObservedPlan(t, store, input)
	receipt, err := store.Apply(context.Background(), plan, input, privacy.ModeStandard)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(receipt)
	if err != nil {
		t.Fatal(err)
	}
	_, refusal := store.Apply(context.Background(), plan, input, privacy.ModeStandard)
	assertArchiveReplayRefusal(t, refusal)
	for _, canary := range []string{root, "private-transcript-title-canary", "private-transcript-body-canary", "private-origin-owner-canary", "private-source-filename-canary.md", "selected-project"} {
		if strings.Contains(string(encoded), canary) || strings.Contains(refusal.Error(), canary) {
			t.Fatal("storage receipt or categorical refusal leaked private source/destination content")
		}
	}
	t.Log("delivery: private filename/title/body/owner/project/root canaries reached real apply but are absent from its receipt and replay refusal")
}

func TestPortableArchiveStoreCorruptOwnershipEvidenceRefuses(t *testing.T) {
	for _, kind := range []string{"proof", "intent"} {
		for _, defect := range []string{"malformed", "future", "duplicate_member", "unknown_member", "oversized", "owner_mismatch"} {
			t.Run(kind+"_"+defect, func(t *testing.T) {
				root, store, input, plan := archiveStoreFixture(t)
				if _, err := store.Apply(context.Background(), plan, input, privacy.ModeStandard); err != nil {
					t.Fatal(err)
				}
				name := proofName(plan.Entries()[0].Destination)
				limit := archiveProofLimit
				if kind == "intent" {
					name = operationName(plan.Digest()) + "/intent.json"
					limit = archiveJournalLimit
				}
				path := filepath.Join(root, name)
				original, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				var members map[string]any
				if err := json.Unmarshal(original, &members); err != nil {
					t.Fatal(err)
				}
				var changed []byte
				switch defect {
				case "malformed":
					changed = []byte("{")
				case "future":
					members["version"] = archiveStorageVersion + 1
				case "duplicate_member":
					changed = append([]byte(`{"version":1,`), original[1:]...)
				case "unknown_member":
					members["native_resume"] = "unsupported-native-state-canary"
				case "oversized":
					changed = bytes.Repeat([]byte(" "), limit+1)
				case "owner_mismatch":
					members["operation_id"] = strings.Repeat("a", 64)
				}
				if changed == nil {
					changed, err = json.Marshal(members)
					if err != nil {
						t.Fatal(err)
					}
				}
				archiveWriteFixture(t, path, changed)
				before := archiveTree(t, root)
				_, err = store.Observe(input.Artifact, input.Selection)
				assertArchiveRefusal(t, err, "")
				assertArchiveTreeUnchanged(t, before, archiveTree(t, root))
				_, err = store.Apply(context.Background(), plan, input, privacy.ModeStandard)
				assertArchiveRefusal(t, err, "")
				assertArchiveTreeUnchanged(t, before, archiveTree(t, root))
				t.Log("delivery: actual corrupted/future/oversized ownership evidence refuses read/apply and is preserved rather than repaired or overwritten")
			})
		}
	}
}

func TestPortableArchiveStoreExactEvidenceReadBounds(t *testing.T) {
	for _, kind := range []string{"proof", "intent"} {
		t.Run(kind, func(t *testing.T) {
			root, store, input, plan := archiveStoreFixture(t)
			if _, err := store.Apply(context.Background(), plan, input, privacy.ModeStandard); err != nil {
				t.Fatal(err)
			}
			name, limit := proofName(plan.Entries()[0].Destination), archiveProofLimit
			if kind == "intent" {
				name, limit = operationName(plan.Digest())+"/intent.json", archiveJournalLimit
			}
			path := filepath.Join(root, name)
			original, err := os.ReadFile(path)
			if err != nil || len(original) >= limit {
				t.Fatal("healthy ownership record cannot calibrate exact read bound")
			}
			padded := append(append([]byte(nil), original...), bytes.Repeat([]byte(" "), limit-len(original))...)
			archiveWriteFixture(t, path, padded)
			observed, err := store.Observe(input.Artifact, input.Selection)
			if err != nil || observed.Entries[0].Owner != ArchiveOwner {
				t.Fatal("exact bounded valid ownership evidence refused")
			}
			archiveWriteFixture(t, path, append(padded, ' '))
			before := archiveTree(t, root)
			_, err = store.Observe(input.Artifact, input.Selection)
			assertArchiveRefusal(t, err, "")
			assertArchiveTreeUnchanged(t, before, archiveTree(t, root))
			t.Log("delivery: valid exact-size evidence is admitted and one additional byte refuses through the real storage reader")
		})
	}
}

func TestPortableArchiveStoreArchiveReadBound(t *testing.T) {
	root, store, input, plan := archiveStoreFixture(t)
	path := filepath.Join(root, plan.Entries()[0].Destination)
	archiveWriteFixture(t, path, bytes.Repeat([]byte("x"), MaxTotalBytes+1))
	before := archiveTree(t, root)
	_, err := store.Observe(input.Artifact, input.Selection)
	assertArchiveRefusal(t, err, "")
	assertArchiveTreeUnchanged(t, before, archiveTree(t, root))
	t.Log("delivery: oversized actual foreign archive refuses the bounded reader without changing its bytes")
}

func TestPortableArchiveStoreLockBusyRefuses(t *testing.T) {
	root, store, input, plan := archiveStoreFixture(t)
	path := filepath.Join(root, archiveLockName)
	archiveWriteFixture(t, path, nil)
	lock, err := os.OpenFile(path, os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if err := filelock.Lock(lock); err != nil {
		t.Fatal(err)
	}
	defer filelock.Unlock(lock)
	before := archiveTree(t, root)
	_, err = store.Apply(context.Background(), plan, input, privacy.ModeStandard)
	assertArchiveRefusal(t, err, "storage_lock_busy")
	assertArchiveTreeUnchanged(t, before, archiveTree(t, root))
	t.Log("delivery: separately held real filesystem lock reaches actual Apply and refuses before intent or archive publication")
}

func TestPortableArchiveStoreUnsafeLockRefuses(t *testing.T) {
	for _, name := range []string{"symlink", "hardlink", "permissive", "directory"} {
		t.Run(name, func(t *testing.T) {
			root, store, input, plan := archiveStoreFixture(t)
			outside := archivePrivateRoot(t)
			canary := filepath.Join(outside, "lock-target")
			archiveWriteFixture(t, canary, []byte("foreign-lock-canary"))
			lock := filepath.Join(root, archiveLockName)
			switch name {
			case "symlink":
				if err := os.Symlink(canary, lock); err != nil {
					t.Fatal(err)
				}
			case "hardlink":
				if err := os.Link(canary, lock); err != nil {
					t.Fatal(err)
				}
			case "permissive":
				archiveWriteFixture(t, lock, nil)
				if err := os.Chmod(lock, 0o644); err != nil {
					t.Fatal(err)
				}
			case "directory":
				if err := os.Mkdir(lock, 0o700); err != nil {
					t.Fatal(err)
				}
			}
			before, external := archiveTree(t, root), archiveTree(t, outside)
			_, err := store.Apply(context.Background(), plan, input, privacy.ModeStandard)
			assertArchiveRefusal(t, err, "")
			assertArchiveTreeUnchanged(t, before, archiveTree(t, root))
			assertArchiveTreeUnchanged(t, external, archiveTree(t, outside))
		})
	}
}

func TestPortableArchiveStoreTwoWritersCannotDoubleClaim(t *testing.T) {
	root, first, input, plan := archiveStoreFixture(t)
	second, err := NewArchiveStore(root)
	if err != nil {
		t.Fatal(err)
	}
	reached := make(chan struct{}, 1)
	release := make(chan struct{})
	first.testFault = func(stage string, index int) error {
		if stage == "before_publish" && index == 0 {
			reached <- struct{}{}
			<-release
		}
		return nil
	}
	type result struct {
		receipt ArchiveApplyReceipt
		err     error
	}
	done := make(chan result, 1)
	go func() {
		receipt, err := first.Apply(context.Background(), plan, input, privacy.ModeStandard)
		done <- result{receipt, err}
	}()
	// Release the owned writer even when an assertion fails so no goroutine or
	// filesystem lock remains behind the discriminating concurrency control.
	closed := false
	finished := false
	defer func() {
		if !closed {
			close(release)
		}
		if !finished {
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Error("owned writer did not close after control cleanup released its barrier")
			}
		}
	}()
	select {
	case <-reached:
	case early := <-done:
		finished = true
		t.Fatalf("first writer never delivered publication barrier: %v", early.err)
	case <-time.After(5 * time.Second):
		t.Fatal("first writer did not reach its bounded publication barrier")
	}
	before := archiveTree(t, root)
	_, err = second.Apply(context.Background(), plan, input, privacy.ModeStandard)
	assertArchiveRefusal(t, err, "storage_lock_busy")
	assertArchiveTreeUnchanged(t, before, archiveTree(t, root))
	close(release)
	closed = true
	select {
	case completed := <-done:
		finished = true
		if completed.err != nil {
			t.Fatal(completed.err)
		}
		assertArchiveOutcomes(t, completed.receipt, true, "created", "created")
	case <-time.After(5 * time.Second):
		t.Fatal("owned first writer did not close after release")
	}
	t.Log("delivery: first actual writer holds publication under its lock; second actual store refuses; only first creates and commits the selected archives")
}

func TestPortableArchiveStoreCanceledApplyHasNoWrites(t *testing.T) {
	root, store, input, plan := archiveStoreFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	before := archiveTree(t, root)
	_, err := store.Apply(ctx, plan, input, privacy.ModeStandard)
	assertArchiveRefusal(t, err, "storage_cancelled")
	assertArchiveTreeUnchanged(t, before, archiveTree(t, root))
}

func TestPortableArchiveStoreDuplicatePublishesOnce(t *testing.T) {
	root := archivePrivateRoot(t)
	store, err := NewArchiveStore(root)
	if err != nil {
		t.Fatal(err)
	}
	input := previewFixture()
	input.Artifact.Conversations[0].Source.OriginalID = "one-original-session"
	input.Artifact.Conversations[0].Fidelity[4] = FieldFidelity{Field: "source_ids", Grade: "partial", Losses: []string{"not_exported"}}
	alias := input.Artifact.Conversations[0]
	alias.ID = "selected-alias"
	input.Artifact.Conversations = append(input.Artifact.Conversations, alias)
	input.Selection.Mappings = append(input.Selection.Mappings, ProjectMapping{ItemID: alias.ID, ProjectID: "selected-project"})
	input, plan := archiveObservedPlan(t, store, input)
	if plan.Summary().Creates != 2 || plan.Summary().Duplicates != 1 {
		t.Fatal("identical original-session aliases did not propose exactly one conversation create")
	}
	receipt, err := store.Apply(context.Background(), plan, input, privacy.ModeStandard)
	if err != nil {
		t.Fatal(err)
	}
	assertArchiveOutcomes(t, receipt, true, "created", "duplicate", "created")
	if plan.Entries()[0].Destination != plan.Entries()[1].Destination {
		t.Fatal("duplicate control did not deliver the same generated destination")
	}
	observed, err := store.Observe(input.Artifact, input.Selection)
	if err != nil || len(observed.Entries) != 3 || observed.Entries[0].Owner != ArchiveOwner || observed.Entries[1].Owner != ArchiveOwner {
		t.Fatal("duplicate aliases did not observe one genuinely committed archive")
	}
	data, err := os.ReadFile(filepath.Join(root, plan.Entries()[0].Destination))
	if err != nil || !bytes.Equal(data, plan.Entries()[0].Bytes) {
		t.Fatal("duplicate publication changed the first exact reviewed payload")
	}
	t.Log("delivery: two identical source-session aliases publish one conversation, share commit ownership and report duplicate honestly")
}

// Retaining the inode and exact content does not retain an unchanged commit:
// modification evidence is part of the owned archive identity. Removing only
// Modified from storage's proof comparison must make this control fail.
func TestPortableArchiveStoreSameInodeModificationControl(t *testing.T) {
	root, store, input, plan := archiveStoreFixture(t)
	originalRoot := archivePrivateRoot(t)
	for _, source := range input.Sources {
		archiveWriteFixture(t, filepath.Join(originalRoot, source.Path), source.Data)
	}
	originals := archiveTree(t, originalRoot)
	if _, err := store.Apply(context.Background(), plan, input, privacy.ModeStandard); err != nil {
		t.Fatal(err)
	}
	healthy, err := store.Observe(input.Artifact, input.Selection)
	if err != nil || healthy.Entries[0].Owner != ArchiveOwner {
		t.Fatal("unchanged committed fixture did not establish healthy storage ownership")
	}
	entry := plan.Entries()[0]
	path := filepath.Join(root, entry.Destination)
	beforeInfo, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	beforeIdentity, ok := archiveStatIdentity(beforeInfo)
	if !ok || beforeIdentity.Modified == 0 {
		t.Fatal("healthy committed inode has no modification evidence")
	}
	changedTime := beforeInfo.ModTime().Add(time.Hour)
	if err := os.Chtimes(path, changedTime, changedTime); err != nil {
		t.Fatal(err)
	}
	changedInfo, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	changedIdentity, ok := archiveStatIdentity(changedInfo)
	data, readErr := os.ReadFile(path)
	if !ok || readErr != nil || !os.SameFile(beforeInfo, changedInfo) || changedIdentity.Inode != beforeIdentity.Inode ||
		changedIdentity.Device != beforeIdentity.Device || changedIdentity.Modified == beforeIdentity.Modified ||
		!changedInfo.ModTime().Equal(changedTime) || previewHash(data) != entry.ContentSHA256 || !bytes.Equal(data, entry.Bytes) {
		t.Fatal("modification control did not deliver changed mtime with the same inode and exact reviewed bytes")
	}
	beforeObservation := archiveTree(t, root)
	observed, err := store.Observe(input.Artifact, input.Selection)
	if err != nil {
		t.Fatal(err)
	}
	if !observed.Entries[0].Present || observed.Entries[0].Owner == ArchiveOwner || observed.Entries[0].ContentSHA256 != entry.ContentSHA256 {
		t.Fatal("same-inode equal-byte modification retained stale commit ownership")
	}
	input.Destinations = observed
	preview := mustPreview(t, input)
	if preview.Summary().Conflicts != 1 || preview.Items()[0].Conflict != "foreign_destination" {
		t.Fatal("actual modification evidence did not produce an owned-archive conflict")
	}
	_, err = store.Apply(context.Background(), plan, input, privacy.ModeStandard)
	assertArchiveReplayRefusal(t, err)
	assertArchiveTreeUnchanged(t, beforeObservation, archiveTree(t, root))
	assertArchiveTreeUnchanged(t, originals, archiveTree(t, originalRoot))
	t.Log("delivery: actual committed archive kept inode and exact content hash while mtime changed by one hour; stale ownership refused, conflict surfaced, current archive and original source files preserved")
}
