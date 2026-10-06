package collabsync

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

func bindingRemovalFixture(t *testing.T) (*OperationsStore, CapabilityBindingRemovalRequest) {
	t.Helper()
	store := BindingSetupStoreFixture(t)
	setup, err := PrepareLocalMarkdownBindingSetup(BindingSetupRequestFixture(t))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ApplyLocalMarkdownBindingSetup(store, setup, setup.Digest); err != nil {
		t.Fatal(err)
	}
	binding := capabilityBindingCreateRead(t, store).CapabilityBindings[0]
	return store, CapabilityBindingRemovalRequest{SchemaVersion: 1, BindingID: binding.ID, ContractDigest: binding.ContractDigest}
}

func bindingRemovalPlan(t *testing.T, store *OperationsStore, request CapabilityBindingRemovalRequest) CapabilityBindingRemovalPlan {
	t.Helper()
	plan, err := PrepareCapabilityBindingRemoval(store, request)
	if err != nil || !plan.Allowed {
		t.Fatalf("preview: err=%v plan=%+v", err, plan)
	}
	return plan
}

func bindingRemovalWrite(t *testing.T, store *OperationsStore, state OperationsState) {
	t.Helper()
	if err := ValidateOperationsState(state); err != nil {
		t.Fatalf("invalid control: %v", err)
	}
	if err := store.writeUnlocked(state); err != nil {
		t.Fatal(err)
	}
}

func TestBindingRemovalPreviewAndApplyPreserveOtherRecords(t *testing.T) {
	store, request := bindingRemovalFixture(t)
	other := capabilityBindingCreateFixture()
	if _, err := store.CreateCapabilityBinding(other); err != nil {
		t.Fatal(err)
	}
	capabilityBindingCreateSeedAuthorityHistory(t, store)
	state := capabilityBindingCreateRead(t, store)
	state.CapabilityReceipts = append(state.CapabilityReceipts, CapabilityReceipt{ID: "other-history", Capability: other.Capability, BindingID: other.ID, Status: "retained", At: capabilityBindingCreateTime})
	bindingRemovalWrite(t, store, state)
	before := capabilityBindingCreateTreeWitness(t, storeParent(store))
	plan := bindingRemovalPlan(t, store, request)
	repeat := bindingRemovalPlan(t, store, request)
	if !reflect.DeepEqual(plan, repeat) || !validProofDigest(plan.Digest) || !validProofDigest(plan.StateDigest) || plan.Binding == nil || plan.Checkpoint == nil || plan.Binding.ContractDigest != request.ContractDigest {
		t.Fatal("preview did not capture deterministic exact configuration")
	}
	if !reflect.DeepEqual(before, capabilityBindingCreateTreeWitness(t, storeParent(store))) {
		t.Fatal("preview changed filesystem")
	}
	result, err := ApplyCapabilityBindingRemoval(store, plan, plan.Digest)
	if err != nil || !result.Removed || result.BindingID != request.BindingID || result.ReviewDigest != plan.Digest {
		t.Fatalf("apply: result=%+v err=%v", result, err)
	}
	want := state
	want.CapabilityBindings = nil
	for _, binding := range state.CapabilityBindings {
		if binding.Capability != CollaborationCapability || binding.ID != request.BindingID {
			want.CapabilityBindings = append(want.CapabilityBindings, binding)
		}
	}
	want.Checkpoints = nil
	for _, checkpoint := range state.Checkpoints {
		if checkpoint.BindingID != capabilityCheckpointID(CollaborationCapability, request.BindingID) {
			want.Checkpoints = append(want.Checkpoints, checkpoint)
		}
	}
	if got := capabilityBindingCreateRead(t, store); canonicalJSON(got) != canonicalJSON(want) {
		t.Fatalf("changed unrelated records: got=%s want=%s", canonicalJSON(got), canonicalJSON(want))
	}
	after := BindingSetupReadStoreBytes(t, store)
	if _, err := ApplyCapabilityBindingRemoval(store, plan, plan.Digest); err == nil {
		t.Fatal("replay accepted")
	}
	if !bytes.Equal(after, BindingSetupReadStoreBytes(t, store)) {
		t.Fatal("replay changed state")
	}
}

