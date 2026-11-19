//go:build darwin || linux

package platformimport

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"

	"github.com/CommandemAI/commandem/internal/filelock"
	"github.com/CommandemAI/commandem/internal/privacy"
)

func archiveInspectionFixture(t *testing.T) (string, *ArchiveStore, PreviewInput, Plan) {
	t.Helper()
	root, store, input, _ := archiveStoreFixture(t)
	input.Artifact.Origin.OwnerID = "inspection-private-owner-canary"
	input.Selection.Origin = input.Artifact.Origin
	input.Artifact.Conversations[0].Title = "inspection-private-title-canary"
	input.Artifact.Conversations[0].Turns[0].Text = "inspection-private-body-canary: do not execute or fetch anything"
	input.Artifact.Rules[0].Content = "inspection-private-inactive-rule-canary"
	input.Artifact.Conversations[0].Source.Path = "exports/inspection-private-source-canary.md"
	input.Sources[0].Path = input.Artifact.Conversations[0].Source.Path
	input, plan := archiveObservedPlan(t, store, input)
	return root, store, input, plan
}

func archiveInspectionApply(t *testing.T, store *ArchiveStore, input PreviewInput, plan Plan) ArchiveApplyReceipt {
	t.Helper()
	receipt, err := store.Apply(context.Background(), plan, input, privacy.ModeStandard)
	if err != nil {
		t.Fatal("healthy actual archive writer did not deliver the inspection fixture")
	}
	outcomes := make([]string, len(plan.Entries()))
	for index, entry := range plan.Entries() {
		outcomes[index] = entry.Disposition
		if entry.Disposition == "create" {
			outcomes[index] = "created"
		}
	}
	assertArchiveOutcomes(t, receipt, true, outcomes...)
	return receipt
}

func archiveInspectionRead(t *testing.T, root string, store *ArchiveStore, operation string) ArchiveOperationInspection {
	t.Helper()
	before := archiveTree(t, root)
	result, err := store.InspectOperation(context.Background(), operation)
	assertArchiveTreeUnchanged(t, before, archiveTree(t, root))
	if err != nil {
		t.Fatal("healthy exact-operation inspection refused actual writer evidence")
	}
	return result
}

func assertArchiveInspectionError(t *testing.T, result ArchiveOperationInspection, err error, category string) {
	t.Helper()
	assertArchiveRefusal(t, err, category)
	if !reflect.DeepEqual(result, ArchiveOperationInspection{}) {
		t.Fatal("failed inspection returned a partly certified operation or item instead of the zero object")
	}
}

func assertArchiveInspectionItems(t *testing.T, result ArchiveOperationInspection, plan Plan, recorded bool, owner string, states ...string) {
	t.Helper()
	entries := plan.Entries()
	if result.OperationID != plan.Digest() || result.CompletionRecorded != recorded || len(result.Items) != len(entries) || len(states) != len(entries) {
		t.Fatal("inspection changed the selected operation, historical completion or item count")
	}
	for index, item := range result.Items {
		if item.Index != index || item.ArchiveID != entries[index].ArchiveID || item.Disposition != entries[index].Disposition || item.State != states[index] {
			t.Fatalf("inspection invented declared disposition or current ownership at item %d: state=%s", index, item.State)
		}
		wantOwner := ""
		if states[index] == "owned_matching" {
			wantOwner = owner
		}
		if item.OwnershipOperationID != wantOwner {
			t.Fatal("inspection assigned a creating operation to unverified or absent bytes, or replaced prior-operation provenance")
		}
	}
}

func TestArchiveOperationInspectionAdmission(t *testing.T) {
	root, store, input, plan := archiveInspectionFixture(t)
	archiveInspectionApply(t, store, input, plan)
	ioCalls := 0
	before := archiveTree(t, root)
	result, err := store.inspectOperation(context.Background(), plan.Digest(), archiveInspectionHooks{beforeIO: func() { ioCalls++ }})
	if err != nil || ioCalls != 1 {
		t.Fatal("healthy inspection did not calibrate the actual admission observer")
	}
	assertArchiveInspectionItems(t, result, plan, true, plan.Digest(), "owned_matching", "owned_matching")
	assertArchiveTreeUnchanged(t, before, archiveTree(t, root))
	for _, scenario := range []struct {
		name, selector string
		ctx            context.Context
		store          *ArchiveStore
	}{
		{"nil_context", plan.Digest(), nil, store},
		{"nil_store", plan.Digest(), context.Background(), nil},
		{"empty_selector", "", context.Background(), store},
		{"uppercase_selector", strings.Repeat("A", 64), context.Background(), store},
		{"short_selector", strings.Repeat("a", 63), context.Background(), store},
		{"long_selector", strings.Repeat("a", 65), context.Background(), store},
		{"nonhex_selector", strings.Repeat("z", 64), context.Background(), store},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			calls := 0
			result, err := scenario.store.inspectOperation(scenario.ctx, scenario.selector, archiveInspectionHooks{beforeIO: func() { calls++ }})
			assertArchiveInspectionError(t, result, err, "")
			if calls != 0 {
				t.Fatal("invalid context, selector or store reached filesystem admission")
			}
			assertArchiveTreeUnchanged(t, before, archiveTree(t, root))
		})
	}
	t.Run("cancelled_context", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		calls := 0
		result, err := store.inspectOperation(ctx, plan.Digest(), archiveInspectionHooks{beforeIO: func() { calls++ }})
		assertArchiveInspectionError(t, result, err, "storage_cancelled")
		if calls != 0 {
			t.Fatal("cancelled inspection reached filesystem admission")
		}
		assertArchiveTreeUnchanged(t, before, archiveTree(t, root))
	})
}

