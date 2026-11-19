package collabsync

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	basestore "github.com/CommandemAI/commandem/internal/store"
)

var capabilityBindingCreateTime = time.Date(2026, 10, 5, 12, 0, 0, 0, time.UTC)

func capabilityBindingCreateFixture() CapabilityBinding {
	return CapabilityBinding{
		ID: "setup-main", Capability: "planning", Provider: "fixture",
		Account: "fixture-account", Profile: "fixture-profile", LocalProject: "fixture-project",
		RemoteContainer: "fixture-container", Direction: "push", Authority: "local_primary",
		PushEnabled: true, PullEnabled: false, MappingVersion: "fixture-map-v1", CapabilityRevision: "fixture-caps-v1",
		Credential: CredentialReference{Profile: "fixture-profile"}, Contract: json.RawMessage(`{"id":"setup-main","private":true}`),
	}
}

func capabilityBindingCreateStore(t *testing.T) *OperationsStore {
	t.Helper()
	return NewOperationsStore(filepath.Join(t.TempDir(), "support", "operations.json"), ClockFunc(func() time.Time { return capabilityBindingCreateTime }))
}

func capabilityBindingCreateRead(t *testing.T, store *OperationsStore) OperationsState {
	t.Helper()
	state, err := store.readCapabilityBindingCreateState()
	if err != nil {
		t.Fatal(err)
	}
	return state
}

type capabilityBindingCreateWitness struct {
	Bytes []byte
	Mode  fs.FileMode
	Time  time.Time
}

func capabilityBindingCreateFileWitness(t *testing.T, path string) capabilityBindingCreateWitness {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	var raw []byte
	if info.Mode().IsRegular() {
		raw, err = os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
	} else if info.Mode()&os.ModeSymlink != 0 {
		target, linkErr := os.Readlink(path)
		if linkErr != nil {
			t.Fatal(linkErr)
		}
		raw = []byte(target)
	}
	return capabilityBindingCreateWitness{Bytes: raw, Mode: info.Mode(), Time: info.ModTime()}
}

func capabilityBindingCreateTreeWitness(t *testing.T, root string) map[string]capabilityBindingCreateWitness {
	t.Helper()
	result := make(map[string]capabilityBindingCreateWitness)
	if err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		result[relative] = capabilityBindingCreateFileWitness(t, path)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return result
}

func TestCreateCapabilityBindingCreatesOnlyBindingAndCheckpoint(t *testing.T) {
	store := capabilityBindingCreateStore(t)
	binding := capabilityBindingCreateFixture()
	// A supplied proof must agree, but the store still computes its own digest.
	binding.ContractDigest = rawDigest(binding.Contract)
	created, err := store.CreateCapabilityBinding(binding)
	if err != nil || !created {
		t.Fatalf("create: created=%v err=%v", created, err)
	}
	state := capabilityBindingCreateRead(t, store)
	if state.SchemaVersion != OperationsStoreSchemaVersion || len(state.CapabilityBindings) != 1 || len(state.Checkpoints) != 1 {
		t.Fatalf("unexpected created state: %+v", state)
	}
	want := cloneCapabilityBinding(binding)
	want.ContractDigest = rawDigest(want.Contract)
	want.CreatedAt, want.UpdatedAt = capabilityBindingCreateTime, capabilityBindingCreateTime
	if canonicalJSON(state.CapabilityBindings[0]) != canonicalJSON(want) {
		t.Fatalf("stored binding differs: got=%+v want=%+v", state.CapabilityBindings[0], want)
	}
	wantState := emptyOperationsState()
	wantState.CapabilityBindings = []CapabilityBinding{want}
	wantState.Checkpoints = []BindingCheckpoint{{BindingID: capabilityCheckpointID(binding.Capability, binding.ID), UpdatedAt: capabilityBindingCreateTime}}
	canonicalizeOperationsState(&wantState)
	canonicalizeOperationsState(&state)
	if canonicalJSON(state) != canonicalJSON(wantState) {
		t.Fatalf("setup created work beyond the binding and checkpoint: %+v", state)
	}
	if got := capabilityBindingCreateFileWitness(t, store.path).Mode.Perm(); got != 0o600 {
		t.Fatalf("store mode=%o, want 600", got)
	}
	entries, err := os.ReadDir(filepath.Dir(store.path))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 || entries[0].Name() != "operations.json" || entries[1].Name() != "operations.json.lck" {
		t.Fatalf("unexpected support artifacts: %v", entries)
	}
}

