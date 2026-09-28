package collabsync

import (
	"encoding/json"
	"errors"
	"fmt"
)

// CollaborationCapability is the capability name used by native Notes and
// Comments. Schema v4 migrates their older concrete operations into the same
// provider-neutral runtime used by Planning Sync.
const CollaborationCapability = "collaboration"

func capabilityBindingFromRuntime(runtime RuntimeBinding) (CapabilityBinding, error) {
	contract, err := json.Marshal(runtime.Binding)
	if err != nil {
		return CapabilityBinding{}, err
	}
	binding := CapabilityBinding{
		ID: runtime.Binding.ID, Capability: CollaborationCapability,
		Provider: runtime.Binding.Connection.Provider, Account: runtime.Binding.Connection.Account,
		Profile: runtime.Binding.Connection.Profile, LocalProject: runtime.Binding.LocalProjectID,
		RemoteContainer: runtime.Binding.RemoteContainer, Direction: string(runtime.Binding.Direction),
		Authority: string(runtime.Binding.Authority), PushEnabled: runtime.Binding.Direction != DirectionPull,
		PullEnabled: runtime.Binding.Direction != DirectionPush, MappingVersion: runtime.Binding.Mapping.Version,
		CapabilityRevision: runtime.CapabilityRevision, Credential: runtime.Credential,
		Contract: contract, ContractDigest: rawDigest(contract), CreatedAt: runtime.CreatedAt, UpdatedAt: runtime.UpdatedAt,
	}
	return binding, nil
}

func runtimeBindingFromCapability(binding CapabilityBinding) (RuntimeBinding, error) {
	if binding.Capability != CollaborationCapability {
		return RuntimeBinding{}, errors.New("capability binding is not a collaboration binding")
	}
	var contract Binding
	if err := json.Unmarshal(binding.Contract, &contract); err != nil {
		return RuntimeBinding{}, fmt.Errorf("decode collaboration binding %q: %w", binding.ID, err)
	}
	if contract.ID != binding.ID || contract.Connection.Provider != binding.Provider || contract.Connection.Account != binding.Account || contract.Connection.Profile != binding.Profile || contract.LocalProjectID != binding.LocalProject || contract.RemoteContainer != binding.RemoteContainer || string(contract.Direction) != binding.Direction || string(contract.Authority) != binding.Authority || contract.Mapping.Version != binding.MappingVersion {
		return RuntimeBinding{}, fmt.Errorf("collaboration binding %q contract metadata disagrees with its runtime envelope", binding.ID)
	}
	return RuntimeBinding{Binding: contract, Credential: binding.Credential, CapabilityRevision: binding.CapabilityRevision, CreatedAt: binding.CreatedAt, UpdatedAt: binding.UpdatedAt}, nil
}

func capabilityPreviewPayload(preview Preview) (json.RawMessage, error) {
	payload, err := json.Marshal(preview)
	if err != nil {
		return nil, err
	}
	return payload, nil
}

func collaborationDeletion(preview Preview) *CapabilityDeletion {
	if preview.Operation != OperationDelete {
		return nil
	}
	return &CapabilityDeletion{ObjectKind: preview.SourceKind.String(), ObjectID: preview.SourceID, Revision: preview.SourceRevision}
}

func addExact[T any](values *[]T, key func(T) string, next T, kind string) error {
	nextKey := key(next)
	for _, current := range *values {
		if key(current) != nextKey {
			continue
		}
		if canonicalJSON(current) != canonicalJSON(next) {
			return fmt.Errorf("ambiguous schema migration: %s %q exists with different content", kind, nextKey)
		}
		return nil
	}
	*values = append(*values, next)
	return nil
}

