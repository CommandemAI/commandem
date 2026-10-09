package collabsync

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func recoveryFailOperation(t *testing.T, store *OperationsStore, capability, id string) {
	t.Helper()
	claimed, found, err := store.ClaimCapabilityOperation(capability, id, RetryPolicy{})
	if err != nil || !found {
		t.Fatalf("claim: found=%t err=%v", found, err)
	}
	if err := store.FailCapabilityPush(id, claimed.LeaseID, &DeliveryError{Kind: FailureTransient, Code: "fixture_offline"}, RetryPolicy{}); err != nil {
		t.Fatal(err)
	}
}

func TestRecoveryInboxRetryUsesExactDurableEvidenceWithoutWrites(t *testing.T) {
	store, _, op, plan := queuedRecovery(t)
	recoveryFailOperation(t, store, CollaborationCapability, op.ID)
	// Remove a fixture-created lock so a subsequent accidental Load is visible.
	if err := os.Remove(store.Path() + ".lck"); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	before, err := os.ReadFile(store.Path())
	if err != nil {
		t.Fatal(err)
	}
	state, _, err := InspectOperationsState(store)
	if err != nil {
		t.Fatal(err)
	}
	stateBefore, _ := json.Marshal(state)
	inbox, err := InspectRecoveryInbox(NewOperationsStore(store.Path(), nil))
	if err != nil || len(inbox.Retries) != 1 || len(inbox.Conflicts) != 0 {
		t.Fatalf("inbox=%+v err=%v", inbox, err)
	}
	entry := inbox.Retries[0]
	retained := state.CapabilityOutbox[0]
	if entry.ID != op.ID || entry.BindingID != op.BindingID || entry.SourceID != plan.Request.Source.ID || entry.SourceKind != ArtifactComment || entry.LocalRevision != plan.Request.Source.Revision || entry.NextAttemptAt != surfaceTime(retained.NextAttemptAt) || entry.At != surfaceTime(retained.UpdatedAt) || entry.Attempts == nil || *entry.Attempts != 1 || entry.FailureCode != "fixture_offline" || entry.Trigger != "delivery_retry_scheduled" || entry.Mechanism != "durable_delivery_retry_schedule" {
		t.Fatalf("inexact retry entry: %+v", entry)
	}
	for _, name := range []string{"remote_revision", "remote_id", "base_revision"} {
		if !slices.Contains(entry.Unknown, name) {
			t.Fatalf("missing explicit unknown %q: %+v", name, entry)
		}
	}
	proofs := map[string]string{}
	for _, proof := range entry.Evidence {
		proofs[proof.Name] = proof.Value
	}
	if proofs["preview_digest"] != retained.PreviewDigest || proofs["review_digest"] != retained.ReviewDigest || proofs["payload_digest"] != retained.PayloadDigest || proofs["audit_digest"] != retained.Audit.Digest {
		t.Fatal("retry proof digests differ from durable evidence")
	}
	if _, err := BuildRecoveryInbox(state); err != nil {
		t.Fatal(err)
	}
	stateAfter, _ := json.Marshal(state)
	if !bytes.Equal(stateBefore, stateAfter) {
		t.Fatal("projection mutated its input")
	}
	after, err := os.ReadFile(store.Path())
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("inspection changed durable bytes", err)
	}
	if _, err := os.Stat(store.Path() + ".lck"); !os.IsNotExist(err) {
		t.Fatal("inspection created a lock", err)
	}
	assertRecoveryContentFree(t, inbox, plan.Request.Source.Body, plan.Request.Directory)

	// Discriminating negative control: identical valid durable evidence with a
	// queued, executing, done or failed state must not appear as a pending retry.
	for _, deliveryState := range []DeliveryState{DeliveryQueued, DeliveryExecuting, DeliveryDone, DeliveryFailed} {
		control := state
		control.CapabilityOutbox = slices.Clone(state.CapabilityOutbox)
		control.CapabilityOutbox[0].State = deliveryState
		if deliveryState == DeliveryExecuting {
			control.CapabilityOutbox[0].LeaseID = "control-lease"
			control.CapabilityOutbox[0].LeaseExpiresAt = time.Now().Add(time.Hour)
		}
		got, err := BuildRecoveryInbox(control)
		if err != nil || len(got.Retries) != 0 {
			t.Fatalf("%s negative control included: %+v err=%v", deliveryState, got, err)
		}
	}
	// A retained remote result is exact evidence; a missing result above must
	// never be filled with the local revision or another operation's receipt.
	state.CapabilityOutbox[0].Result = &CapabilityPushResult{RemoteID: "remote-exact", RemoteRevision: "remote-exact-revision"}
	got, err := BuildRecoveryInbox(state)
	if err != nil || got.Retries[0].RemoteRevision != "remote-exact-revision" || slices.Contains(got.Retries[0].Unknown, "remote_revision") {
		t.Fatal("retained remote revision was not projected exactly", err)
	}
}