func TestCreateCapabilityBindingRefusesInvalidInputBeforeLock(t *testing.T) {
	controls := []struct {
		name   string
		mutate func(*CapabilityBinding)
	}{
		{"missing capability", func(b *CapabilityBinding) { b.Capability = "" }},
		{"missing id", func(b *CapabilityBinding) { b.ID = "" }},
		{"missing provider", func(b *CapabilityBinding) { b.Provider = "" }},
		{"invalid UTF-8 account", func(b *CapabilityBinding) { b.Account = "\xff" }},
		{"invalid UTF-8 id", func(b *CapabilityBinding) { b.ID = "\xff" }},
		{"invalid UTF-8 capability", func(b *CapabilityBinding) { b.Capability = "\xff" }},
		{"invalid UTF-8 provider", func(b *CapabilityBinding) { b.Provider = "\xff" }},
		{"invalid UTF-8 Profile", func(b *CapabilityBinding) { b.Profile, b.Credential.Profile = "\xff", "\xff" }},
		{"invalid UTF-8 project", func(b *CapabilityBinding) { b.LocalProject = "\xff" }},
		{"invalid UTF-8 container", func(b *CapabilityBinding) { b.RemoteContainer = "\xff" }},
		{"invalid UTF-8 direction", func(b *CapabilityBinding) { b.Direction = "\xff" }},
		{"invalid UTF-8 authority", func(b *CapabilityBinding) { b.Authority = "\xff" }},
		{"invalid UTF-8 mapping", func(b *CapabilityBinding) { b.MappingVersion = "\xff" }},
		{"invalid UTF-8 evidence", func(b *CapabilityBinding) { b.CapabilityRevision = "\xff" }},
		{"invalid UTF-8 credential Profile", func(b *CapabilityBinding) { b.Credential.Profile = "\xff" }},
		{"invalid UTF-8 credential reference", func(b *CapabilityBinding) { b.Credential.Reference = "\xff" }},
		{"invalid UTF-8 digest", func(b *CapabilityBinding) { b.ContractDigest = "\xff" }},
		{"mismatched credential Profile", func(b *CapabilityBinding) { b.Credential.Profile = "other" }},
		{"literal credential", func(b *CapabilityBinding) { b.Credential.Reference = "secret=value" }},
		{"invalid contract", func(b *CapabilityBinding) { b.Contract = json.RawMessage(`{`) }},
		{"invalid UTF-8 contract", func(b *CapabilityBinding) { b.Contract = json.RawMessage("{\"body\":\"\xff\"}") }},
		{"undigestible contract", func(b *CapabilityBinding) { b.Contract = json.RawMessage(`{"number":1e1000}`) }},
		{"fabricated digest", func(b *CapabilityBinding) { b.ContractDigest = "caller-fabricated" }},
		{"disabled directions", func(b *CapabilityBinding) { b.PushEnabled, b.PullEnabled = false, false }},
		{"fabricated creation time", func(b *CapabilityBinding) { b.CreatedAt = capabilityBindingCreateTime }},
		{"fabricated update time", func(b *CapabilityBinding) { b.UpdatedAt = capabilityBindingCreateTime }},
	}
	for _, control := range controls {
		t.Run(control.name, func(t *testing.T) {
			store := capabilityBindingCreateStore(t)
			root := filepath.Dir(filepath.Dir(store.path))
			before := capabilityBindingCreateTreeWitness(t, root)
			binding := capabilityBindingCreateFixture()
			control.mutate(&binding)
			created, err := store.CreateCapabilityBinding(binding)
			if err == nil || created {
				t.Fatalf("invalid input accepted: created=%v err=%v", created, err)
			}
			if strings.Contains(err.Error(), "secret=value") {
				t.Fatalf("credential value exposed in refusal: %v", err)
			}
			if after := capabilityBindingCreateTreeWitness(t, root); !reflect.DeepEqual(after, before) {
				t.Fatalf("pre-lock refusal changed filesystem: before=%+v after=%+v", before, after)
			}
		})
	}
	var nilStore *OperationsStore
	if created, err := nilStore.CreateCapabilityBinding(capabilityBindingCreateFixture()); err == nil || created {
		t.Fatalf("nil store accepted: created=%v err=%v", created, err)
	}
	if created, err := NewOperationsStore(" \t", nil).CreateCapabilityBinding(capabilityBindingCreateFixture()); err == nil || created {
		t.Fatalf("blank path accepted: created=%v err=%v", created, err)
	}
}

func TestCreateCapabilityBindingRefusesStateWithoutQuarantineOrMigration(t *testing.T) {
	controls := []struct {
		name string
		raw  []byte
	}{
		{"invalid JSON", []byte(`{"schema_version":`)},
		{"invalid graph", []byte(fmt.Sprintf(`{"schema_version":%d,"checkpoints":[{"binding_id":"unknown"}]}`, OperationsStoreSchemaVersion))},
		{"future", []byte(fmt.Sprintf(`{"schema_version":%d,"future_content":{"retain":true}}`, OperationsStoreSchemaVersion+1))},
		{"unknown current field", []byte(fmt.Sprintf(`{"schema_version":%d,"unknown_evidence":{"retain":true}}`, OperationsStoreSchemaVersion))},
		{"second JSON document", []byte(fmt.Sprintf(`{"schema_version":%d} {"retain":true}`, OperationsStoreSchemaVersion))},
	}
	for version := 0; version < OperationsStoreSchemaVersion; version++ {
		controls = append(controls, struct {
			name string
			raw  []byte
		}{fmt.Sprintf("schema %d", version), []byte(fmt.Sprintf(`{"schema_version":%d}`, version))})
	}
	for _, control := range controls {
		t.Run(control.name, func(t *testing.T) {
			root := t.TempDir()
			store := NewOperationsStore(filepath.Join(root, "operations.json"), ClockFunc(func() time.Time { return capabilityBindingCreateTime }))
			if err := os.WriteFile(store.path, control.raw, 0o640); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(store.path, capabilityBindingCreateTime, capabilityBindingCreateTime); err != nil {
				t.Fatal(err)
			}
			before := capabilityBindingCreateTreeWitness(t, root)
			created, err := store.CreateCapabilityBinding(capabilityBindingCreateFixture())
			if err == nil || created {
				t.Fatalf("invalid state accepted: created=%v err=%v", created, err)
			}
			if after := capabilityBindingCreateTreeWitness(t, root); !reflect.DeepEqual(after, before) {
				t.Fatalf("refusal quarantined, migrated, replaced or locked state: before=%+v after=%+v", before, after)
			}
		})
	}
}