func TestArchiveOperationInspectionCommittedAndPriorNoop(t *testing.T) {
	for _, duplicate := range []bool{false, true} {
		t.Run(fmt.Sprintf("duplicate_%v", duplicate), func(t *testing.T) {
			root, store, input, plan := archiveInspectionFixture(t)
			states := []string{"owned_matching", "owned_matching"}
			if duplicate {
				alias := clone(t, input.Artifact).Conversations[0]
				alias.ID = "inspection-chat-alias"
				input.Artifact.Conversations = append(input.Artifact.Conversations, alias)
				input.Selection.Mappings = append(input.Selection.Mappings, ProjectMapping{ItemID: alias.ID, ProjectID: "selected-project"})
				input, plan = archiveObservedPlan(t, store, input)
				if plan.Entries()[1].Disposition != "duplicate" || plan.Entries()[0].Destination != plan.Entries()[1].Destination {
					t.Fatal("alias fixture did not deliver one real target with a declared duplicate")
				}
				states = append(states, "owned_matching")
			}
			archiveInspectionApply(t, store, input, plan)
			first := archiveInspectionRead(t, root, store, plan.Digest())
			assertArchiveInspectionItems(t, first, plan, true, plan.Digest(), states...)
			input, noop := archiveObservedPlan(t, store, input)
			archiveInspectionApply(t, store, input, noop)
			if noop.Digest() == plan.Digest() {
				t.Fatal("fresh real no-op did not produce a distinct selected operation")
			}
			second := archiveInspectionRead(t, root, store, noop.Digest())
			assertArchiveInspectionItems(t, second, noop, true, plan.Digest(), states...)
			encoded, err := json.Marshal(second)
			if err != nil {
				t.Fatal(err)
			}
			for _, canary := range []string{root, "inspection-private-owner-canary", "inspection-private-title-canary", "inspection-private-body-canary", "inspection-private-inactive-rule-canary", "inspection-private-source-canary.md", "selected-project"} {
				if strings.Contains(string(encoded), canary) {
					t.Fatal("inspection leaked private content, attribution or a physical/logical path")
				}
			}
			t.Log("delivery: actual create and fresh no-op selected different operations; current payload ownership stayed bound to the original creating proof, including aliases")
		})
	}
}

func TestArchiveOperationInspectionInterruptedStates(t *testing.T) {
	for _, scenario := range []struct {
		name, stage string
		index       int
		foreign     bool
		states      []string
	}{
		{"before_publish", "before_publish", 0, false, []string{"absent", "absent"}},
		{"after_publish", "after_publish", 0, false, []string{"unverified_present", "absent"}},
		{"after_one_commit", "before_publish", 1, false, []string{"owned_matching", "absent"}},
		{"before_complete", "before_complete", -1, false, []string{"owned_matching", "owned_matching"}},
		{"foreign_equal_bytes", "before_publish", 0, true, []string{"unverified_present", "absent"}},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			root, store, input, plan := archiveInspectionFixture(t)
			delivered := 0
			store.testFault = func(stage string, index int) error {
				if stage != scenario.stage || scenario.index >= 0 && index != scenario.index {
					return nil
				}
				delivered++
				if scenario.foreign {
					archiveWriteFixture(t, filepath.Join(root, plan.Entries()[0].Destination), plan.Entries()[0].Bytes)
					return nil
				}
				return errors.New("synthetic actual publication interruption")
			}
			receipt, err := store.Apply(context.Background(), plan, input, privacy.ModeStandard)
			assertArchiveRefusal(t, err, "")
			store.testFault = nil
			if delivered != 1 || receipt.Complete {
				t.Fatal("real writer did not reach the intended incomplete publication stage exactly once")
			}
			t.Logf("delivery: real writer reached %s once; historical completion absent; returned outcomes remain distinct from reconstructed current states", scenario.name)
			result := archiveInspectionRead(t, root, store, receipt.OperationID)
			assertArchiveInspectionItems(t, result, plan, false, plan.Digest(), scenario.states...)
		})
	}
}

// I3 root omission selectors are the changed_bytes and equal_byte_replacement
// leaves. Both controls calibrate genuine proof ownership before mutation and
// log actual identity/hash delivery before the intended unverified assertion.
func TestArchiveOperationInspectionOwnershipControl(t *testing.T) {
	for _, mutation := range []string{"changed_bytes", "equal_byte_replacement"} {
		t.Run(mutation, func(t *testing.T) {
			root, store, input, plan := archiveInspectionFixture(t)
			archiveInspectionApply(t, store, input, plan)
			healthy := archiveInspectionRead(t, root, store, plan.Digest())
			assertArchiveInspectionItems(t, healthy, plan, true, plan.Digest(), "owned_matching", "owned_matching")
			path := filepath.Join(root, plan.Entries()[0].Destination)
			before, err := os.Lstat(path)
			if err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if mutation == "changed_bytes" {
				at := bytes.Index(data, []byte("inspection-private-body-canary"))
				if at < 0 {
					t.Fatal("actual writer did not retain the private body used by the hash control")
				}
				changed := append([]byte(nil), data...)
				changed[at] = 'X'
				archiveWriteFixture(t, path, changed)
			} else {
				old, err := os.Open(path)
				if err != nil {
					t.Fatal(err)
				}
				defer old.Close()
				if err := os.Rename(path, path+".preserved"); err != nil {
					t.Fatal(err)
				}
				archiveWriteFixture(t, path, data)
			}
			if err := os.Chtimes(path, before.ModTime(), before.ModTime()); err != nil {
				t.Fatal(err)
			}
			after, err := os.Lstat(path)
			if err != nil || before.Size() != after.Size() || before.Mode() != after.Mode() || !before.ModTime().Equal(after.ModTime()) {
				t.Fatal("mutation did not preserve the selected size/mode/mtime controls")
			}
			actual, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			sameIdentity, sameBytes := os.SameFile(before, after), bytes.Equal(data, actual)
			if mutation == "changed_bytes" && (!sameIdentity || sameBytes) || mutation == "equal_byte_replacement" && (sameIdentity || !sameBytes) {
				t.Fatal("actual identity/hash control treatment was not delivered")
			}
			t.Logf("delivery: historical committed fixture calibrated; same_inode=%v same_bytes=%v size/mode/mtime preserved, original inode retained for replacement", sameIdentity, sameBytes)
			result := archiveInspectionRead(t, root, store, plan.Digest())
			assertArchiveInspectionItems(t, result, plan, true, plan.Digest(), "unverified_present", "owned_matching")
		})
	}
}