func TestRecoveryInboxSavedCommentEnvelopeKeepsSourceRevision(t *testing.T) {
	_, store, _, _, _, plan := savedCommentDeliveryFixture615(t)
	op := queueSavedCommentDelivery615(t, store, plan)
	recoveryFailOperation(t, store, CollaborationCapability, op.ID)
	inbox, err := InspectRecoveryInbox(store)
	if err != nil || len(inbox.Retries) != 1 {
		t.Fatal("inspect saved delivery", err)
	}
	entry := inbox.Retries[0]
	if entry.SourceID != plan.Inspection.Preview.SourceID || entry.LocalRevision != plan.Inspection.Preview.SourceRevision || entry.SourceKind != ArtifactComment {
		t.Fatalf("saved envelope source was lost: %+v", entry)
	}
	assertRecoveryContentFree(t, inbox, plan.Inspection.Request.Source.Body)
}

func TestRecoveryInboxPendingNoteAndCapabilityConflicts(t *testing.T) {
	engine, _, binding, caps := authorityFixture(t, AuthorityBidirectional, DirectionBoth)
	binding.Mapping.Kinds[ArtifactNote] = KindMapping{RemoteKind: "page", Fields: map[Field]string{FieldTitle: "title", FieldBody: "body", FieldVisibility: "visibility"}}
	caps.Resources[ArtifactNote] = ResourceCapability{RemoteKinds: []string{"page"}, Operations: map[Operation]Capability{OperationCreate: {Support: SupportSupported}, OperationEdit: {Support: SupportSupported}}, Fields: map[string]FieldCapability{"title": {Capability: Capability{Support: SupportSupported}}, "body": {Capability: Capability{Support: SupportSupported}}, "visibility": {Capability: Capability{Support: SupportSupported}}}}
	if err := engine.Operations.SaveBinding(binding, CredentialReference{Profile: binding.Connection.Profile}, caps.EvidenceRevision); err != nil {
		t.Fatal(err)
	}
	for _, change := range []CanonicalChange{
		noteChange("note-1", "r1", "", "base-private", Provenance{Origin: OriginLocal}),
		noteChange("note-1", "r2-local", "r1", "local-private", Provenance{Origin: OriginLocal}),
	} {
		operation := OperationCreate
		if change.NoteRevision.ParentRevision != "" {
			operation = OperationEdit
		}
		input, approval := approvedChange(t, engine, binding, change, caps, operation)
		if _, err := engine.ApplyLocal(binding.ID, change, caps, operation, input, approval); err != nil {
			t.Fatal(err)
		}
	}
	remote := noteChange("note-1", "r2-remote", "r1", "remote-private", Provenance{Origin: OriginProvider, Provider: binding.Connection.Provider, Account: binding.Connection.Account, RemoteID: "remote-note"})
	source, err := remote.Source()
	if err != nil {
		t.Fatal(err)
	}
	events, err := engine.Operations.ApplyPullPage(binding.ID, PullPage{Changes: []RemoteChange{{EventID: "remote-event", RemoteID: "remote-note", RemoteRevision: "r2-remote", Source: source}}, Complete: true})
	if err != nil || len(events) != 1 {
		t.Fatal("record remote observation", err)
	}
	result, err := engine.ApplyInbound(events[0].ID, remote)
	if err != nil || result.Conflict == nil {
		t.Fatal("create Note conflict", err)
	}
	generic, _, err := engine.Operations.RecordCapabilityConflict(CapabilityConflict{Capability: CollaborationCapability, BindingID: binding.ID, InboxEventID: events[0].ID, ObjectID: "note-1", Field: "revision", LocalRevision: "generic-local", RemoteRevision: "generic-remote"})
	if err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(engine.Operations.Path())
	inbox, err := InspectRecoveryInbox(engine.Operations)
	if err != nil || len(inbox.Conflicts) != 2 || len(inbox.Retries) != 0 {
		t.Fatalf("conflict inbox=%+v err=%v", inbox, err)
	}
	for _, entry := range inbox.Conflicts {
		if entry.Trigger != "conflict_detected" || entry.Mechanism != "retained_revision_conflict" || entry.RemoteID != "remote-note" || entry.InboxEventID != events[0].ID || len(entry.Evidence) != 1 || entry.Evidence[0].Name != "inbox_payload_digest" {
			t.Fatalf("missing conflict evidence: %+v", entry)
		}
		if entry.ID == generic.ID {
			if entry.LocalRevision != "generic-local" || entry.RemoteRevision != "generic-remote" || !slices.Contains(entry.Unknown, "source_kind") || !slices.Contains(entry.Unknown, "base_revision") {
				t.Fatalf("generic conflict evidence invented: %+v", entry)
			}
		} else if entry.ID != result.Conflict.ID || entry.SourceKind != ArtifactNote || entry.BaseRevision != "r1" || entry.LocalRevision != "r2-local" || entry.RemoteRevision != "r2-remote" {
			t.Fatalf("Note conflict evidence lost: %+v", entry)
		}
	}
	after, _ := os.ReadFile(engine.Operations.Path())
	if !bytes.Equal(before, after) {
		t.Fatal("conflict inspection wrote state")
	}
	assertRecoveryContentFree(t, inbox, "base-private", "local-private", "remote-private")
	// Use the real reviewed resolution to demonstrate the opposite control.
	plan, err := engine.PrepareNoteResolution(NoteResolutionRequest{SchemaVersion: 1, ConflictID: result.Conflict.ID, Choice: NoteKeepLocal})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := engine.ApplyNoteResolution(plan, plan.Digest); err != nil {
		t.Fatal(err)
	}
	inbox, err = InspectRecoveryInbox(engine.Operations)
	if err != nil || len(inbox.Conflicts) != 1 || inbox.Conflicts[0].ID != generic.ID {
		t.Fatal("resolved conflict remained pending", err)
	}
}

