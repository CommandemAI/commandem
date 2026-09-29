package collabsync

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func legacyOperationsFixture(t *testing.T) (OperationsState, Binding, Preview) {
	t.Helper()
	now := time.Date(2026, 9, 27, 18, 0, 0, 0, time.UTC)
	binding := testBinding(ArtifactComment)
	binding.Direction = DirectionBoth
	binding.Authority = AuthorityLocalPrimary
	caps := testCapabilities()
	preview, err := PreviewProjection(func() Source {
		source := testCommentSource()
		source.Tombstone = true
		return source
	}(), binding, caps, OperationDelete)
	if err != nil {
		t.Fatal(err)
	}
	operationID := outboxIdentity(preview, caps.EvidenceRevision)
	change := remoteChangeFixture(binding, "legacy-event", "legacy-remote", "legacy-r2", false)
	inboxID := stableID("inbox", binding.ID+"\x00"+change.EventID)
	state := OperationsState{
		SchemaVersion: 3,
		Bindings:      []RuntimeBinding{{Binding: binding, Credential: CredentialReference{Profile: binding.Connection.Profile, Reference: "COLLAB_TEST_KEY"}, CapabilityRevision: caps.EvidenceRevision, CreatedAt: now, UpdatedAt: now}},
		Checkpoints:   []BindingCheckpoint{{BindingID: binding.ID, PullCursor: "pull-1", UpdatedAt: now}},
		Outbox:        []OutboxOperation{{ID: operationID, BindingID: binding.ID, CapabilityRevision: caps.EvidenceRevision, Preview: preview, IdempotencyKey: stableID("idem", operationID), State: DeliveryQueued, CreatedAt: now, UpdatedAt: now}},
		Inbox:         []InboxEvent{{ID: inboxID, BindingID: binding.ID, Change: change, Digest: digestValue(change), State: InboxApplied, ReceivedAt: now, AppliedAt: now.Add(time.Second)}},
		Tombstones:    []Tombstone{{ID: stableID("tombstone", binding.ID+"\x00"+preview.SourceKind.String()+"\x00"+preview.SourceID), BindingID: binding.ID, ArtifactKind: preview.SourceKind, SourceID: preview.SourceID, SourceRevision: preview.SourceRevision, OperationID: operationID, State: TombstonePending, CreatedAt: now}},
		Merges:        []MergeRecord{{ID: stableID("merge", binding.ID+"\x00"+change.EventID), BindingID: binding.ID, InboxEventID: inboxID, ArtifactKind: ArtifactComment, ArtifactID: change.Source.ID, Revision: change.Source.Revision, Digest: digestValue(change), AppliedAt: now.Add(time.Second)}},
	}
	if err := ValidateOperationsState(state); err != nil {
		t.Fatalf("legacy fixture invalid: %v", err)
	}
	return state, binding, preview
}

func writeOperationsFixture(t *testing.T, path string, state OperationsState) []byte {
	t.Helper()
	b, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	b = append(b, '\n')
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return b
}

