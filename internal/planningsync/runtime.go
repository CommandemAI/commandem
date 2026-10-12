package planningsync

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/privacy"
)

const RuntimeCapability = "planning"

type BindingSetup struct {
	Binding      Binding                        `json:"binding"`
	Capabilities Capabilities                   `json:"capabilities"`
	Credential   collabsync.CredentialReference `json:"credential"`
	SyncPosture  SyncPosture                    `json:"sync_posture"`
	PrivacyMode  privacy.Mode                   `json:"privacy_mode,omitempty"`
}

type SaveBindingRequest struct {
	SchemaVersion int          `json:"schema_version"`
	Setup         BindingSetup `json:"setup"`
}

type ReviewedEnvelope struct {
	SchemaVersion int            `json:"schema_version"`
	Preview       Preview        `json:"preview"`
	Review        OutboundReview `json:"review"`
}

// ValidateReviewedEnvelope is the provider-adapter boundary for the exact
// bytes persisted by the shared operations runtime. It revalidates both the
// projection self-digest and the larger human/privacy review proof; adapters
// must not re-project local source state after approval.
func ValidateReviewedEnvelope(envelope ReviewedEnvelope, previewDigest, reviewDigest string) error {
	if err := ValidateSurfaceSchema(envelope.SchemaVersion); err != nil {
		return err
	}
	if err := ValidatePreviewIntegrity(envelope.Preview); err != nil {
		return err
	}
	if envelope.Preview.Digest != previewDigest {
		return errors.New("durable preview digest does not match reviewed planning payload")
	}
	if !envelope.Review.Allowed {
		return errors.New("reviewed planning payload is denied")
	}
	if err := VerifyOutboundApproval(envelope.Review, reviewDigest); err != nil {
		return err
	}
	if err := reviewMatchesPreview(envelope.Review, envelope.Preview); err != nil {
		return err
	}
	return nil
}

type SaveReviewRequest struct {
	SchemaVersion  int            `json:"schema_version"`
	Preview        Preview        `json:"preview"`
	Review         OutboundReview `json:"review"`
	ApprovedDigest string         `json:"approved_digest"`
}

type EnqueueReviewRequest struct {
	SchemaVersion  int    `json:"schema_version"`
	ReviewID       string `json:"review_id"`
	ApprovedDigest string `json:"approved_digest"`
}

type Runtime struct {
	Operations *collabsync.OperationsStore

	// PollHealth, when set, supplies the separate read-only Mission poll
	// health ledger (missionpollhealth.go) that Snapshot folds into
	// ConnectionHealth. Left nil by NewRuntime -- and therefore by every
	// test building a Runtime over an injected tmp-dir OperationsStore --
	// so a hermetic test never touches the real support directory by
	// constructing a Runtime at all; only DefaultRuntime wires in the real
	// ledger loader, matching how collabsync.DefaultOperationsStore (not
	// NewRuntime) is the one place support.Path appears for the operations
	// store itself.
	PollHealth func() []MissionPollHealthObservation
}

func NewRuntime(operations *collabsync.OperationsStore) *Runtime {
	return &Runtime{Operations: operations}
}

func DefaultRuntime() *Runtime {
	runtime := NewRuntime(collabsync.DefaultOperationsStore())
	runtime.PollHealth = LoadMissionPollHealthObservations
	return runtime
}

func (r *Runtime) validate() error {
	if r == nil || r.Operations == nil {
		return errors.New("shared Connections operations store is required")
	}
	return nil
}