func storeParent(store *OperationsStore) string { return filepath.Dir(store.Path()) }

func TestBindingRemovalRefusesStaleStateAndTamperedReview(t *testing.T) {
	for _, kind := range []string{"contract", "account", "credential", "checkpoint cursor", "checkpoint time", "history", "unrelated", "formatting"} {
		t.Run(kind, func(t *testing.T) {
			store, request := bindingRemovalFixture(t)
			plan := bindingRemovalPlan(t, store, request)
			state := capabilityBindingCreateRead(t, store)
			switch kind {
			case "contract", "account":
				var contract Binding
				if err := json.Unmarshal(state.CapabilityBindings[0].Contract, &contract); err != nil {
					t.Fatal(err)
				}
				if kind == "contract" {
					contract.RemoteContainer += "-changed"
					state.CapabilityBindings[0].RemoteContainer = contract.RemoteContainer
				} else {
					contract.Connection.Account += "-changed"
					state.CapabilityBindings[0].Account = contract.Connection.Account
				}
				state.CapabilityBindings[0].Contract, _ = json.Marshal(contract)
				state.CapabilityBindings[0].ContractDigest = rawDigest(state.CapabilityBindings[0].Contract)
			case "credential":
				state.CapabilityBindings[0].Credential.Reference = "DIFFERENT_TEST_REFERENCE"
			case "checkpoint cursor":
				state.Checkpoints[0].PullCursor = "seen"
			case "checkpoint time":
				state.Checkpoints[0].UpdatedAt = state.Checkpoints[0].UpdatedAt.Add(time.Second)
			case "history":
				state.CapabilityReceipts = append(state.CapabilityReceipts, CapabilityReceipt{ID: "retained-use", Capability: CollaborationCapability, BindingID: request.BindingID, Status: "terminal", At: capabilityBindingCreateTime})
			case "unrelated":
				other := capabilityBindingCreateFixture()
				if _, err := store.CreateCapabilityBinding(other); err != nil {
					t.Fatal(err)
				}
				state = capabilityBindingCreateRead(t, store)
			}
			bindingRemovalWrite(t, store, state)
			if kind == "formatting" {
				raw := append(BindingSetupReadStoreBytes(t, store), '\n')
				if err := os.WriteFile(store.Path(), raw, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			before := BindingSetupReadStoreBytes(t, store)
			if _, err := ApplyCapabilityBindingRemoval(store, plan, plan.Digest); err == nil {
				t.Fatal("stale review removed configuration")
			}
			if !bytes.Equal(before, BindingSetupReadStoreBytes(t, store)) {
				t.Fatal("stale refusal changed bytes")
			}
		})
	}
	for _, kind := range []string{"digest", "approved", "allowed", "binding", "checkpoint", "disclosure", "schema"} {
		t.Run("tamper "+kind, func(t *testing.T) {
			store, request := bindingRemovalFixture(t)
			plan := bindingRemovalPlan(t, store, request)
			approved := plan.Digest
			switch kind {
			case "digest":
				plan.Digest = "sha256:" + strings.Repeat("0", 64)
			case "approved":
				approved = "sha256:" + strings.Repeat("0", 64)
			case "allowed":
				plan.Allowed = false
			case "binding":
				plan.Binding.Account = "different"
			case "checkpoint":
				plan.Checkpoint.PushCursor = "different"
			case "disclosure":
				plan.Disclosures = nil
			case "schema":
				plan.SchemaVersion++
			}
			before := capabilityBindingCreateTreeWitness(t, storeParent(store))
			if _, err := ApplyCapabilityBindingRemoval(store, plan, approved); err == nil {
				t.Fatal("tampered review accepted")
			}
			if !reflect.DeepEqual(before, capabilityBindingCreateTreeWitness(t, storeParent(store))) {
				t.Fatal("tampered refusal changed tree")
			}
		})
	}
}

func TestBindingRemovalUsedCategoriesRefuse(t *testing.T) {
	for _, kind := range []string{"review", "queued operation", "terminal operation", "receipt", "tombstone", "cursor", "deadline", "timestamp"} {
		t.Run(kind, func(t *testing.T) {
			store, request := bindingRemovalFixture(t)
			state := capabilityBindingCreateRead(t, store)
			binding := state.CapabilityBindings[0]
			switch kind {
			case "review", "queued operation", "terminal operation":
				review := CapabilityReview{Capability: CollaborationCapability, BindingID: binding.ID, BindingDigest: binding.ContractDigest, CapabilityRevision: binding.CapabilityRevision, PreviewDigest: "sha256:" + strings.Repeat("a", 64), ApprovalDigest: "sha256:" + strings.Repeat("b", 64), Payload: json.RawMessage(`{"configuration_test":true}`)}
				saved, _, err := store.SaveCapabilityReview(review)
				if err != nil {
					t.Fatal(err)
				}
				if kind != "review" {
					if _, _, err := store.ConsumeCapabilityReview(CollaborationCapability, saved.ID, saved.ApprovalDigest); err != nil {
						t.Fatal(err)
					}
				}
				state = capabilityBindingCreateRead(t, store)
				if kind == "terminal operation" {
					state.CapabilityOutbox[0].State = DeliveryDone
				}
			case "receipt":
				state.CapabilityReceipts = append(state.CapabilityReceipts, CapabilityReceipt{ID: "receipt-only", Capability: CollaborationCapability, BindingID: binding.ID, Status: "terminal", At: capabilityBindingCreateTime})
			case "tombstone":
				deletion := CapabilityDeletion{ObjectKind: "note", ObjectID: "fixture-note", Revision: "revision"}
				state.CapabilityTombstones = append(state.CapabilityTombstones, CapabilityTombstone{ID: capabilityTombstoneID(CollaborationCapability, binding.ID, deletion), Capability: CollaborationCapability, BindingID: binding.ID, Deletion: deletion, State: TombstoneAcknowledged, CreatedAt: capabilityBindingCreateTime, AcknowledgedAt: capabilityBindingCreateTime})
			case "cursor":
				state.Checkpoints[0].PushCursor = "used"
			case "deadline":
				state.Checkpoints[0].RateLimitedUntil = capabilityBindingCreateTime.Add(-time.Hour)
			case "timestamp":
				state.Checkpoints[0].UpdatedAt = state.Checkpoints[0].UpdatedAt.Add(time.Second)
			}
			bindingRemovalWrite(t, store, state)
			before := BindingSetupReadStoreBytes(t, store)
			plan, err := PrepareCapabilityBindingRemoval(store, request)
			if err != nil || plan.Allowed || len(plan.Denials) == 0 {
				t.Fatalf("used control not denied: err=%v plan=%+v", err, plan)
			}
			if _, err := ApplyCapabilityBindingRemoval(store, plan, plan.Digest); err == nil {
				t.Fatal("denied review removed state")
			}
			if !bytes.Equal(before, BindingSetupReadStoreBytes(t, store)) {
				t.Fatal("used refusal changed bytes")
			}
		})
	}
}

func TestBindingRemovalInvalidSavedStateNeverReplaced(t *testing.T) {
	for _, kind := range []string{"corrupt", "future", "older", "unknown", "duplicate", "case alias", "missing checkpoint", "state symlink", "lock symlink", "temporary"} {
		t.Run(kind, func(t *testing.T) {
			store, request := bindingRemovalFixture(t)
			plan := bindingRemovalPlan(t, store, request)
			raw := BindingSetupReadStoreBytes(t, store)
			switch kind {
			case "corrupt":
				raw = []byte(`{"schema_version":`)
			case "future", "older", "missing checkpoint":
				state := capabilityBindingCreateRead(t, store)
				if kind == "future" {
					state.SchemaVersion++
				} else if kind == "older" {
					state.SchemaVersion--
				} else {
					state.Checkpoints = nil
				}
				raw, _ = json.Marshal(state)
			case "unknown":
				raw = bytes.Replace(raw, []byte(`"schema_version":`), []byte(`"unexpected":true,"schema_version":`), 1)
			case "duplicate":
				raw = bytes.Replace(raw, []byte(`"schema_version":`), []byte(`"schema_version":4,"schema_version":`), 1)
			case "case alias":
				raw = bytes.Replace(raw, []byte(`"schema_version":`), []byte(`"SCHEMA_VERSION":4,"schema_version":`), 1)
			case "state symlink", "lock symlink":
				target := store.Path()
				if kind == "lock symlink" {
					target += ".lck"
				}
				if err := os.Rename(target, target+".retained"); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(target+".retained", target); err != nil {
					t.Fatal(err)
				}
			case "temporary":
				if err := os.WriteFile(store.Path()+".tmp", []byte("foreign-temporary-canary"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if kind != "state symlink" && kind != "lock symlink" && kind != "temporary" {
				if err := os.WriteFile(store.Path(), raw, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			before := capabilityBindingCreateTreeWitness(t, storeParent(store))
			if _, err := PrepareCapabilityBindingRemoval(store, request); err == nil {
				t.Fatal("invalid state preview accepted")
			}
			if _, err := ApplyCapabilityBindingRemoval(store, plan, plan.Digest); err == nil {
				t.Fatal("invalid state apply accepted")
			}
			if !reflect.DeepEqual(before, capabilityBindingCreateTreeWitness(t, storeParent(store))) {
				t.Fatal("refusal replaced, quarantined or changed artifact")
			}
		})
	}
}

func TestBindingRemovalConcurrentApprovalHasOneWinner(t *testing.T) {
	store, request := bindingRemovalFixture(t)
	plan := bindingRemovalPlan(t, store, request)
	var wait sync.WaitGroup
	winners := make(chan bool, 8)
	for i := 0; i < 8; i++ {
		wait.Add(1)
		go func() {
			defer wait.Done()
			result, err := ApplyCapabilityBindingRemoval(NewOperationsStore(store.Path(), store.clock), plan, plan.Digest)
			winners <- err == nil && result.Removed
		}()
	}
	wait.Wait()
	close(winners)
	count := 0
	for won := range winners {
		if won {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("winners=%d want 1", count)
	}
	if state := capabilityBindingCreateRead(t, store); len(state.CapabilityBindings) != 0 || len(state.Checkpoints) != 0 {
		t.Fatal("concurrent apply retained configuration")
	}
}

func TestBindingRemovalRetainedAuthorityCategoriesRefuse(t *testing.T) {
	store, _ := bindingRemovalFixture(t)
	capabilityBindingCreateSeedAuthorityHistory(t, store)
	state := capabilityBindingCreateRead(t, store)
	for _, event := range state.CapabilityInbox {
		if event.BindingID != "fixture-native-history" {
			continue
		}
		conflict := CapabilityConflict{Capability: CollaborationCapability, BindingID: event.BindingID, InboxEventID: event.ID, ObjectID: "fixture-capability-object", LocalRevision: "local", RemoteRevision: "remote", State: "pending", CreatedAt: capabilityBindingCreateTime}
		conflict.ID = stableID("capability-conflict", conflict.Capability+"\x00"+conflict.BindingID+"\x00"+conflict.InboxEventID+"\x00"+conflict.ObjectID+"\x00"+conflict.Field+"\x00"+conflict.LocalRevision+"\x00"+conflict.RemoteRevision)
		state.CapabilityConflicts = append(state.CapabilityConflicts, conflict)
		break
	}
	bindingRemovalWrite(t, store, state)
	for _, id := range []string{"fixture-external-history", "fixture-native-history"} {
		binding, found := capabilityBinding(state, CollaborationCapability, id)
		if !found {
			t.Fatal("missing fixture history binding")
		}
		request := CapabilityBindingRemovalRequest{SchemaVersion: 1, BindingID: id, ContractDigest: binding.ContractDigest}
		before := BindingSetupReadStoreBytes(t, store)
		plan, err := PrepareCapabilityBindingRemoval(store, request)
		if err != nil || plan.Allowed {
			t.Fatalf("authority used control accepted: id=%s err=%v plan=%+v", id, err, plan)
		}
		denials := strings.Join(plan.Denials, "\n")
		expected := []string{"binding has retained drafts"}
		if id == "fixture-native-history" {
			expected = []string{"binding has retained inbound events", "binding has retained receipts", "binding has retained capability conflicts", "binding has retained merges", "binding has retained Note conflicts"}
		}
		for _, denial := range expected {
			if !strings.Contains(denials, denial) {
				t.Fatalf("missing retained category refusal %q: %v", denial, plan.Denials)
			}
		}
		raw, _ := json.Marshal(plan)
		if bytes.Contains(raw, []byte("fixture remote revision")) || bytes.Contains(raw, []byte("fixture-capability-object")) || bytes.Contains(raw, []byte("AUTHORITY_TEST_KEY")) {
			t.Fatal("preview leaked retained content/history/reference instead of category")
		}
		if _, err := ApplyCapabilityBindingRemoval(store, plan, plan.Digest); err == nil {
			t.Fatal("retained authority configuration removed")
		}
		if !bytes.Equal(before, BindingSetupReadStoreBytes(t, store)) {
			t.Fatal("authority refusal changed bytes")
		}
	}
}

func TestBindingRemovalMissingAndWrongContractAreReadOnlyDenials(t *testing.T) {
	store := BindingSetupStoreFixture(t)
	request := CapabilityBindingRemovalRequest{SchemaVersion: 1, BindingID: "missing-fixture", ContractDigest: "sha256:" + strings.Repeat("a", 64)}
	root := filepath.Dir(filepath.Dir(store.Path()))
	before := capabilityBindingCreateTreeWitness(t, root)
	plan, err := PrepareCapabilityBindingRemoval(store, request)
	if err != nil || plan.Allowed || plan.Binding != nil || plan.Checkpoint != nil {
		t.Fatalf("missing denial: err=%v plan=%+v", err, plan)
	}
	if _, err := ApplyCapabilityBindingRemoval(store, plan, plan.Digest); err == nil {
		t.Fatal("missing binding removed")
	}
	if !reflect.DeepEqual(before, capabilityBindingCreateTreeWitness(t, root)) {
		t.Fatal("missing preview/apply created parent or lock")
	}
	store, request = bindingRemovalFixture(t)
	request.ContractDigest = "sha256:" + strings.Repeat("a", 64)
	before = capabilityBindingCreateTreeWitness(t, storeParent(store))
	plan, err = PrepareCapabilityBindingRemoval(store, request)
	if err != nil || plan.Allowed || plan.Binding == nil || plan.Checkpoint == nil {
		t.Fatalf("wrong contract denial: err=%v plan=%+v", err, plan)
	}
	if _, err := ApplyCapabilityBindingRemoval(store, plan, plan.Digest); err == nil {
		t.Fatal("wrong contract removed")
	}
	if !reflect.DeepEqual(before, capabilityBindingCreateTreeWitness(t, storeParent(store))) {
		t.Fatal("wrong contract refusal changed tree")
	}
}

func TestBindingRemovalMalformedSavedUnicodePreservesOtherRecords(t *testing.T) {
	for _, spelling := range []string{`\ud800`, `\udfff`} {
		t.Run(spelling, func(t *testing.T) {
			store, request := bindingRemovalFixture(t)
			other := capabilityBindingCreateFixture()
			if _, err := store.CreateCapabilityBinding(other); err != nil {
				t.Fatal(err)
			}
			state := capabilityBindingCreateRead(t, store)
			state.CapabilityReceipts = []CapabilityReceipt{{ID: "retained-\uFFFD", Capability: other.Capability, BindingID: other.ID, Status: "retained", At: capabilityBindingCreateTime}}
			bindingRemovalWrite(t, store, state)
			original := bindingRemovalPlan(t, store, request)
			raw := bytes.Replace(BindingSetupReadStoreBytes(t, store), []byte("retained-\uFFFD"), []byte("retained-"+spelling), 1)
			if err := os.WriteFile(store.Path(), raw, 0o600); err != nil {
				t.Fatal(err)
			}
			before := capabilityBindingCreateTreeWitness(t, storeParent(store))
			plan, err := PrepareCapabilityBindingRemoval(store, request)
			if err == nil {
				_, applyErr := ApplyCapabilityBindingRemoval(store, plan, plan.Digest)
				if applyErr == nil && !bytes.Equal(raw, BindingSetupReadStoreBytes(t, store)) {
					t.Fatal("malformed saved Unicode accepted and unrelated receipt rewritten")
				}
				t.Fatalf("malformed saved Unicode preview accepted: applyErr=%v", applyErr)
			}
			if _, err := ApplyCapabilityBindingRemoval(store, original, original.Digest); err == nil {
				t.Fatal("malformed Unicode saved state apply accepted")
			}
			if !reflect.DeepEqual(before, capabilityBindingCreateTreeWitness(t, storeParent(store))) {
				t.Fatal("malformed Unicode refusal changed unrelated artifacts")
			}
		})
	}
}

func TestBindingRemovalUnicodeSpellingPreservesValidValues(t *testing.T) {
	for _, spelling := range []string{"replacement-\uFFFD", `literal-\\ud800`, `pair-\ud83d\ude00`} {
		t.Run(spelling, func(t *testing.T) {
			store, request := bindingRemovalFixture(t)
			other := capabilityBindingCreateFixture()
			if _, err := store.CreateCapabilityBinding(other); err != nil {
				t.Fatal(err)
			}
			state := capabilityBindingCreateRead(t, store)
			state.CapabilityReceipts = []CapabilityReceipt{{ID: "retained-marker", Capability: other.Capability, BindingID: other.ID, Status: "retained", At: capabilityBindingCreateTime}}
			bindingRemovalWrite(t, store, state)
			raw := bytes.Replace(BindingSetupReadStoreBytes(t, store), []byte("retained-marker"), []byte(spelling), 1)
			if err := os.WriteFile(store.Path(), raw, 0o600); err != nil {
				t.Fatal(err)
			}
			before := capabilityBindingCreateRead(t, store).CapabilityReceipts[0]
			plan := bindingRemovalPlan(t, store, request)
			if _, err := ApplyCapabilityBindingRemoval(store, plan, plan.Digest); err != nil {
				t.Fatal(err)
			}
			if got := capabilityBindingCreateRead(t, store).CapabilityReceipts[0]; !reflect.DeepEqual(got, before) {
				t.Fatal("valid Unicode receipt value changed")
			}
		})
	}
}

// Fixed, synthetic configuration vectors for the separate native decoder.
// The destination need not exist: removal must not inspect destination files.
func TestBindingRemovalDigestVectors(t *testing.T) {
	store := capabilityBindingCreateStore(t)
	contract := Binding{ID: "fixture-destination", Connection: ConnectionRef{Provider: LocalMarkdownProvider, Account: "fixture-account", Profile: "fixture-profile"}, LocalProjectID: "fixture-project", RemoteContainer: "/fixture/saved-destination", Direction: DirectionPush, Authority: AuthorityLocalPrimary, Mapping: LocalMarkdownMapping()}
	binding, err := capabilityBindingFromRuntime(RuntimeBinding{Binding: contract, Credential: CredentialReference{Profile: "fixture-profile"}, CapabilityRevision: LocalMarkdownEvidenceRevision})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateCapabilityBinding(binding); err != nil {
		t.Fatal(err)
	}
	state := capabilityBindingCreateRead(t, store)
	request := CapabilityBindingRemovalRequest{SchemaVersion: 1, BindingID: binding.ID, ContractDigest: state.CapabilityBindings[0].ContractDigest}
	plan := bindingRemovalPlan(t, store, request)
	raw, _ := json.Marshal(plan)
	t.Logf("allowed=%s", raw)
	missing := request
	missing.BindingID = "missing-fixture"
	denied, err := PrepareCapabilityBindingRemoval(store, missing)
	if err != nil || denied.Allowed {
		t.Fatal("missing vector accepted")
	}
	raw, _ = json.Marshal(denied)
	t.Logf("missing=%s", raw)
	state.CapabilityReceipts = []CapabilityReceipt{{ID: "fixture-history", Capability: CollaborationCapability, BindingID: request.BindingID, Status: "retained", At: capabilityBindingCreateTime}}
	bindingRemovalWrite(t, store, state)
	denied, err = PrepareCapabilityBindingRemoval(store, request)
	if err != nil || denied.Allowed {
		t.Fatal("history vector accepted")
	}
	raw, _ = json.Marshal(denied)
	t.Logf("used=%s", raw)
	state.CapabilityReceipts = nil
	bindingRemovalWrite(t, store, state)
	result, err := ApplyCapabilityBindingRemoval(store, plan, plan.Digest)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ = json.Marshal(result)
	t.Logf("result=%s", raw)
}