func TestLegacyOperationsMigrateToOneCapabilityRuntime(t *testing.T) {
	legacy, _, preview := legacyOperationsFixture(t)
	path := filepath.Join(t.TempDir(), "operations.json")
	writeOperationsFixture(t, path, legacy)
	store := NewOperationsStore(path, &fakeClock{now: time.Date(2026, 9, 27, 19, 0, 0, 0, time.UTC)})

	state, report, err := store.Load()
	if err != nil || report.QuarantinedPath != "" {
		t.Fatalf("migration: report=%+v err=%v", report, err)
	}
	if state.SchemaVersion != OperationsStoreSchemaVersion || len(state.Bindings)+len(state.Outbox)+len(state.Inbox)+len(state.Tombstones) != 0 {
		t.Fatalf("legacy slices survived migration: %#v", state)
	}
	if len(state.CapabilityBindings) != 1 || len(state.CapabilityReviews) != 1 || len(state.CapabilityOutbox) != 1 || len(state.CapabilityInbox) != 1 || len(state.CapabilityTombstones) != 1 || len(state.CapabilityReceipts) != 1 {
		t.Fatalf("migrated state incomplete: %#v", state)
	}
	op := state.CapabilityOutbox[0]
	if op.LegacyOperationID != legacy.Outbox[0].ID || op.IdempotencyKey != legacy.Outbox[0].IdempotencyKey || state.CapabilityTombstones[0].OperationID != op.ID || state.Merges[0].InboxEventID != state.CapabilityInbox[0].ID {
		t.Fatalf("migration lost durable identities: op=%#v tombstone=%#v merge=%#v", op, state.CapabilityTombstones[0], state.Merges[0])
	}
	persisted, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(persisted), "\n  \"bindings\"") || strings.Contains(string(persisted), "\n  \"outbox\"") || strings.Contains(string(persisted), "\n  \"inbox\"") || strings.Contains(string(persisted), "\n  \"tombstones\"") {
		t.Fatal("retired top-level collaboration slices remained in persisted state")
	}

	adapter := &fakeCapabilityAdapter{result: CapabilityPushResult{RemoteID: "delivered"}}
	if _, found, err := store.RunNextCapabilityPush(context.Background(), CollaborationCapability, adapter, RetryPolicy{}); err != nil || !found {
		t.Fatalf("migrated operation delivery: found=%v err=%v", found, err)
	}
	if len(adapter.pushes) != 1 || adapter.pushes[0].IdempotencyKey != legacy.Outbox[0].IdempotencyKey || adapter.pushes[0].PreviewDigest != preview.Digest {
		t.Fatalf("migrated delivery changed reviewed identity: %#v", adapter.pushes)
	}
}

func TestSchemaV4CapabilityRecordsUpgradeWithoutFabricatedPrivacyAudit(t *testing.T) {
	store, _, _, review := newCapabilityFixture(t, true, false)
	saved, _, err := store.SaveCapabilityReview(review)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.ConsumeCapabilityReview(review.Capability, saved.ID, saved.ApprovalDigest); err != nil {
		t.Fatal(err)
	}
	state, _, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	state.SchemaVersion = 4
	writeOperationsFixture(t, store.Path(), state)

	upgraded, report, err := store.Load()
	if err != nil || report.QuarantinedPath != "" || upgraded.SchemaVersion != OperationsStoreSchemaVersion {
		t.Fatalf("schema-v4 upgrade: state=%+v report=%+v err=%v", upgraded, report, err)
	}
	if len(upgraded.CapabilityReviews) != 1 || len(upgraded.CapabilityOutbox) != 1 || upgraded.CapabilityReviews[0].Audit != nil || upgraded.CapabilityOutbox[0].Audit != nil {
		t.Fatalf("schema-v4 audit was fabricated or records lost: %+v", upgraded)
	}
}

func TestLegacyMigrationRejectsAmbiguousMixedBindingWithoutRewrite(t *testing.T) {
	legacy, binding, _ := legacyOperationsFixture(t)
	drifted := legacy.Bindings[0]
	drifted.Binding.RemoteContainer = "different-container"
	capabilityBinding, err := capabilityBindingFromRuntime(drifted)
	if err != nil {
		t.Fatal(err)
	}
	legacy.CapabilityBindings = []CapabilityBinding{capabilityBinding}
	legacy.Checkpoints = append(legacy.Checkpoints, BindingCheckpoint{BindingID: capabilityCheckpointID(CollaborationCapability, binding.ID), UpdatedAt: drifted.UpdatedAt})
	path := filepath.Join(t.TempDir(), "operations.json")
	before := writeOperationsFixture(t, path, legacy)
	store := NewOperationsStore(path, &fakeClock{now: time.Date(2026, 9, 27, 19, 0, 0, 0, time.UTC)})

	if _, report, err := store.Load(); err == nil || !strings.Contains(err.Error(), "ambiguous schema migration") || report.QuarantinedPath != "" {
		t.Fatalf("ambiguous migration result: report=%+v err=%v", report, err)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("ambiguous migration rewrote the source file")
	}
}