func TestRecoveryInboxExcludesOtherCapabilities(t *testing.T) {
	store, _, binding, review := newCapabilityFixture(t, true, true)
	saved, _, err := store.SaveCapabilityReview(review)
	if err != nil {
		t.Fatal(err)
	}
	op, _, err := store.ConsumeCapabilityReview(binding.Capability, saved.ID, saved.ApprovalDigest)
	if err != nil {
		t.Fatal(err)
	}
	recoveryFailOperation(t, store, binding.Capability, op.ID)
	events, err := store.ApplyCapabilityPullPage(binding.Capability, binding.ID, CapabilityPullPage{Events: []CapabilityRemoteEvent{{EventID: "other-event", RemoteID: "other", RemoteRevision: "r2", Payload: json.RawMessage(`{"private":"other capability"}`)}}, Complete: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.RecordCapabilityConflict(CapabilityConflict{Capability: binding.Capability, BindingID: binding.ID, InboxEventID: events[0].ID, ObjectID: "other", LocalRevision: "local", RemoteRevision: "r2"}); err != nil {
		t.Fatal(err)
	}
	inbox, err := InspectRecoveryInbox(store)
	if err != nil || len(inbox.Retries) != 0 || len(inbox.Conflicts) != 0 {
		t.Fatal("other capability included in collaboration inbox", err)
	}
}

func TestRecoveryInboxMissingCorruptFutureStateNeverWrites(t *testing.T) {
	for _, raw := range []string{"", "{private corrupt bytes", `{"schema_version":999}`, `{"schema_version":6,"capability_outbox":[{"id":"private-id"}]}`} {
		t.Run(raw, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, "operations.json")
			if raw != "" {
				if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			before, _ := os.ReadDir(root)
			inbox, err := InspectRecoveryInbox(NewOperationsStore(path, nil))
			if raw == "" {
				if err != nil || inbox.Retries == nil || inbox.Conflicts == nil {
					t.Fatal("missing state must produce empty arrays", err)
				}
			} else {
				if err == nil || strings.Contains(err.Error(), "private") {
					t.Fatal("invalid-state negative control accepted or leaked", err)
				}
				if after, err := os.ReadFile(path); err != nil || string(after) != raw {
					t.Fatal("invalid inspection rewrote or quarantined state", err)
				}
			}
			after, _ := os.ReadDir(root)
			if !reflect.DeepEqual(before, after) {
				t.Fatal("inspection changed directory inventory")
			}
		})
	}
}

func TestRecoveryInboxOrderingUsesInstantsAndIdentity(t *testing.T) {
	entries := []RecoveryInboxEntry{{ID: "b", At: "2026-10-09T12:00:00Z"}, {ID: "z", At: "2026-10-09T12:00:00.1Z"}, {ID: "a", At: "2026-10-09T12:00:00Z"}}
	sortRecoveryEntries(entries)
	if entries[0].ID != "z" || entries[1].ID != "a" || entries[2].ID != "b" {
		t.Fatal("inbox order is not newest instant then identity", entries)
	}
}

func TestRecoveryInboxLegacyMigrationIsMemoryOnly(t *testing.T) {
	state, _, preview := legacyOperationsFixture(t)
	state.Outbox[0].State = DeliveryRetry
	state.Outbox[0].Attempts = 2
	state.Outbox[0].LastFailureCode = "fixture_offline"
	state.Outbox[0].NextAttemptAt = state.Outbox[0].UpdatedAt.Add(time.Hour)
	path := filepath.Join(t.TempDir(), "operations.json")
	before := writeOperationsFixture(t, path, state)
	inbox, err := InspectRecoveryInbox(NewOperationsStore(path, nil))
	if err != nil || len(inbox.Retries) != 1 || inbox.Retries[0].LocalRevision != preview.SourceRevision {
		t.Fatal("legacy pending retry was not projected", err)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("legacy inspection persisted migration", err)
	}
	if _, err := os.Stat(path + ".lck"); !os.IsNotExist(err) {
		t.Fatal("legacy inspection created a lock", err)
	}
}

func assertRecoveryContentFree(t *testing.T, inbox RecoveryInbox, forbidden ...string) {
	t.Helper()
	raw, err := json.Marshal(inbox)
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range append(forbidden, "display_path", "credential", "body", "title", "writes", "idempotency_key") {
		if text != "" && bytes.Contains(raw, []byte(text)) {
			t.Fatalf("recovery inbox exposed content %q", text)
		}
	}
	allowed := strings.Fields("schema_version retries conflicts id binding_id source_kind source_id inbox_event_id trigger mechanism state at local_revision base_revision remote_id remote_revision attempts next_attempt_at failure_code evidence unknown name value")
	var decoded any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	var walk func(any)
	walk = func(value any) {
		switch value := value.(type) {
		case map[string]any:
			for key, child := range value {
				if !slices.Contains(allowed, key) {
					t.Fatalf("recovery JSON key is not content-free allowlisted: %s", key)
				}
				walk(child)
			}
		case []any:
			for _, child := range value {
				walk(child)
			}
		}
	}
	walk(decoded)
}