func TestCreateCapabilityBindingExactReplayIsByteStableAndSkipsClock(t *testing.T) {
	store := capabilityBindingCreateStore(t)
	binding := capabilityBindingCreateFixture()
	if created, err := store.CreateCapabilityBinding(binding); err != nil || !created {
		t.Fatalf("create: created=%v err=%v", created, err)
	}
	// Make the witness sensitive to a pointless atomic rewrite, even if the
	// canonical bytes would be identical. Replay also keeps live cursor state.
	state := capabilityBindingCreateRead(t, store)
	state.Checkpoints[0].PullCursor, state.Checkpoints[0].PushCursor = "pull-retained", "push-retained"
	state.Checkpoints[0].RateLimitedUntil = capabilityBindingCreateTime.Add(time.Hour)
	if err := store.writeUnlocked(state); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(store.path, 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(store.path, capabilityBindingCreateTime, capabilityBindingCreateTime); err != nil {
		t.Fatal(err)
	}
	before := capabilityBindingCreateTreeWitness(t, filepath.Dir(store.path))
	var calls atomic.Int64
	store.clock = ClockFunc(func() time.Time { calls.Add(1); return time.Time{} })
	binding.ContractDigest = rawDigest(binding.Contract)
	created, err := store.CreateCapabilityBinding(binding)
	if err != nil || created || calls.Load() != 0 {
		t.Fatalf("exact replay: created=%v clock calls=%d err=%v", created, calls.Load(), err)
	}
	if after := capabilityBindingCreateTreeWitness(t, filepath.Dir(store.path)); !reflect.DeepEqual(after, before) {
		t.Fatalf("replay changed bytes, metadata, cursor or support artifacts: before=%+v after=%+v", before, after)
	}
}

func TestCreateCapabilityBindingRefusesEveryOccupiedTupleDifference(t *testing.T) {
	controls := []struct {
		name   string
		mutate func(*CapabilityBinding)
	}{
		{"provider", func(b *CapabilityBinding) { b.Provider = "other" }},
		{"account", func(b *CapabilityBinding) { b.Account = "other" }},
		{"Profile", func(b *CapabilityBinding) { b.Profile, b.Credential.Profile = "other", "other" }},
		{"project", func(b *CapabilityBinding) { b.LocalProject = "other" }},
		{"container", func(b *CapabilityBinding) { b.RemoteContainer = "other" }},
		{"direction", func(b *CapabilityBinding) { b.Direction = "bidirectional" }},
		{"authority", func(b *CapabilityBinding) { b.Authority = "bidirectional" }},
		{"push policy", func(b *CapabilityBinding) { b.PushEnabled, b.PullEnabled = false, true }},
		{"pull policy", func(b *CapabilityBinding) { b.PullEnabled = true }},
		{"mapping", func(b *CapabilityBinding) { b.MappingVersion = "other" }},
		{"capability evidence", func(b *CapabilityBinding) { b.CapabilityRevision = "other" }},
		{"credential reference", func(b *CapabilityBinding) { b.Credential.Reference = "FIXTURE_KEY_REFERENCE" }},
		{"contract", func(b *CapabilityBinding) { b.Contract = json.RawMessage(`{"id":"setup-main","private":false}`) }},
	}
	for _, control := range controls {
		t.Run(control.name, func(t *testing.T) {
			store := capabilityBindingCreateStore(t)
			binding := capabilityBindingCreateFixture()
			if _, err := store.CreateCapabilityBinding(binding); err != nil {
				t.Fatal(err)
			}
			before := capabilityBindingCreateFileWitness(t, store.path)
			control.mutate(&binding)
			if err := validateCapabilityBinding(binding); err != nil {
				t.Fatalf("difference control must remain a valid binding: %v", err)
			}
			created, err := store.CreateCapabilityBinding(binding)
			if err == nil || created || !strings.Contains(err.Error(), "different state") {
				t.Fatalf("occupied tuple drift accepted: created=%v err=%v", created, err)
			}
			if after := capabilityBindingCreateFileWitness(t, store.path); !reflect.DeepEqual(after, before) {
				t.Fatalf("refused collision changed store: before=%+v after=%+v", before, after)
			}
		})
	}
}

func TestCreateCapabilityBindingClockRefusalPreservesStore(t *testing.T) {
	for _, missing := range []bool{false, true} {
		for _, nilClock := range []bool{false, true} {
			t.Run(fmt.Sprintf("missing=%v/nilClock=%v", missing, nilClock), func(t *testing.T) {
				store := capabilityBindingCreateStore(t)
				var before capabilityBindingCreateWitness
				if !missing {
					if err := os.MkdirAll(filepath.Dir(store.path), 0o755); err != nil {
						t.Fatal(err)
					}
					if err := store.writeUnlocked(emptyOperationsState()); err != nil {
						t.Fatal(err)
					}
					before = capabilityBindingCreateFileWitness(t, store.path)
				}
				if nilClock {
					store.clock = nil
				} else {
					store.clock = ClockFunc(func() time.Time { return time.Time{} })
				}
				created, err := store.CreateCapabilityBinding(capabilityBindingCreateFixture())
				if err == nil || created || !strings.Contains(err.Error(), "clock") {
					t.Fatalf("invalid clock accepted: created=%v err=%v", created, err)
				}
				if missing {
					if _, err := os.Stat(store.path); !os.IsNotExist(err) {
						t.Fatalf("clock refusal created store: %v", err)
					}
				} else if after := capabilityBindingCreateFileWitness(t, store.path); !reflect.DeepEqual(after, before) {
					t.Fatalf("clock refusal changed store: before=%+v after=%+v", before, after)
				}
				if _, err := os.Stat(store.path + ".lck"); err != nil {
					t.Fatalf("post-lock refusal must disclose ordinary lock artifact: %v", err)
				}
			})
		}
	}
}

func TestCreateCapabilityBindingLockFailureDoesNotWriteUnlocked(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("permission-based lock refusal requires an unprivileged test process")
	}
	store := capabilityBindingCreateStore(t)
	if err := os.MkdirAll(filepath.Dir(store.path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store.path+".lck", nil, 0o400); err != nil {
		t.Fatal(err)
	}
	if err := store.writeUnlocked(emptyOperationsState()); err != nil {
		t.Fatal(err)
	}
	before := capabilityBindingCreateTreeWitness(t, filepath.Dir(store.path))
	created, err := store.CreateCapabilityBinding(capabilityBindingCreateFixture())
	if err == nil || created || !strings.Contains(err.Error(), "open lock") {
		t.Fatalf("lock failure proceeded: created=%v err=%v", created, err)
	}
	if after := capabilityBindingCreateTreeWitness(t, filepath.Dir(store.path)); !reflect.DeepEqual(after, before) {
		t.Fatalf("lock failure changed state: before=%+v after=%+v", before, after)
	}
}

func TestCreateCapabilityBindingRefusesNonregularStateBeforeLock(t *testing.T) {
	for _, kind := range []string{"directory", "symlink", "FIFO"} {
		t.Run(kind, func(t *testing.T) {
			root := t.TempDir()
			store := NewOperationsStore(filepath.Join(root, "operations.json"), nil)
			switch kind {
			case "directory":
				if err := os.Mkdir(store.path, 0o755); err != nil {
					t.Fatal(err)
				}
			case "symlink":
				outside := filepath.Join(t.TempDir(), "outside.json")
				if err := os.WriteFile(outside, []byte(fmt.Sprintf(`{"schema_version":%d}`, OperationsStoreSchemaVersion)), 0o600); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(outside, store.path); err != nil {
					t.Fatal(err)
				}
				outsideBefore := capabilityBindingCreateFileWitness(t, outside)
				defer func() {
					if after := capabilityBindingCreateFileWitness(t, outside); !reflect.DeepEqual(after, outsideBefore) {
						t.Fatal("symlink refusal changed target")
					}
				}()
			case "FIFO":
				mkfifoForTest(t, store.path)
			}
			before := capabilityBindingCreateTreeWitness(t, root)
			created, err := store.CreateCapabilityBinding(capabilityBindingCreateFixture())
			if err == nil || created || !strings.Contains(err.Error(), "regular file") {
				t.Fatalf("nonregular state accepted: created=%v err=%v", created, err)
			}
			if after := capabilityBindingCreateTreeWitness(t, root); !reflect.DeepEqual(after, before) {
				t.Fatalf("nonregular refusal changed state: before=%+v after=%+v", before, after)
			}
		})
	}
}

func TestCreateCapabilityBindingRefusesArtifactSymlinksBeforeWrites(t *testing.T) {
	for _, suffix := range []string{".lck", ".tmp"} {
		t.Run(suffix, func(t *testing.T) {
			root := t.TempDir()
			store := NewOperationsStore(filepath.Join(root, "support", "operations.json"), ClockFunc(func() time.Time { return capabilityBindingCreateTime }))
			if err := os.MkdirAll(filepath.Dir(store.path), 0o755); err != nil {
				t.Fatal(err)
			}
			outside := filepath.Join(root, "outside.json")
			if suffix == ".tmp" {
				if err := os.WriteFile(outside, []byte("unrelated fixture must remain byte exact"), 0o640); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Symlink(outside, store.path+suffix); err != nil {
				t.Fatal(err)
			}
			before := capabilityBindingCreateTreeWitness(t, root)
			created, err := store.CreateCapabilityBinding(capabilityBindingCreateFixture())
			if err == nil || created {
				t.Errorf("artifact symlink accepted: created=%v err=%v", created, err)
			}
			if after := capabilityBindingCreateTreeWitness(t, root); !reflect.DeepEqual(after, before) {
				t.Error("artifact symlink created, replaced or truncated unrelated fixture state")
			}
		})
	}
}

func TestCreateCapabilityBindingRefusesExistingTemporaryFile(t *testing.T) {
	for _, kind := range []string{"regular", "hardlink", "FIFO", "directory"} {
		t.Run(kind, func(t *testing.T) {
			root := t.TempDir()
			store := NewOperationsStore(filepath.Join(root, "support", "operations.json"), ClockFunc(func() time.Time { return capabilityBindingCreateTime }))
			if err := os.MkdirAll(filepath.Dir(store.path), 0o755); err != nil {
				t.Fatal(err)
			}
			// Regular transient .tmp files are checked only after acquiring the
			// lock. Preseed its ordinary artifact so the byte witness also proves
			// there are no effects beyond that explicitly allowed lock creation.
			if err := os.WriteFile(store.path+".lck", nil, 0o644); err != nil {
				t.Fatal(err)
			}
			outside := filepath.Join(root, "outside.json")
			if err := os.WriteFile(outside, []byte("unrelated fixture must remain byte exact"), 0o640); err != nil {
				t.Fatal(err)
			}
			switch kind {
			case "regular":
				if err := os.WriteFile(store.path+".tmp", []byte("existing fixture temporary state"), 0o600); err != nil {
					t.Fatal(err)
				}
			case "hardlink":
				if err := os.Link(outside, store.path+".tmp"); err != nil {
					t.Fatal(err)
				}
			case "FIFO":
				mkfifoForTest(t, store.path+".tmp")
			case "directory":
				if err := os.Mkdir(store.path+".tmp", 0o755); err != nil {
					t.Fatal(err)
				}
			}
			before := capabilityBindingCreateTreeWitness(t, root)
			created, err := store.CreateCapabilityBinding(capabilityBindingCreateFixture())
			if err == nil || created {
				t.Errorf("preexisting temporary file accepted: created=%v err=%v", created, err)
			}
			if after := capabilityBindingCreateTreeWitness(t, root); !reflect.DeepEqual(after, before) {
				t.Error("preexisting temporary file was overwritten, or unrelated fixture bytes changed")
			}
		})
	}
}

func TestCreateCapabilityBindingRefusesInvalidUTF8StateBeforeLock(t *testing.T) {
	root := t.TempDir()
	store := NewOperationsStore(filepath.Join(root, "operations.json"), ClockFunc(func() time.Time { return capabilityBindingCreateTime }))
	// encoding/json accepts invalid raw UTF-8 by replacing it. The otherwise
	// valid checkpoint graph makes this a data-preservation test, not a syntax
	// or unrelated state-validation rejection.
	raw := []byte(fmt.Sprintf("{\"schema_version\":%d,\"checkpoints\":[{\"binding_id\":\"capability:fixture:\xff\",\"updated_at\":\"2026-10-05T12:00:00Z\"}]}", OperationsStoreSchemaVersion))
	var acceptedByJSON OperationsState
	if err := json.Unmarshal(raw, &acceptedByJSON); err != nil {
		t.Fatalf("UTF-8 control must be accepted by the unguarded decoder: %v", err)
	}
	if err := ValidateOperationsState(acceptedByJSON); err != nil {
		t.Fatalf("UTF-8 control must otherwise satisfy state validation: %v", err)
	}
	if err := os.WriteFile(store.path, raw, 0o640); err != nil {
		t.Fatal(err)
	}
	before := capabilityBindingCreateTreeWitness(t, root)
	created, err := store.CreateCapabilityBinding(capabilityBindingCreateFixture())
	if err == nil || created {
		t.Errorf("lossy raw UTF-8 state accepted: created=%v err=%v", created, err)
	}
	if after := capabilityBindingCreateTreeWitness(t, root); !reflect.DeepEqual(after, before) {
		t.Error("invalid UTF-8 state was rewritten or locked")
	}
}

func TestCreateCapabilityBindingConcurrentIdenticalAndConflictingRequests(t *testing.T) {
	for _, conflicts := range []bool{false, true} {
		t.Run(fmt.Sprintf("conflicts=%v", conflicts), func(t *testing.T) {
			store := capabilityBindingCreateStore(t)
			const attempts = 12
			start := make(chan struct{})
			type outcome struct {
				created bool
				err     error
			}
			outcomes := make(chan outcome, attempts)
			var wait sync.WaitGroup
			for i := 0; i < attempts; i++ {
				wait.Add(1)
				go func(i int) {
					defer wait.Done()
					binding := capabilityBindingCreateFixture()
					if conflicts && i%2 == 1 {
						binding.Account = "other-account"
					}
					peerStore := NewOperationsStore(store.path, ClockFunc(func() time.Time { return capabilityBindingCreateTime }))
					<-start
					created, err := peerStore.CreateCapabilityBinding(binding)
					outcomes <- outcome{created: created, err: err}
				}(i)
			}
			close(start)
			wait.Wait()
			close(outcomes)
			createdCount, reusedCount, refusedCount := 0, 0, 0
			for outcome := range outcomes {
				if outcome.err != nil {
					if outcome.created || !strings.Contains(outcome.err.Error(), "different state") {
						t.Fatalf("unexpected concurrent refusal: %+v", outcome)
					}
					refusedCount++
				} else if outcome.created {
					createdCount++
				} else {
					reusedCount++
				}
			}
			wantRefused := 0
			if conflicts {
				wantRefused = attempts / 2
			}
			if createdCount != 1 || refusedCount != wantRefused || reusedCount != attempts-1-wantRefused {
				t.Fatalf("concurrent outcomes: created=%d reused=%d refused=%d", createdCount, reusedCount, refusedCount)
			}
			state := capabilityBindingCreateRead(t, store)
			if len(state.CapabilityBindings) != 1 || len(state.Checkpoints) != 1 {
				t.Fatalf("concurrent creation duplicated or retargeted identity: %+v", state)
			}
		})
	}
}

func TestCreateCapabilityBindingConcurrentDistinctRequestsDoNotLoseState(t *testing.T) {
	store := capabilityBindingCreateStore(t)
	const attempts = 16
	start := make(chan struct{})
	type outcome struct {
		created bool
		err     error
	}
	outcomes := make(chan outcome, attempts)
	var wait sync.WaitGroup
	for i := 0; i < attempts; i++ {
		wait.Add(1)
		go func(i int) {
			defer wait.Done()
			binding := capabilityBindingCreateFixture()
			binding.ID = fmt.Sprintf("setup-%02d", i)
			peer := NewOperationsStore(store.path, ClockFunc(func() time.Time { return capabilityBindingCreateTime }))
			<-start
			created, err := peer.CreateCapabilityBinding(binding)
			outcomes <- outcome{created: created, err: err}
		}(i)
	}
	close(start)
	wait.Wait()
	close(outcomes)
	for result := range outcomes {
		if result.err != nil || !result.created {
			t.Fatalf("serialized distinct creation failed: created=%v err=%v", result.created, result.err)
		}
	}
	state := capabilityBindingCreateRead(t, store)
	if len(state.CapabilityBindings) != attempts || len(state.Checkpoints) != attempts {
		t.Fatalf("concurrent creation lost existing state: bindings=%d checkpoints=%d", len(state.CapabilityBindings), len(state.Checkpoints))
	}
}

func TestCreateCapabilityBindingDistinguishesTransientAndStaleTemporaryFiles(t *testing.T) {
	store := capabilityBindingCreateStore(t)
	release, err := basestore.Lock(store.path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { release() }()
	if err := os.WriteFile(store.path+".tmp", []byte("cooperating fixture writer transient"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Exercise the actual preflight predicate while the existing writer holds
	// the lock and its temporary file still exists. It must permit waiting.
	if err := store.checkCapabilityBindingCreateArtifacts(false); err != nil {
		t.Fatalf("preflight rejected a cooperating writer's transient regular file: %v", err)
	}
	if err := store.checkCapabilityBindingCreateArtifacts(true); err == nil {
		t.Fatal("the same leftover temporary file must be refused after exclusive lock ownership")
	}
	type outcome struct {
		created bool
		err     error
	}
	started := make(chan struct{})
	completed := make(chan outcome, 1)
	go func() {
		close(started)
		created, err := store.CreateCapabilityBinding(capabilityBindingCreateFixture())
		completed <- outcome{created: created, err: err}
	}()
	<-started
	select {
	case result := <-completed:
		t.Fatalf("create did not wait for the cooperating writer: created=%v err=%v", result.created, result.err)
	case <-time.After(20 * time.Millisecond):
	}
	// Finish the writer's lifecycle before releasing the lock. WriteAtomic now
	// uses private temporary names (274c32764), so it no longer consumes a
	// legacy fixed ".tmp"; the cooperating writer's rename is modelled directly.
	if err := os.Remove(store.path + ".tmp"); err != nil {
		t.Fatal(err)
	}
	if err := store.writeUnlocked(emptyOperationsState()); err != nil {
		t.Fatal(err)
	}
	release()
	release = func() {}
	select {
	case result := <-completed:
		if result.err != nil || !result.created {
			t.Fatalf("create after transient writer completed: created=%v err=%v", result.created, result.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("create remained blocked after writer released the lock")
	}
}

func TestCreateCapabilityBindingRechecksTemporaryArtifactImmediatelyBeforeWrite(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(root, "outside.json")
	if err := os.WriteFile(outside, []byte("unrelated fixture must remain byte exact"), 0o640); err != nil {
		t.Fatal(err)
	}
	var expected map[string]capabilityBindingCreateWitness
	store := NewOperationsStore(filepath.Join(root, "support", "operations.json"), nil)
	store.clock = ClockFunc(func() time.Time {
		// Deterministically deliver a stationary unsafe artifact after the
		// initial locked check. No hostile replacement guarantee is inferred.
		if err := os.Link(outside, store.path+".tmp"); err != nil {
			t.Fatal(err)
		}
		expected = capabilityBindingCreateTreeWitness(t, root)
		return capabilityBindingCreateTime
	})
	created, err := store.CreateCapabilityBinding(capabilityBindingCreateFixture())
	if err == nil || created || expected == nil {
		t.Fatalf("late artifact was not delivered and refused: created=%v err=%v", created, err)
	}
	if after := capabilityBindingCreateTreeWitness(t, root); !reflect.DeepEqual(after, expected) {
		t.Fatal("create overwrote fixture bytes after an unsafe artifact appeared under its lock")
	}
}

func TestCreateCapabilityBindingPreservesOperationalGraph(t *testing.T) {
	store, _, binding, review := newCapabilityFixture(t, true, true)
	saved, _, err := store.SaveCapabilityReview(review)
	if err != nil {
		t.Fatal(err)
	}
	op, _, err := store.ConsumeCapabilityReview(binding.Capability, saved.ID, saved.ApprovalDigest)
	if err != nil {
		t.Fatal(err)
	}
	claimed, found, err := store.ClaimCapabilityDue(binding.Capability, RetryPolicy{})
	if err != nil || !found || claimed.ID != op.ID {
		t.Fatalf("seed executing operation: found=%v err=%v", found, err)
	}
	if err := store.CompleteCapabilityPush(claimed.ID, claimed.LeaseID, CapabilityPushResult{RemoteID: "old-remote", RemoteRevision: "old-r1", NextCursor: "old-push-cursor"}); err != nil {
		t.Fatal(err)
	}
	// Leave another approval and operation pending; setup must not consume,
	// drain, reapprove or rewrite either the live work or terminal history.
	review.ApprovalDigest = "sha256:" + strings.Repeat("c", 64)
	pending, _, err := store.SaveCapabilityReview(review)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.ConsumeCapabilityReview(binding.Capability, pending.ID, pending.ApprovalDigest); err != nil {
		t.Fatal(err)
	}
	review.ApprovalDigest = "sha256:" + strings.Repeat("d", 64)
	if _, _, err := store.SaveCapabilityReview(review); err != nil {
		t.Fatal(err)
	}
	events, err := store.ApplyCapabilityPullPage(binding.Capability, binding.ID, CapabilityPullPage{
		Events:     []CapabilityRemoteEvent{{EventID: "old-event", RemoteID: "old-remote", RemoteRevision: "old-r2", Payload: json.RawMessage(`{"retain":"inbox"}`)}},
		NextCursor: "old-pull-cursor", Complete: true,
	})
	if err != nil || len(events) != 1 {
		t.Fatalf("seed inbox: events=%v err=%v", events, err)
	}
	if _, _, err := store.RecordCapabilityConflict(CapabilityConflict{Capability: binding.Capability, BindingID: binding.ID, InboxEventID: events[0].ID, ObjectID: "old-object", Field: "title", LocalRevision: "old-local", RemoteRevision: "old-remote"}); err != nil {
		t.Fatal(err)
	}
	capabilityBindingCreateSeedAuthorityHistory(t, store)
	before := capabilityBindingCreateRead(t, store)
	if len(before.Drafts) != 1 || len(before.Merges) != 1 || len(before.Conflicts) != 1 {
		t.Fatalf("authority preservation witness is not populated: %+v", before)
	}
	deletion := CapabilityDeletion{ObjectKind: "issue", ObjectID: "old-deleted", Revision: "old-r1"}
	before.CapabilityTombstones = []CapabilityTombstone{{ID: capabilityTombstoneID(binding.Capability, binding.ID, deletion), Capability: binding.Capability, BindingID: binding.ID, Deletion: deletion, State: TombstoneObserved, CreatedAt: capabilityBindingCreateTime}}
	if err := ValidateOperationsState(before); err != nil {
		t.Fatalf("seed must be a valid operational graph: %v", err)
	}
	if err := store.writeUnlocked(before); err != nil {
		t.Fatal(err)
	}
	canonicalizeOperationsState(&before)
	if created, err := store.CreateCapabilityBinding(capabilityBindingCreateFixture()); err != nil || !created {
		t.Fatalf("create alongside history: created=%v err=%v", created, err)
	}
	after := capabilityBindingCreateRead(t, store)
	newBinding, ok := capabilityBinding(after, "planning", "setup-main")
	if !ok {
		t.Fatal("new binding missing")
	}
	want := before
	want.CapabilityBindings = append(want.CapabilityBindings, newBinding)
	want.Checkpoints = append(want.Checkpoints, BindingCheckpoint{BindingID: capabilityCheckpointID(newBinding.Capability, newBinding.ID), UpdatedAt: newBinding.CreatedAt})
	canonicalizeOperationsState(&want)
	canonicalizeOperationsState(&after)
	if !reflect.DeepEqual(after, want) {
		gotJSON, _ := json.Marshal(after)
		wantJSON, _ := json.Marshal(want)
		t.Fatalf("setup changed unrelated operational evidence: got=%s want=%s", gotJSON, wantJSON)
	}
	// The store digest must change on genuine creation: this witness does not
	// merely assert that every operation is an unchanged no-op.
	beforeJSON, _ := json.Marshal(before)
	afterJSON, _ := json.Marshal(after)
	if bytes.Equal(beforeJSON, afterJSON) {
		t.Fatal("positive creation did not change operational state")
	}
}

// Seed independent, valid authority records using the existing package
// lifecycle. This is fixture preparation, not a setup action or live provider
// exchange. The create-only helper must leave all these collections untouched.
func capabilityBindingCreateSeedAuthorityHistory(t *testing.T, store *OperationsStore) {
	t.Helper()
	binding := testBinding(ArtifactComment)
	binding.ID, binding.Direction, binding.Authority = "fixture-native-history", DirectionBoth, AuthorityBidirectional
	binding.Mapping.Kinds[ArtifactNote] = KindMapping{RemoteKind: "page", Fields: map[Field]string{FieldTitle: "title", FieldBody: "body", FieldVisibility: "visibility"}}
	caps := testCapabilities()
	credential := CredentialReference{Profile: binding.Connection.Profile}
	if err := store.SaveBinding(binding, credential, caps.EvidenceRevision); err != nil {
		t.Fatal(err)
	}
	external := binding
	external.ID, external.Authority = "fixture-external-history", AuthorityExternalPrimary
	if err := store.SaveBinding(external, credential, caps.EvidenceRevision); err != nil {
		t.Fatal(err)
	}
	change := localCommentChange()
	source, err := change.Source()
	if err != nil {
		t.Fatal(err)
	}
	preview, err := PreviewProjection(source, external, caps, OperationCreate)
	if err != nil {
		t.Fatal(err)
	}
	state := capabilityBindingCreateRead(t, store)
	runtime, ok := runtimeBinding(state, external.ID)
	if !ok {
		t.Fatal("seeded external binding missing")
	}
	if _, err := store.saveExternalDraft(runtime, change, preview); err != nil {
		t.Fatal(err)
	}
	change.Comment.Provenance = Provenance{Origin: OriginProvider, Provider: binding.Connection.Provider, Account: binding.Connection.Account, RemoteID: "fixture-remote-comment"}
	source, err = change.Source()
	if err != nil {
		t.Fatal(err)
	}
	events, err := store.ApplyPullPage(binding.ID, PullPage{Changes: []RemoteChange{{EventID: "fixture-merge-event", RemoteID: "fixture-remote-comment", RemoteRevision: source.Revision, Source: source}}, NextCursor: "fixture-merge-cursor", Complete: true})
	if err != nil || len(events) != 1 {
		t.Fatalf("seed authority inbox: events=%v err=%v", events, err)
	}
	if _, err := store.recordMerge(stableID("merge", binding.ID+"\x00"+events[0].Change.EventID), events[0], ArtifactComment, source.ID, source.Revision); err != nil {
		t.Fatal(err)
	}
	remote := noteChange("fixture-note", "fixture-remote-r2", "fixture-r1", "fixture remote revision", Provenance{Origin: OriginProvider, Provider: binding.Connection.Provider, Account: binding.Connection.Account, RemoteID: "fixture-remote-note"})
	noteSource, err := remote.Source()
	if err != nil {
		t.Fatal(err)
	}
	events, err = store.ApplyPullPage(binding.ID, PullPage{Changes: []RemoteChange{{EventID: "fixture-conflict-event", RemoteID: "fixture-remote-note", RemoteRevision: noteSource.Revision, Source: noteSource}}, NextCursor: "fixture-conflict-cursor", Complete: true})
	if err != nil || len(events) != 1 {
		t.Fatalf("seed conflict inbox: events=%v err=%v", events, err)
	}
	state = capabilityBindingCreateRead(t, store)
	state.Conflicts = []NoteConflict{{
		ID:        stableID("conflict", binding.ID+"\x00"+noteSource.ID+"\x00fixture-local-r2\x00"+noteSource.Revision),
		BindingID: binding.ID, InboxEventID: events[0].ID, DocumentID: noteSource.ID,
		BaseRevision: "fixture-r1", LocalRevision: "fixture-local-r2", RemoteRevision: noteSource.Revision,
		RemoteChange: remote, State: ConflictPending, CreatedAt: capabilityBindingCreateTime,
	}}
	if err := ValidateOperationsState(state); err != nil {
		t.Fatalf("authority seed must be a valid current-schema graph: %v", err)
	}
	if err := store.writeUnlocked(state); err != nil {
		t.Fatal(err)
	}
}

func TestCreateCapabilityBindingKeepsCapabilityNamespacesDistinct(t *testing.T) {
	store := capabilityBindingCreateStore(t)
	binding := capabilityBindingCreateFixture()
	if created, err := store.CreateCapabilityBinding(binding); err != nil || !created {
		t.Fatalf("first create: created=%v err=%v", created, err)
	}
	binding.Capability = "other_capability"
	if created, err := store.CreateCapabilityBinding(binding); err != nil || !created {
		t.Fatalf("separate capability identity: created=%v err=%v", created, err)
	}
	state := capabilityBindingCreateRead(t, store)
	if len(state.CapabilityBindings) != 2 || len(state.Checkpoints) != 2 {
		t.Fatalf("separate namespace was reused or overwritten: %+v", state)
	}
}