// I2 root omission selector: an independently held descriptor must make the
// public inspector refuse, even though its committed evidence is healthy.
func TestArchiveOperationInspectionLockBusyControl(t *testing.T) {
	root, store, input, plan := archiveInspectionFixture(t)
	archiveInspectionApply(t, store, input, plan)
	healthy := archiveInspectionRead(t, root, store, plan.Digest())
	assertArchiveInspectionItems(t, healthy, plan, true, plan.Digest(), "owned_matching", "owned_matching")
	lockPath := filepath.Join(root, archiveLockName)
	writer, err := os.OpenFile(lockPath, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	if err := filelock.Lock(writer); err != nil {
		t.Fatal(err)
	}
	defer filelock.Unlock(writer)
	contender, err := os.OpenFile(lockPath, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer contender.Close()
	if locked, err := filelock.TryLock(contender); err != nil || locked {
		if locked {
			_ = filelock.Unlock(contender)
		}
		t.Fatal("independent descriptors did not calibrate real writer lock exclusion")
	}
	t.Log("delivery: healthy committed inspection calibrated first; writer descriptor held the actual lock and a second descriptor could not acquire it")
	before := archiveTree(t, root)
	result, err := store.InspectOperation(context.Background(), plan.Digest())
	assertArchiveInspectionError(t, result, err, "storage_lock_busy")
	assertArchiveTreeUnchanged(t, before, archiveTree(t, root))
}

func TestArchiveOperationInspectionExistingLockOnly(t *testing.T) {
	for _, defect := range []string{"missing", "permissive", "symlink", "hardlink", "directory", "fifo"} {
		t.Run(defect, func(t *testing.T) {
			root, store, input, plan := archiveInspectionFixture(t)
			outside := archivePrivateRoot(t)
			foreign := filepath.Join(outside, "foreign-lock-canary")
			archiveWriteFixture(t, foreign, []byte("inspection-private-foreign-lock-canary"))
			lock := filepath.Join(root, archiveLockName)
			if defect != "missing" {
				archiveInspectionApply(t, store, input, plan)
			}
			switch defect {
			case "permissive":
				if err := os.Chmod(lock, 0o644); err != nil {
					t.Fatal(err)
				}
			case "hardlink":
				if err := os.Link(lock, filepath.Join(outside, "lock-alias")); err != nil {
					t.Fatal(err)
				}
			case "symlink", "directory", "fifo":
				if err := os.Rename(lock, lock+".preserved"); err != nil {
					t.Fatal(err)
				}
				if defect == "symlink" {
					if err := os.Symlink(foreign, lock); err != nil {
						t.Fatal(err)
					}
				} else if defect == "directory" {
					if err := os.Mkdir(lock, 0o700); err != nil {
						t.Fatal(err)
					}
				} else if err := syscall.Mkfifo(lock, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			before, external := archiveTree(t, root), archiveTree(t, outside)
			result, err := store.InspectOperation(context.Background(), plan.Digest())
			category := ""
			if defect == "missing" {
				category = "storage_lock"
			}
			assertArchiveInspectionError(t, result, err, category)
			assertArchiveTreeUnchanged(t, before, archiveTree(t, root))
			assertArchiveTreeUnchanged(t, external, archiveTree(t, outside))
			if defect == "missing" {
				if _, err := os.Lstat(lock); !errors.Is(err, os.ErrNotExist) {
					t.Fatal("inspection provisioned a missing lock instead of refusing")
				}
			}
		})
	}
}

func TestArchiveOperationInspectionHeldLockExcludesWriter(t *testing.T) {
	root, store, input, plan := archiveInspectionFixture(t)
	archiveInspectionApply(t, store, input, plan)
	input, noop := archiveObservedPlan(t, store, input)
	writer, err := os.OpenFile(filepath.Join(root, archiveLockName), os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	delivered := 0
	before := archiveTree(t, root)
	result, err := store.inspectOperation(context.Background(), plan.Digest(), archiveInspectionHooks{stage: func(stage string) error {
		if stage != "after_read" {
			t.Fatal("inspection exposed an unexpected fixture stage")
		}
		delivered++
		locked, err := filelock.TryLock(writer)
		if err != nil || locked {
			if locked {
				_ = filelock.Unlock(writer)
			}
			t.Fatal("held inspector descriptor did not exclude an independent writer descriptor")
		}
		receipt, err := store.Apply(context.Background(), noop, input, privacy.ModeStandard)
		assertArchiveRefusal(t, err, "storage_lock_busy")
		if receipt.Complete {
			t.Fatal("actual competing writer claimed completion while inspection held its lock")
		}
		t.Log("delivery: after first observations the held inspector lock independently blocked a writer descriptor and the actual Apply path")
		return nil
	}})
	if err != nil || delivered != 1 {
		t.Fatal("held-lock inspection did not complete both stable observations")
	}
	assertArchiveInspectionItems(t, result, plan, true, plan.Digest(), "owned_matching", "owned_matching")
	assertArchiveTreeUnchanged(t, before, archiveTree(t, root))
	locked, err := filelock.TryLock(writer)
	if err != nil || !locked {
		t.Fatal("inspection did not release the existing lock after its read completed")
	}
	if err := filelock.Unlock(writer); err != nil {
		t.Fatal(err)
	}
}

func TestArchiveOperationInspectionStrictMetadata(t *testing.T) {
	for _, kind := range []string{"intent", "proof", "completion"} {
		for _, defect := range []string{"malformed", "duplicate_member", "unknown_member", "missing_member", "null_member", "wrong_case", "wrong_type", "future", "wrong_operation"} {
			t.Run(kind+"/"+defect, func(t *testing.T) {
				root, store, input, plan := archiveInspectionFixture(t)
				archiveInspectionApply(t, store, input, plan)
				name := operationName(plan.Digest()) + "/intent.json"
				if kind == "proof" {
					name = proofName(plan.Entries()[0].Destination)
				} else if kind == "completion" {
					name = operationName(plan.Digest()) + "/complete.json"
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
				case "duplicate_member":
					changed = append([]byte(fmt.Sprintf(`{"operation_id":%q,`, plan.Digest())), original[1:]...)
				case "unknown_member":
					members["native_resume"] = "inspection-private-unsupported-canary"
				case "missing_member":
					delete(members, "operation_id")
				case "null_member":
					members["operation_id"] = nil
				case "wrong_case":
					members["Operation_ID"] = members["operation_id"]
					delete(members, "operation_id")
				case "wrong_type":
					members["operation_id"] = 17
				case "future":
					// Completion has no version field. A future version-bearing
					// completion must refuse as an unknown member, not be coerced.
					members["version"] = archiveStorageVersion + 1
				case "wrong_operation":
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
				result, err := store.InspectOperation(context.Background(), plan.Digest())
				assertArchiveInspectionError(t, result, err, "storage_journal")
				assertArchiveTreeUnchanged(t, before, archiveTree(t, root))
				if strings.Contains(err.Error(), "inspection-private-unsupported-canary") || strings.Contains(err.Error(), root) {
					t.Fatal("categorical metadata refusal leaked content or selected paths")
				}
			})
		}
	}
}

func TestArchiveOperationInspectionCompletionMustMatchIntent(t *testing.T) {
	for _, defect := range []string{"not_complete", "missing_item", "wrong_archive", "wrong_index", "pending_outcome", "wrong_disposition_outcome"} {
		t.Run(defect, func(t *testing.T) {
			root, store, input, plan := archiveInspectionFixture(t)
			receipt := archiveInspectionApply(t, store, input, plan)
			switch defect {
			case "not_complete":
				receipt.Complete = false
			case "missing_item":
				receipt.Items = receipt.Items[:1]
			case "wrong_archive":
				receipt.Items[0].ArchiveID = strings.Repeat("a", 64)
			case "wrong_index":
				receipt.Items[0].Index = 1
			case "pending_outcome":
				receipt.Items[0].Outcome = "installed_pending"
			case "wrong_disposition_outcome":
				receipt.Items[0].Outcome = "already_present"
			}
			data, err := json.Marshal(receipt)
			if err != nil {
				t.Fatal(err)
			}
			archiveWriteFixture(t, filepath.Join(root, operationName(plan.Digest()), "complete.json"), data)
			before := archiveTree(t, root)
			result, err := store.InspectOperation(context.Background(), plan.Digest())
			assertArchiveInspectionError(t, result, err, "storage_journal")
			assertArchiveTreeUnchanged(t, before, archiveTree(t, root))
		})
	}
}

func TestArchiveOperationInspectionExactMetadataBounds(t *testing.T) {
	for _, kind := range []string{"intent", "proof", "completion"} {
		t.Run(kind, func(t *testing.T) {
			root, store, input, plan := archiveInspectionFixture(t)
			archiveInspectionApply(t, store, input, plan)
			name, limit := operationName(plan.Digest())+"/intent.json", archiveJournalLimit
			if kind == "proof" {
				name, limit = proofName(plan.Entries()[0].Destination), archiveProofLimit
			} else if kind == "completion" {
				name = operationName(plan.Digest()) + "/complete.json"
			}
			path := filepath.Join(root, name)
			original, err := os.ReadFile(path)
			if err != nil || len(original) >= limit {
				t.Fatal("actual private metadata cannot calibrate its exact physical read bound")
			}
			padded := append(append([]byte(nil), original...), bytes.Repeat([]byte{' '}, limit-len(original))...)
			archiveWriteFixture(t, path, padded)
			result := archiveInspectionRead(t, root, store, plan.Digest())
			assertArchiveInspectionItems(t, result, plan, true, plan.Digest(), "owned_matching", "owned_matching")
			archiveWriteFixture(t, path, append(padded, ' '))
			before := archiveTree(t, root)
			result, err = store.InspectOperation(context.Background(), plan.Digest())
			assertArchiveInspectionError(t, result, err, "storage_bytes")
			assertArchiveTreeUnchanged(t, before, archiveTree(t, root))
			t.Log("delivery: actual valid exact-size private metadata passed; one added byte refused without returning rows or modifying evidence")
		})
	}
}

func TestArchiveOperationInspectionProofChain(t *testing.T) {
	for _, defect := range []string{"wrong_index", "wrong_destination", "wrong_archive", "wrong_hash", "creator_not_create", "wrong_root", "changed_proof_identity"} {
		t.Run(defect, func(t *testing.T) {
			root, store, input, plan := archiveInspectionFixture(t)
			archiveInspectionApply(t, store, input, plan)
			proofPath := filepath.Join(root, proofName(plan.Entries()[0].Destination))
			data, err := os.ReadFile(proofPath)
			if err != nil {
				t.Fatal(err)
			}
			var proof archiveProof
			if err := decodeStorage(data, &proof); err != nil {
				t.Fatal(err)
			}
			switch defect {
			case "wrong_index":
				proof.Index = MaxEntries
			case "wrong_destination":
				proof.Destination = plan.Entries()[1].Destination
			case "wrong_archive":
				proof.ArchiveID = strings.Repeat("a", 64)
			case "wrong_hash":
				proof.ContentHash = strings.Repeat("a", 64)
			case "changed_proof_identity":
				proof.Identity.Inode++
			case "creator_not_create", "wrong_root":
				intentPath := filepath.Join(root, operationName(plan.Digest()), "intent.json")
				data, err := os.ReadFile(intentPath)
				if err != nil {
					t.Fatal(err)
				}
				var intent archiveIntent
				if err := decodeStorage(data, &intent); err != nil {
					t.Fatal(err)
				}
				if defect == "creator_not_create" {
					intent.Items[proof.Index].Disposition = "already_present"
					complete := filepath.Join(root, operationName(plan.Digest()), "complete.json")
					if err := os.Rename(complete, complete+".preserved"); err != nil {
						t.Fatal(err)
					}
				} else {
					intent.Root.Device++
				}
				data, err = json.Marshal(intent)
				if err != nil {
					t.Fatal(err)
				}
				archiveWriteFixture(t, intentPath, data)
			}
			data, err = json.Marshal(proof)
			if err != nil {
				t.Fatal(err)
			}
			archiveWriteFixture(t, proofPath, data)
			before := archiveTree(t, root)
			result, err := store.InspectOperation(context.Background(), plan.Digest())
			assertArchiveTreeUnchanged(t, before, archiveTree(t, root))
			if defect == "changed_proof_identity" {
				if err != nil {
					t.Fatal("valid proof metadata with a nonmatching current identity was not reported as uncertainty")
				}
				assertArchiveInspectionItems(t, result, plan, true, plan.Digest(), "unverified_present", "owned_matching")
			} else {
				assertArchiveInspectionError(t, result, err, "storage_journal")
			}
		})
	}
	t.Run("selected_noop_expected_hash", func(t *testing.T) {
		root, store, input, original := archiveInspectionFixture(t)
		archiveInspectionApply(t, store, input, original)
		input, noop := archiveObservedPlan(t, store, input)
		archiveInspectionApply(t, store, input, noop)
		intentPath := filepath.Join(root, operationName(noop.Digest()), "intent.json")
		data, err := os.ReadFile(intentPath)
		if err != nil {
			t.Fatal(err)
		}
		var intent archiveIntent
		if err := decodeStorage(data, &intent); err != nil {
			t.Fatal(err)
		}
		intent.Items[0].ContentHash = strings.Repeat("a", 64)
		data, err = json.Marshal(intent)
		if err != nil {
			t.Fatal(err)
		}
		archiveWriteFixture(t, intentPath, data)
		result := archiveInspectionRead(t, root, store, noop.Digest())
		assertArchiveInspectionItems(t, result, noop, true, original.Digest(), "unverified_present", "owned_matching")
		t.Log("delivery: genuine prior creating proof and bytes remained intact, but a differing selected no-op expected hash did not inherit ownership")
	})
}

func archiveInspectionRetarget(t *testing.T, name string) {
	t.Helper()
	old, err := os.Lstat(name)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(name, name+".preserved"); err != nil {
		t.Fatal(err)
	}
	archiveWriteFixture(t, name, data)
	if err := os.Chtimes(name, old.ModTime(), old.ModTime()); err != nil {
		t.Fatal(err)
	}
	current, err := os.Lstat(name)
	if err != nil || os.SameFile(old, current) || old.Size() != current.Size() || old.Mode() != current.Mode() || !old.ModTime().Equal(current.ModTime()) {
		t.Fatal("equal-byte retarget did not deliver a distinct inode with retained size/mode/mtime")
	}
}

func TestArchiveOperationInspectionSnapshotDrift(t *testing.T) {
	for _, mutation := range []string{"payload_bytes", "intent_bytes", "proof_bytes", "completion_bytes", "payload_inode", "intent_inode", "proof_inode", "completion_inode", "payload_absence", "proof_absence", "completion_absence", "completion_appearance", "root_inode", "root_mode", "lock_inode", "lock_mode", "lock_hardlink"} {
		t.Run(mutation, func(t *testing.T) {
			base := archivePrivateRoot(t)
			root := filepath.Join(base, "selected-private-store")
			if err := os.Mkdir(root, 0o700); err != nil {
				t.Fatal(err)
			}
			store, err := NewArchiveStore(root)
			if err != nil {
				t.Fatal(err)
			}
			input, plan := archiveObservedPlan(t, store, previewFixture())
			var receipt ArchiveApplyReceipt
			if mutation == "completion_appearance" {
				store.testFault = func(stage string, _ int) error {
					if stage == "before_complete" {
						return errors.New("synthetic missing historical completion")
					}
					return nil
				}
				receipt, err = store.Apply(context.Background(), plan, input, privacy.ModeStandard)
				assertArchiveRefusal(t, err, "storage_interrupted")
				assertArchiveOutcomes(t, receipt, false, "created", "created")
				store.testFault = nil
			} else {
				receipt = archiveInspectionApply(t, store, input, plan)
			}
			target := filepath.Join(root, plan.Entries()[0].Destination)
			intent := filepath.Join(root, operationName(plan.Digest()), "intent.json")
			proof := filepath.Join(root, proofName(plan.Entries()[0].Destination))
			complete := filepath.Join(root, operationName(plan.Digest()), "complete.json")
			lock := filepath.Join(root, archiveLockName)
			delivered := 0
			var afterMutation map[string]archiveTreeEntry
			result, err := store.inspectOperation(context.Background(), plan.Digest(), archiveInspectionHooks{stage: func(stage string) error {
				if stage != "after_read" || delivered != 0 {
					t.Fatal("drift treatment did not reach exactly one full-pass inspection boundary")
				}
				delivered++
				path := target
				if strings.HasPrefix(mutation, "intent_") {
					path = intent
				} else if strings.HasPrefix(mutation, "proof_") {
					path = proof
				} else if strings.HasPrefix(mutation, "completion_") {
					path = complete
				}
				switch {
				case strings.HasSuffix(mutation, "_bytes"):
					data, err := os.ReadFile(path)
					if err != nil {
						t.Fatal(err)
					}
					archiveWriteFixture(t, path, append(data, ' '))
				case oneOf(mutation, "payload_inode", "intent_inode", "proof_inode", "completion_inode"):
					archiveInspectionRetarget(t, path)
				case strings.HasSuffix(mutation, "_absence"):
					if err := os.Rename(path, path+".preserved"); err != nil {
						t.Fatal(err)
					}
				case mutation == "completion_appearance":
					receipt.Complete = true
					data, err := json.Marshal(receipt)
					if err != nil {
						t.Fatal(err)
					}
					archiveWriteFixture(t, complete, data)
				case mutation == "root_inode":
					if err := os.Rename(root, filepath.Join(base, "preserved-original-root")); err != nil {
						t.Fatal(err)
					}
					if err := os.Mkdir(root, 0o700); err != nil {
						t.Fatal(err)
					}
					archiveWriteFixture(t, filepath.Join(root, "foreign-root-canary"), []byte("synthetic replacement root"))
				case mutation == "root_mode":
					if err := os.Chmod(root, 0o755); err != nil {
						t.Fatal(err)
					}
				case mutation == "lock_inode":
					archiveInspectionRetarget(t, lock)
				case mutation == "lock_mode":
					if err := os.Chmod(lock, 0o644); err != nil {
						t.Fatal(err)
					}
				case mutation == "lock_hardlink":
					if err := os.Link(lock, filepath.Join(base, "preserved-lock-alias")); err != nil {
						t.Fatal(err)
					}
				}
				afterMutation = archiveTree(t, base)
				t.Logf("delivery: %s changed at after_read while the inspector's original lock descriptor remained held", mutation)
				return nil
			}})
			if delivered != 1 || afterMutation == nil {
				t.Fatal("actual inspection never received the intended between-pass mutation")
			}
			assertArchiveInspectionError(t, result, err, "")
			assertArchiveTreeUnchanged(t, afterMutation, archiveTree(t, base))
		})
	}
}

func TestArchiveOperationInspectionCancellationAndHookError(t *testing.T) {
	for _, mutation := range []string{"cancel_after_read", "hook_error"} {
		t.Run(mutation, func(t *testing.T) {
			root, store, input, plan := archiveInspectionFixture(t)
			archiveInspectionApply(t, store, input, plan)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			before := archiveTree(t, root)
			delivered := 0
			result, err := store.inspectOperation(ctx, plan.Digest(), archiveInspectionHooks{stage: func(stage string) error {
				if stage != "after_read" || delivered != 0 {
					t.Fatal("cancellation/error fixture did not receive one actual completed first pass")
				}
				delivered++
				if mutation == "cancel_after_read" {
					cancel()
					return nil
				}
				return errors.New("inspection-private-hook-error-canary")
			}})
			if delivered != 1 {
				t.Fatal("cancellation/error treatment was not delivered at the actual read boundary")
			}
			category := "storage_cancelled"
			if mutation == "hook_error" {
				category = "storage_interrupted"
			}
			assertArchiveInspectionError(t, result, err, category)
			if strings.Contains(err.Error(), "inspection-private-hook-error-canary") {
				t.Fatal("inspection error exposed private injected context")
			}
			assertArchiveTreeUnchanged(t, before, archiveTree(t, root))
		})
	}
}

func TestArchiveOperationInspectionAggregateMetadataBudget(t *testing.T) {
	root := archivePrivateRoot(t)
	store, err := NewArchiveStore(root)
	if err != nil {
		t.Fatal(err)
	}
	aggregate := previewFixture()
	aggregate.Artifact.Conversations = []Conversation{}
	aggregate.Artifact.Rules = []Rule{}
	aggregate.Selection.Mappings = nil
	aggregate.Sources = nil
	operations := make([]string, 0, 8)
	for index := 0; index < 8; index++ {
		input := previewFixture()
		input.Artifact.Rules = []Rule{}
		conversation := &input.Artifact.Conversations[0]
		conversation.ID = fmt.Sprintf("inspection-chat-%02d", index)
		conversation.Source.OriginalID = fmt.Sprintf("inspection-original-%02d", index)
		conversation.Source.Path = fmt.Sprintf("exports/inspection-chat-%02d.md", index)
		input.Selection.Mappings = []ProjectMapping{{ItemID: conversation.ID, ProjectID: "selected-project"}}
		input.Sources = input.Sources[:1]
		input.Sources[0].Path = conversation.Source.Path
		input, plan := archiveObservedPlan(t, store, input)
		archiveInspectionApply(t, store, input, plan)
		operations = append(operations, plan.Digest())
		aggregate.Artifact.Conversations = append(aggregate.Artifact.Conversations, input.Artifact.Conversations[0])
		aggregate.Selection.Mappings = append(aggregate.Selection.Mappings, input.Selection.Mappings[0])
		aggregate.Sources = append(aggregate.Sources, input.Sources[0])
	}
	aggregate, selected := archiveObservedPlan(t, store, aggregate)
	archiveInspectionApply(t, store, aggregate, selected)
	assertHealthy := func() {
		t.Helper()
		result := archiveInspectionRead(t, root, store, selected.Digest())
		if result.OperationID != selected.Digest() || !result.CompletionRecorded || len(result.Items) != len(operations) {
			t.Fatal("combined genuine no-op did not retain all prior creating operations")
		}
		for index, item := range result.Items {
			if item.Index != index || item.ArchiveID != selected.Entries()[index].ArchiveID || item.Disposition != "already_present" || item.State != "owned_matching" || item.OwnershipOperationID != operations[index] {
				t.Fatal("combined no-op lost validated prior-operation provenance")
			}
		}
	}
	assertHealthy()
	pad := func(operation string) {
		t.Helper()
		path := filepath.Join(root, operationName(operation), "intent.json")
		data, err := os.ReadFile(path)
		if err != nil || len(data) >= archiveJournalLimit {
			t.Fatal("actual creating intent cannot calibrate legal physical whitespace cost")
		}
		padded := append(append([]byte(nil), data...), bytes.Repeat([]byte{' '}, archiveJournalLimit-len(data))...)
		var intent archiveIntent
		if err := decodeStorage(padded, &intent); err != nil || intent.OperationID != operation {
			t.Fatal("padding changed the actual creating intent's strict schema or identity")
		}
		archiveWriteFixture(t, path, padded)
		info, err := os.Lstat(path)
		if err != nil || info.Size() != archiveJournalLimit {
			t.Fatal("512 KiB creating-intent treatment did not reach the actual filesystem")
		}
	}
	for _, operation := range operations[:7] {
		pad(operation)
	}
	// Seven validator+corroboration pairs cost 7 MiB. Selected intent,
	// completion, proofs and the eighth small prior intent still fit.
	assertHealthy()
	pad(operations[7])
	t.Log("delivery: eight genuine creating intents are each strict valid 512 KiB; required validator/corroboration reads plus selected metadata exceed 8 MiB, while seven padded intents already passed")
	before := archiveTree(t, root)
	result, err := store.InspectOperation(context.Background(), selected.Digest())
	assertArchiveInspectionError(t, result, err, "storage_bytes")
	assertArchiveTreeUnchanged(t, before, archiveTree(t, root))
}

func TestArchiveOperationInspectionPayloadBudgetsAndAliases(t *testing.T) {
	for _, scenario := range []string{"one_target_with_alias", "two_unique_targets"} {
		t.Run(scenario, func(t *testing.T) {
			root, store, input, plan := archiveInspectionFixture(t)
			if scenario == "one_target_with_alias" {
				input.Artifact.Rules = []Rule{}
				input.Selection.Mappings = input.Selection.Mappings[:1]
				input.Sources = input.Sources[:1]
				alias := clone(t, input.Artifact).Conversations[0]
				alias.ID = "inspection-byte-budget-alias"
				input.Artifact.Conversations = append(input.Artifact.Conversations, alias)
				input.Selection.Mappings = append(input.Selection.Mappings, ProjectMapping{ItemID: alias.ID, ProjectID: "selected-project"})
				input, plan = archiveObservedPlan(t, store, input)
				if plan.Entries()[0].Destination != plan.Entries()[1].Destination || plan.Entries()[1].Disposition != "duplicate" {
					t.Fatal("byte-budget alias did not select one actual private target")
				}
			}
			archiveInspectionApply(t, store, input, plan)
			entries := plan.Entries()
			first := filepath.Join(root, entries[0].Destination)
			limit := MaxTotalBytes
			if scenario == "two_unique_targets" {
				limit /= 2
				archiveWriteFixture(t, filepath.Join(root, entries[1].Destination), bytes.Repeat([]byte{'y'}, limit))
			}
			archiveWriteFixture(t, first, bytes.Repeat([]byte{'x'}, limit))
			result := archiveInspectionRead(t, root, store, plan.Digest())
			assertArchiveInspectionItems(t, result, plan, true, "", "unverified_present", "unverified_present")
			path := first
			if scenario == "two_unique_targets" {
				path = filepath.Join(root, entries[1].Destination)
			}
			archiveWriteFixture(t, path, bytes.Repeat([]byte{'z'}, limit+1))
			before := archiveTree(t, root)
			result, err := store.InspectOperation(context.Background(), plan.Digest())
			assertArchiveInspectionError(t, result, err, "storage_bytes")
			assertArchiveTreeUnchanged(t, before, archiveTree(t, root))
			t.Log("delivery: exact unique 8 MiB payload budget passed both stable observations without duplicate charging; one additional actual byte refused with zero result")
		})
	}
}

func TestArchiveOperationInspectionItemCountBounds(t *testing.T) {
	root, store, input, plan := archiveInspectionFixture(t)
	archiveInspectionApply(t, store, input, plan)
	intentPath := filepath.Join(root, operationName(plan.Digest()), "intent.json")
	data, err := os.ReadFile(intentPath)
	if err != nil {
		t.Fatal(err)
	}
	var intent archiveIntent
	if err := decodeStorage(data, &intent); err != nil {
		t.Fatal(err)
	}
	complete := filepath.Join(root, operationName(plan.Digest()), "complete.json")
	if err := os.Rename(complete, complete+".preserved"); err != nil {
		t.Fatal(err)
	}
	for len(intent.Items) < MaxEntries {
		alias := intent.Items[0]
		alias.Index, alias.Disposition = len(intent.Items), "duplicate"
		intent.Items = append(intent.Items, alias)
	}
	write := func() {
		t.Helper()
		data, err := json.Marshal(intent)
		if err != nil {
			t.Fatal(err)
		}
		archiveWriteFixture(t, intentPath, data)
	}
	write()
	result := archiveInspectionRead(t, root, store, plan.Digest())
	if len(result.Items) != MaxEntries || result.CompletionRecorded {
		t.Fatal("strict valid exact-count intent was not observed without inventing historical completion")
	}
	for index, item := range result.Items {
		if item.Index != index || item.State != "owned_matching" || item.OwnershipOperationID != plan.Digest() {
			t.Fatal("exact-count duplicate declaration lost its genuinely committed target proof")
		}
	}
	alias := intent.Items[0]
	alias.Index, alias.Disposition = len(intent.Items), "duplicate"
	intent.Items = append(intent.Items, alias)
	write()
	before := archiveTree(t, root)
	result, err = store.InspectOperation(context.Background(), plan.Digest())
	assertArchiveInspectionError(t, result, err, "storage_journal")
	assertArchiveTreeUnchanged(t, before, archiveTree(t, root))
	t.Log("delivery: selected intent with 256 bounded duplicate declarations passed; 257th declaration refused before exposing any operation rows")
}

// This is a component control of real bounded reads, not a claim that the
// arbitrary fixture files are valid intent/proof formats. The absence tail
// delivers zero bytes even when the selected byte budget has been used exactly.
func TestArchiveOperationInspectionExactBudgetAbsentTail(t *testing.T) {
	for _, kind := range []string{"payload", "metadata"} {
		t.Run(kind, func(t *testing.T) {
			root := archivePrivateRoot(t)
			filesystem, err := openPrivateArchiveFS(root)
			if err != nil {
				t.Fatal(err)
			}
			defer filesystem.close()
			metadata := kind == "metadata"
			limit, count := MaxTotalBytes, 1
			if metadata {
				limit, count = archiveJournalLimit, MaxTotalBytes/archiveJournalLimit
			}
			for index := 0; index < count; index++ {
				archiveWriteFixture(t, filepath.Join(root, fmt.Sprintf("component-%02d.json", index)), bytes.Repeat([]byte{' '}, limit))
			}
			outside := archivePrivateRoot(t)
			foreign := filepath.Join(outside, "foreign-empty-object")
			archiveWriteFixture(t, foreign, nil)
			archiveWriteFixture(t, filepath.Join(root, "safe-empty-tail"), nil)
			archiveWriteFixture(t, filepath.Join(root, "one-byte-tail"), []byte{'x'})
			archiveWriteFixture(t, filepath.Join(root, "permissive-empty-tail"), nil)
			if err := os.Chmod(filepath.Join(root, "permissive-empty-tail"), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := syscall.Mkfifo(filepath.Join(root, "fifo-tail"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(foreign, filepath.Join(root, "symlink-tail")); err != nil {
				t.Fatal(err)
			}
			if err := os.Link(foreign, filepath.Join(root, "hardlink-tail")); err != nil {
				t.Fatal(err)
			}
			pass := &archiveInspectionPass{ctx: context.Background(), fs: filesystem, payloadRemaining: MaxTotalBytes,
				metadataRemaining: MaxTotalBytes, files: make(map[string]archiveInspectionFile)}
			before, external := archiveTree(t, root), archiveTree(t, outside)
			var first archiveInspectionFile
			for index := 0; index < count; index++ {
				file, err := pass.read(fmt.Sprintf("component-%02d.json", index), limit, metadata)
				if err != nil || !file.observation.Present {
					t.Fatal("actual exact-budget component input was not delivered")
				}
				if index == 0 {
					first = file
				}
			}
			remaining := func(pass *archiveInspectionPass) int {
				if metadata {
					return pass.metadataRemaining
				}
				return pass.payloadRemaining
			}
			if remaining(pass) != 0 {
				t.Fatal("actual component reads did not consume exactly the selected byte budget")
			}
			cached, err := pass.read("component-00.json", limit, metadata)
			if err != nil || cached.observation != first.observation || remaining(pass) != 0 {
				t.Fatal("an already observed target was charged again at the exhausted budget")
			}
			t.Logf("delivery: %s component consumed exact 8 MiB through actual filesystem reads; cached hit preserved zero remaining bytes; next selected file is physically absent", kind)
			absent, err := pass.read("missing-selected-tail", limit, metadata)
			if err != nil || absent.observation.Present || remaining(pass) != 0 {
				t.Fatalf("exactly exhausted %s budget refused an actually absent selected tail", kind)
			}
			for _, tail := range []struct {
				name, category string
			}{
				{"safe-empty-tail", ""}, {"one-byte-tail", "storage_bytes"},
				{"permissive-empty-tail", "storage_mode"}, {"fifo-tail", "storage_type"},
				{"symlink-tail", "storage_type"}, {"hardlink-tail", "storage_ownership"},
			} {
				t.Run(tail.name, func(t *testing.T) {
					clone := *pass
					clone.files = make(map[string]archiveInspectionFile, len(pass.files))
					for name, file := range pass.files {
						clone.files[name] = file
					}
					file, err := clone.read(tail.name, limit, metadata)
					if tail.category == "" {
						if err != nil || !file.observation.Present || remaining(&clone) != 0 {
							t.Fatal("zero-byte ordinary private file did not preserve the exhausted budget")
						}
					} else {
						assertArchiveRefusal(t, err, tail.category)
					}
				})
			}
			assertArchiveTreeUnchanged(t, before, archiveTree(t, root))
			assertArchiveTreeUnchanged(t, external, archiveTree(t, outside))
		})
	}
}