// SaveBinding installs Planning as one capability of the shared Connections
// runtime. Local-only and Incognito modes cannot create durable bindings.
func (r *Runtime) SaveBinding(setup BindingSetup) (collabsync.CapabilityBinding, error) {
	if err := r.validate(); err != nil {
		return collabsync.CapabilityBinding{}, err
	}
	if err := ValidateBinding(setup.Binding); err != nil {
		return collabsync.CapabilityBinding{}, err
	}
	if err := ValidateCapabilities(setup.Capabilities); err != nil {
		return collabsync.CapabilityBinding{}, err
	}
	if setup.Capabilities.Provider != setup.Binding.Connection.Provider {
		return collabsync.CapabilityBinding{}, errors.New("planning capabilities do not belong to the binding provider")
	}
	if EffectiveSyncPosture(setup.SyncPosture) != SyncPostureBound {
		return collabsync.CapabilityBinding{}, errors.New("planning binding setup requires explicit bound posture")
	}
	mode, err := privacy.ParseMode(string(setup.PrivacyMode))
	if err != nil {
		return collabsync.CapabilityBinding{}, err
	}
	if mode == privacy.ModeIncognito {
		return collabsync.CapabilityBinding{}, errors.New("Incognito refuses durable synchronization setup")
	}
	contract, err := json.Marshal(setup.Binding)
	if err != nil {
		return collabsync.CapabilityBinding{}, fmt.Errorf("encode planning binding: %w", err)
	}
	stored := collabsync.CapabilityBinding{
		ID: setup.Binding.ID, Capability: RuntimeCapability,
		Provider: setup.Binding.Connection.Provider, Account: setup.Binding.Connection.Account,
		Profile: setup.Binding.Connection.Profile, LocalProject: setup.Binding.LocalProject,
		RemoteContainer: setup.Binding.RemoteContainer, Direction: string(setup.Binding.Direction),
		Authority: string(setup.Binding.Authority), MappingVersion: setup.Binding.Mapping.Version,
		PushEnabled:        setup.Binding.Direction != DirectionImport,
		PullEnabled:        setup.Binding.Direction != DirectionExport,
		CapabilityRevision: setup.Capabilities.EvidenceRevision, Credential: setup.Credential,
		Contract: contract,
	}
	if err := r.Operations.SaveCapabilityBinding(stored); err != nil {
		return collabsync.CapabilityBinding{}, err
	}
	state, _, err := r.Operations.Load()
	if err != nil {
		return collabsync.CapabilityBinding{}, err
	}
	for _, binding := range state.CapabilityBindings {
		if binding.Capability == RuntimeCapability && binding.ID == setup.Binding.ID {
			return binding, nil
		}
	}
	return collabsync.CapabilityBinding{}, errors.New("saved planning binding was not found")
}

func (r *Runtime) SaveOutboundReview(request SaveReviewRequest) (collabsync.CapabilityReview, bool, error) {
	if err := r.validate(); err != nil {
		return collabsync.CapabilityReview{}, false, err
	}
	if err := ValidateSurfaceSchema(request.SchemaVersion); err != nil {
		return collabsync.CapabilityReview{}, false, err
	}
	if err := VerifyOutboundApproval(request.Review, request.ApprovedDigest); err != nil {
		return collabsync.CapabilityReview{}, false, err
	}
	if err := ValidatePreviewIntegrity(request.Preview); err != nil {
		return collabsync.CapabilityReview{}, false, err
	}
	if err := reviewMatchesPreview(request.Review, request.Preview); err != nil {
		return collabsync.CapabilityReview{}, false, err
	}
	state, _, err := r.Operations.Load()
	if err != nil {
		return collabsync.CapabilityReview{}, false, err
	}
	var binding collabsync.CapabilityBinding
	for _, candidate := range state.CapabilityBindings {
		if candidate.Capability == RuntimeCapability && candidate.ID == request.Preview.BindingID {
			binding = candidate
			break
		}
	}
	if binding.ID == "" {
		return collabsync.CapabilityReview{}, false, fmt.Errorf("planning binding %q not found", request.Preview.BindingID)
	}
	if binding.Provider != request.Preview.Connection.Provider || binding.Account != request.Preview.Connection.Account || binding.Profile != request.Preview.Connection.Profile || binding.RemoteContainer != request.Preview.RemoteContainer || binding.MappingVersion != request.Preview.MappingVersion || binding.CapabilityRevision != request.Preview.CapabilityEvidence {
		return collabsync.CapabilityReview{}, false, errors.New("outbound review no longer matches the durable planning binding")
	}
	envelope, err := json.Marshal(ReviewedEnvelope{SchemaVersion: SurfaceSchemaVersion, Preview: request.Preview, Review: request.Review})
	if err != nil {
		return collabsync.CapabilityReview{}, false, fmt.Errorf("encode planning review: %w", err)
	}
	var deletion *collabsync.CapabilityDeletion
	if request.Preview.Operation == OperationDelete {
		deletion = &collabsync.CapabilityDeletion{ObjectKind: string(request.Preview.Source.Kind), ObjectID: request.Preview.Source.ID, Revision: request.Preview.SourceRevision}
	}
	return r.Operations.SaveCapabilityReview(collabsync.CapabilityReview{
		Capability: RuntimeCapability, BindingID: binding.ID, BindingDigest: binding.ContractDigest,
		CapabilityRevision: binding.CapabilityRevision, PreviewDigest: request.Preview.Digest,
		ApprovalDigest: request.ApprovedDigest, Payload: envelope, Deletion: deletion,
	})
}