// migrateLegacyOperationsState converts the schema-v1-v3 Notes/Comments
// runtime into capability records in memory. It is all-or-nothing: any mixed
// old/new identity disagreement returns an error before the caller writes.
func migrateLegacyOperationsState(state *OperationsState) (bool, error) {
	legacy := len(state.Bindings) > 0 || len(state.Outbox) > 0 || len(state.Inbox) > 0 || len(state.Tombstones) > 0
	if !legacy {
		if state.SchemaVersion < OperationsStoreSchemaVersion {
			state.SchemaVersion = OperationsStoreSchemaVersion
			return true, nil
		}
		return false, nil
	}

	operationIDs := map[string]string{}
	inboxIDs := map[string]string{}
	for _, runtime := range state.Bindings {
		binding, err := capabilityBindingFromRuntime(runtime)
		if err != nil {
			return false, err
		}
		if err := addExact(&state.CapabilityBindings, func(value CapabilityBinding) string { return value.Capability + "\x00" + value.ID }, binding, "binding"); err != nil {
			return false, err
		}
	}

	for _, checkpoint := range append([]BindingCheckpoint(nil), state.Checkpoints...) {
		if _, ok := legacyRuntimeBinding(*state, checkpoint.BindingID); !ok {
			continue
		}
		migrated := checkpoint
		migrated.BindingID = capabilityCheckpointID(CollaborationCapability, checkpoint.BindingID)
		if err := addExact(&state.Checkpoints, func(value BindingCheckpoint) string { return value.BindingID }, migrated, "checkpoint"); err != nil {
			return false, err
		}
	}

	for _, legacyOperation := range state.Outbox {
		binding, ok := legacyRuntimeBinding(*state, legacyOperation.BindingID)
		if !ok {
			return false, fmt.Errorf("legacy outbox %q references unknown binding", legacyOperation.ID)
		}
		capBinding, _ := capabilityBinding(*state, CollaborationCapability, binding.Binding.ID)
		payload, err := capabilityPreviewPayload(legacyOperation.Preview)
		if err != nil {
			return false, err
		}
		review := CapabilityReview{
			Capability: CollaborationCapability, BindingID: legacyOperation.BindingID,
			BindingDigest: capBinding.ContractDigest, CapabilityRevision: legacyOperation.CapabilityRevision,
			PreviewDigest: legacyOperation.Preview.Digest, ApprovalDigest: legacyOperation.Preview.Digest,
			Payload: payload, PayloadDigest: rawDigest(payload), Deletion: collaborationDeletion(legacyOperation.Preview),
			State: CapabilityReviewConsumed, CreatedAt: legacyOperation.CreatedAt, ConsumedAt: legacyOperation.CreatedAt,
		}
		review.ID = stableID("capability-review", review.Capability+"\x00"+review.BindingID+"\x00"+review.ApprovalDigest)
		operation := CapabilityOperation{
			ID: capabilityOperationIdentity(review), Capability: CollaborationCapability, BindingID: legacyOperation.BindingID,
			BindingDigest: review.BindingDigest, CapabilityRevision: review.CapabilityRevision,
			ReviewID: review.ID, ReviewDigest: review.ApprovalDigest, PreviewDigest: review.PreviewDigest,
			Payload: payload, PayloadDigest: review.PayloadDigest, IdempotencyKey: legacyOperation.IdempotencyKey,
			LegacyOperationID: legacyOperation.ID, State: legacyOperation.State, Attempts: legacyOperation.Attempts,
			NextAttemptAt: legacyOperation.NextAttemptAt, LeaseID: legacyOperation.LeaseID,
			LeaseExpiresAt: legacyOperation.LeaseExpiresAt, LastFailureCode: legacyOperation.LastFailureCode,
			CreatedAt: legacyOperation.CreatedAt, UpdatedAt: legacyOperation.UpdatedAt,
		}
		if legacyOperation.Result != nil {
			operation.Result = &CapabilityPushResult{RemoteID: legacyOperation.Result.RemoteID, RemoteRevision: legacyOperation.Result.RemoteRevision, NextCursor: legacyOperation.Result.NextCursor}
		}
		review.ConsumedBy = operation.ID
		if err := addExact(&state.CapabilityReviews, func(value CapabilityReview) string { return value.ID }, review, "review"); err != nil {
			return false, err
		}
		if err := addExact(&state.CapabilityOutbox, func(value CapabilityOperation) string { return value.ID }, operation, "outbox operation"); err != nil {
			return false, err
		}
		operationIDs[legacyOperation.ID] = operation.ID
		if legacyOperation.State == DeliveryDone || legacyOperation.State == DeliveryFailed {
			receipt := CapabilityReceipt{ID: stableID("capability-receipt", "push\x00"+operation.ID), Capability: CollaborationCapability, BindingID: operation.BindingID, OperationID: operation.ID, Status: string(operation.State), PreviewDigest: operation.PreviewDigest, ReviewDigest: operation.ReviewDigest, FailureCode: operation.LastFailureCode, At: operation.UpdatedAt}
			if operation.Result != nil {
				receipt.RemoteID, receipt.RemoteRevision = operation.Result.RemoteID, operation.Result.RemoteRevision
			}
			if err := addExact(&state.CapabilityReceipts, func(value CapabilityReceipt) string { return value.ID }, receipt, "receipt"); err != nil {
				return false, err
			}
		}
	}

	for _, legacyEvent := range state.Inbox {
		payload, err := json.Marshal(legacyEvent.Change)
		if err != nil {
			return false, err
		}
		var deletion *CapabilityDeletion
		if legacyEvent.Change.Source.Tombstone {
			deletion = &CapabilityDeletion{ObjectKind: legacyEvent.Change.Source.Kind.String(), ObjectID: legacyEvent.Change.Source.ID, Revision: legacyEvent.Change.Source.Revision}
		}
		event := CapabilityInboxEvent{ID: stableID("capability-inbox", CollaborationCapability+"\x00"+legacyEvent.BindingID+"\x00"+legacyEvent.Change.EventID), Capability: CollaborationCapability, BindingID: legacyEvent.BindingID, EventID: legacyEvent.Change.EventID, RemoteID: legacyEvent.Change.RemoteID, RemoteRevision: legacyEvent.Change.RemoteRevision, Payload: payload, PayloadDigest: rawDigest(payload), Deletion: deletion, State: legacyEvent.State, ReceivedAt: legacyEvent.ReceivedAt, AppliedAt: legacyEvent.AppliedAt}
		if err := addExact(&state.CapabilityInbox, func(value CapabilityInboxEvent) string { return value.ID }, event, "inbox event"); err != nil {
			return false, err
		}
		inboxIDs[legacyEvent.ID] = event.ID
		if event.State == InboxApplied {
			receipt := CapabilityReceipt{ID: stableID("capability-receipt", "pull\x00"+event.ID), Capability: CollaborationCapability, BindingID: event.BindingID, InboxEventID: event.ID, Status: string(InboxApplied), RemoteID: event.RemoteID, RemoteRevision: event.RemoteRevision, At: event.AppliedAt}
			if err := addExact(&state.CapabilityReceipts, func(value CapabilityReceipt) string { return value.ID }, receipt, "receipt"); err != nil {
				return false, err
			}
		}
	}

	for _, legacyTombstone := range state.Tombstones {
		deletion := CapabilityDeletion{ObjectKind: legacyTombstone.ArtifactKind.String(), ObjectID: legacyTombstone.SourceID, Revision: legacyTombstone.SourceRevision}
		operationID := ""
		if legacyTombstone.OperationID != "" {
			var ok bool
			operationID, ok = operationIDs[legacyTombstone.OperationID]
			if !ok {
				return false, fmt.Errorf("legacy tombstone %q references an unmigrated operation", legacyTombstone.ID)
			}
		}
		tombstone := CapabilityTombstone{ID: capabilityTombstoneID(CollaborationCapability, legacyTombstone.BindingID, deletion), Capability: CollaborationCapability, BindingID: legacyTombstone.BindingID, Deletion: deletion, RemoteID: legacyTombstone.RemoteID, OperationID: operationID, State: legacyTombstone.State, CreatedAt: legacyTombstone.CreatedAt, AcknowledgedAt: legacyTombstone.AcknowledgedAt}
		if err := addExact(&state.CapabilityTombstones, func(value CapabilityTombstone) string { return value.ID }, tombstone, "tombstone"); err != nil {
			return false, err
		}
	}

	for i := range state.Merges {
		if migrated, ok := inboxIDs[state.Merges[i].InboxEventID]; ok {
			state.Merges[i].InboxEventID = migrated
		}
	}
	for i := range state.Conflicts {
		if migrated, ok := inboxIDs[state.Conflicts[i].InboxEventID]; ok {
			state.Conflicts[i].InboxEventID = migrated
		}
	}

	legacyCheckpoint := map[string]bool{}
	for _, binding := range state.Bindings {
		legacyCheckpoint[binding.Binding.ID] = true
	}
	checkpoints := state.Checkpoints[:0]
	for _, checkpoint := range state.Checkpoints {
		if !legacyCheckpoint[checkpoint.BindingID] {
			checkpoints = append(checkpoints, checkpoint)
		}
	}
	state.Checkpoints = checkpoints
	state.Bindings = nil
	state.Outbox = nil
	state.Inbox = nil
	state.Tombstones = nil
	state.SchemaVersion = OperationsStoreSchemaVersion
	return true, nil
}

func legacyRuntimeBinding(state OperationsState, id string) (RuntimeBinding, bool) {
	for _, binding := range state.Bindings {
		if binding.Binding.ID == id {
			return binding, true
		}
	}
	return RuntimeBinding{}, false
}