func (r *Runtime) EnqueueOutbound(request EnqueueReviewRequest) (collabsync.CapabilityOperation, bool, error) {
	if err := r.validate(); err != nil {
		return collabsync.CapabilityOperation{}, false, err
	}
	if err := ValidateSurfaceSchema(request.SchemaVersion); err != nil {
		return collabsync.CapabilityOperation{}, false, err
	}
	if strings.TrimSpace(request.ReviewID) == "" || strings.TrimSpace(request.ApprovedDigest) == "" {
		return collabsync.CapabilityOperation{}, false, errors.New("review id and approved digest are required")
	}
	return r.Operations.ConsumeCapabilityReview(RuntimeCapability, request.ReviewID, request.ApprovedDigest)
}

func reviewMatchesPreview(review OutboundReview, preview Preview) error {
	if review.BindingID != preview.BindingID || review.Source != preview.Source || review.SourceRevision != preview.SourceRevision || review.Operation != preview.Operation || !sameRemoteObject(review.RemoteObject, preview.RemoteObject) || review.PreviewDigest != preview.Digest || review.Audience.Provider != preview.Connection.Provider || review.Audience.Account != preview.Connection.Account || review.Audience.Profile != preview.Connection.Profile || review.Audience.RemoteContainer != preview.RemoteContainer || review.Direction != preview.Direction || review.Authority != preview.Authority || review.MappingVersion != preview.MappingVersion || review.CapabilityEvidence != preview.CapabilityEvidence || review.PrivateResources != preview.PrivateResources {
		return errors.New("outbound review identity does not match the planning preview")
	}
	if !sameFieldWrites(review.Writes, preview.Writes) {
		return errors.New("outbound review field writes do not match the planning preview")
	}
	if !sameRelationWrites(review.Relations, preview.Relations) {
		return errors.New("outbound review relation writes do not match the planning preview")
	}
	return nil
}

func sameRemoteObject(left, right *RemoteObjectRef) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return *left == *right
}

func sameFieldWrites(left, right []FieldWrite) bool {
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}
	return true
}

func sameRelationWrites(left, right []RelationWrite) bool {
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}
	return true
}

func (r *Runtime) Snapshot() (SurfaceSnapshot, error) {
	if err := r.validate(); err != nil {
		return SurfaceSnapshot{}, err
	}
	state, _, err := r.Operations.Load()
	if err != nil {
		return SurfaceSnapshot{}, err
	}
	snapshot := runtimeContractSnapshot()
	for _, stored := range state.CapabilityBindings {
		if stored.Capability != RuntimeCapability {
			continue
		}
		var binding Binding
		if err := json.Unmarshal(stored.Contract, &binding); err != nil {
			return SurfaceSnapshot{}, fmt.Errorf("decode durable planning binding %q: %w", stored.ID, err)
		}
		record := BindingRecord{Binding: binding, Enabled: true}
		if binding.RemoteObject != nil {
			record.RemoteID = binding.RemoteObject.RemoteID
		}
		snapshot.Bindings = append(snapshot.Bindings, record)
	}
	for _, stored := range state.CapabilityOutbox {
		if stored.Capability != RuntimeCapability {
			continue
		}
		var envelope ReviewedEnvelope
		if err := json.Unmarshal(stored.Payload, &envelope); err != nil {
			return SurfaceSnapshot{}, fmt.Errorf("decode durable planning operation %q: %w", stored.ID, err)
		}
		status := OperationQueued
		switch stored.State {
		case collabsync.DeliveryExecuting:
			status = OperationRunning
		case collabsync.DeliveryDone:
			status = OperationSucceeded
		case collabsync.DeliveryFailed:
			status = OperationFailed
		}
		source := envelope.Preview.Source
		snapshot.Operations = append(snapshot.Operations, OperationDraft{SchemaVersion: SurfaceSchemaVersion, Action: SurfaceApply, Status: status, BindingID: stored.BindingID, Connection: envelope.Preview.Connection, Source: &source, SourceRevision: envelope.Preview.SourceRevision, PreviewDigest: stored.PreviewDigest, RemoteContainer: envelope.Preview.RemoteContainer, RemoteObject: cloneRemoteObject(envelope.Preview.RemoteObject), MappingVersion: envelope.Preview.MappingVersion})
	}
	health, err := r.Operations.CapabilityHealth(RuntimeCapability)
	if err != nil {
		return SurfaceSnapshot{}, err
	}
	for _, item := range health {
		snapshot.Health = append(snapshot.Health, HealthRecord{Account: healthBindingAccount(state.CapabilityBindings, item.BindingID), Profile: healthBindingProfile(state.CapabilityBindings, item.BindingID), BindingID: item.BindingID, State: item.State, CheckedAt: item.UpdatedAt.UTC().Format(timeLayout), Detail: healthDetail(item)})
	}
	var pollObservations []MissionPollHealthObservation
	if r.PollHealth != nil {
		pollObservations = r.PollHealth()
	}
	snapshot.ConnectionHealth = healthConnections(state.CapabilityBindings, health, state.CapabilityOutbox, pollObservations)
	for _, stored := range state.CapabilityConflicts {
		if stored.Capability != RuntimeCapability {
			continue
		}
		snapshot.Conflicts = append(snapshot.Conflicts, ConflictRecord{ID: stored.ID, BindingID: stored.BindingID, Source: ObjectRef{ID: stored.ObjectID}, Field: Field(stored.Field), BaseRevision: stored.BaseRevision, LocalRevision: stored.LocalRevision, RemoteRevision: stored.RemoteRevision, State: stored.State})
	}
	for _, stored := range state.CapabilityReceipts {
		if stored.Capability != RuntimeCapability {
			continue
		}
		snapshot.Receipts = append(snapshot.Receipts, ReceiptRecord{ID: stored.ID, BindingID: stored.BindingID, Action: SurfaceApply, Status: stored.Status, PreviewDigest: stored.PreviewDigest, RemoteRevision: stored.RemoteRevision, At: stored.At.UTC().Format(timeLayout)})
	}
	return snapshot, nil
}

const timeLayout = "2006-01-02T15:04:05.999999999Z07:00"

func healthDetail(item collabsync.CapabilityHealth) string {
	return fmt.Sprintf("queued=%d retrying=%d failed=%d inbox=%d conflicts=%d", item.Queued, item.Retrying, item.Failed, item.PendingInbox, item.PendingConflicts)
}
