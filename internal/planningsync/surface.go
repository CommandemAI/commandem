package planningsync

import (
	"fmt"
)

// SurfaceSchemaVersion versions the provider-neutral CLI and Swift-facing
// Planning Sync envelope. It is separate from provider capability revisions:
// this version changes only when a consumer-visible field is removed, renamed,
// or changes meaning.
const SurfaceSchemaVersion = 1

// SurfaceAction is one provider-neutral Planning Sync operation. Provider
// names never appear in this vocabulary; adapters supply capability data.
type SurfaceAction string

const (
	SurfaceBindings  SurfaceAction = "bindings"
	SurfacePreview   SurfaceAction = "preview"
	SurfaceApply     SurfaceAction = "apply"
	SurfacePull      SurfaceAction = "pull"
	SurfaceHealth    SurfaceAction = "health"
	SurfaceConflicts SurfaceAction = "conflicts"
	SurfaceReceipts  SurfaceAction = "receipts"
)

// Availability makes partial implementation visible to every consumer. A
// false value must remain false until the shared Mission 609 runtime supplies
// the durable store/transport behind that action.
type Availability struct {
	Action    SurfaceAction `json:"action"`
	Available bool          `json:"available"`
	Reason    string        `json:"reason,omitempty"`
}

// BindingRecord is the stable, provider-neutral binding representation used by
// CLI and UI consumers once the shared Connections store is attached.
type BindingRecord struct {
	Binding        Binding `json:"binding"`
	Enabled        bool    `json:"enabled"`
	RemoteID       string  `json:"remote_id,omitempty"`
	RemoteRevision string  `json:"remote_revision,omitempty"`
	LastSyncAt     string  `json:"last_sync_at,omitempty"`
}

// OperationStatus is intentionally transport-neutral.
type OperationStatus string

const (
	OperationPrepared  OperationStatus = "prepared"
	OperationQueued    OperationStatus = "queued"
	OperationRunning   OperationStatus = "running"
	OperationSucceeded OperationStatus = "succeeded"
	OperationFailed    OperationStatus = "failed"
)

// OperationDraft is the immutable hand-off from reviewed planning data to the
// shared Connections runtime. Preparing a draft performs no provider I/O and
// writes no state.
type OperationDraft struct {
	SchemaVersion   int              `json:"schema_version"`
	Action          SurfaceAction    `json:"action"`
	Status          OperationStatus  `json:"status"`
	BindingID       string           `json:"binding_id"`
	Connection      ConnectionRef    `json:"connection"`
	Source          *ObjectRef       `json:"source,omitempty"`
	SourceRevision  string           `json:"source_revision,omitempty"`
	PreviewDigest   string           `json:"preview_digest,omitempty"`
	RemoteContainer string           `json:"remote_container"`
	RemoteObject    *RemoteObjectRef `json:"remote_object,omitempty"`
	MappingVersion  string           `json:"mapping_version"`
}

// PreviewRequest is the CLI/UI input for the pure projection planner.
type PreviewRequest struct {
	SchemaVersion int            `json:"schema_version"`
	Source        PlanningObject `json:"source"`
	Binding       Binding        `json:"binding"`
	Capabilities  Capabilities   `json:"capabilities"`
	Operation     Operation      `json:"operation"`
}

// ApplyRequest binds an exact reviewed preview to its separately supplied
// approval digest. Keeping both values prevents a caller from treating the
// preview's self-declared digest as approval.
type ApplyRequest struct {
	SchemaVersion  int     `json:"schema_version"`
	Preview        Preview `json:"preview"`
	ApprovedDigest string  `json:"approved_digest"`
}

// PullRequest is the provider-neutral input to inbound preflight.
type PullRequest struct {
	SchemaVersion int     `json:"schema_version"`
	Binding       Binding `json:"binding"`
}

// ValidateSurfaceSchema refuses future request shapes on write-like preflight
// paths. Readers may continue to tolerate additive response fields.
func ValidateSurfaceSchema(version int) error {
	if version != SurfaceSchemaVersion {
		return fmt.Errorf("unsupported planning sync schema version %d", version)
	}
	return nil
}

// HealthRecord is one binding-scoped operational health result. Detail is
// content-free diagnostic text; credentials and provider payloads do not
// belong in this contract.
type HealthRecord struct {
	Account   string `json:"account,omitempty"`
	Profile   string `json:"profile,omitempty"`
	BindingID string `json:"binding_id"`
	State     string `json:"state"`
	CheckedAt string `json:"checked_at,omitempty"`
	Detail    string `json:"detail,omitempty"`
}

// ConnectionHealthRecord aggregates content-free health for one provider/account/Profile.
// Profile is part of the identity so a revoked login cannot affect another Profile.
type ConnectionHealthRecord struct {
	Provider         string   `json:"provider"`
	Account          string   `json:"account"`
	Profile          string   `json:"profile"`
	Bindings         int      `json:"bindings"`
	State            string   `json:"state"`
	RateLimitedUntil string   `json:"rate_limited_until,omitempty"`
	FailureCodes     []string `json:"failure_codes"`
}

// ConflictRecord names the identity and revisions of a field-level conflict.
// Values themselves stay in the reviewed conflict payload owned by the shared
// runtime rather than this index surface.
type ConflictRecord struct {
	ID             string    `json:"id"`
	BindingID      string    `json:"binding_id"`
	Source         ObjectRef `json:"source"`
	Field          Field     `json:"field,omitempty"`
	BaseRevision   string    `json:"base_revision"`
	LocalRevision  string    `json:"local_revision"`
	RemoteRevision string    `json:"remote_revision"`
	State          string    `json:"state"`
}

// ReceiptRecord is a content-free causal index. The durable shared receipt may
// retain more transport evidence, but CLI/UI lists need only these identifiers.
type ReceiptRecord struct {
	ID             string        `json:"id"`
	BindingID      string        `json:"binding_id"`
	Action         SurfaceAction `json:"action"`
	Status         string        `json:"status"`
	Source         *ObjectRef    `json:"source,omitempty"`
	SourceRevision string        `json:"source_revision,omitempty"`
	PreviewDigest  string        `json:"preview_digest,omitempty"`
	RemoteRevision string        `json:"remote_revision,omitempty"`
	At             string        `json:"at"`
}

// SurfaceSnapshot is the additive JSON boundary for Planning Sync operations.
// Slices are always non-nil so JSON consumers receive [] rather than null.
type SurfaceSnapshot struct {
	SchemaVersion    int                      `json:"schema_version"`
	Capability       string                   `json:"capability"`
	Availability     []Availability           `json:"availability"`
	Bindings         []BindingRecord          `json:"bindings"`
	Previews         []Preview                `json:"previews"`
	Operations       []OperationDraft         `json:"operations"`
	Health           []HealthRecord           `json:"health"`
	Conflicts        []ConflictRecord         `json:"conflicts"`
	Receipts         []ReceiptRecord          `json:"receipts"`
	ConnectionHealth []ConnectionHealthRecord `json:"connection_health"`
}

// ContractSnapshot reports the pure-contract boundary for consumers that have
// not attached an OperationsStore. Runtime.Snapshot reports the live shared
// Connections boundary.
func ContractSnapshot() SurfaceSnapshot {
	runtimeReason := "shared Connections runtime is not attached"
	return SurfaceSnapshot{
		SchemaVersion: SurfaceSchemaVersion,
		Capability:    "planning_sync",
		Availability: []Availability{
			{Action: SurfaceBindings, Available: false, Reason: runtimeReason},
			{Action: SurfacePreview, Available: true},
			{Action: SurfaceApply, Available: false, Reason: runtimeReason + "; preflight only"},
			{Action: SurfacePull, Available: false, Reason: runtimeReason + "; preflight only"},
			{Action: SurfaceHealth, Available: false, Reason: runtimeReason},
			{Action: SurfaceConflicts, Available: false, Reason: runtimeReason},
			{Action: SurfaceReceipts, Available: false, Reason: runtimeReason},
		},
		Bindings:         []BindingRecord{},
		Previews:         []Preview{},
		Operations:       []OperationDraft{},
		Health:           []HealthRecord{},
		ConnectionHealth: []ConnectionHealthRecord{},
		Conflicts:        []ConflictRecord{},
		Receipts:         []ReceiptRecord{},
	}
}

// runtimeContractSnapshot is the truthful store-backed boundary. Provider
// setup and transport remain adapter responsibilities, while all seven
// provider-neutral surfaces are backed by the shared Connections state.
func runtimeContractSnapshot() SurfaceSnapshot {
	return SurfaceSnapshot{
		SchemaVersion: SurfaceSchemaVersion,
		Capability:    "planning_sync",
		Availability: []Availability{
			{Action: SurfaceBindings, Available: true},
			{Action: SurfacePreview, Available: true},
			{Action: SurfaceApply, Available: true},
			{Action: SurfacePull, Available: true},
			{Action: SurfaceHealth, Available: true},
			{Action: SurfaceConflicts, Available: true},
			{Action: SurfaceReceipts, Available: true},
		},
		Bindings:         []BindingRecord{},
		Previews:         []Preview{},
		Operations:       []OperationDraft{},
		Health:           []HealthRecord{},
		ConnectionHealth: []ConnectionHealthRecord{},
		Conflicts:        []ConflictRecord{},
		Receipts:         []ReceiptRecord{},
	}
}

// PrepareApply verifies that a human-approved digest still identifies the
// exact preview, then emits the immutable operation the shared outbox may
// enqueue. It deliberately performs no provider I/O and writes no state.
func PrepareApply(preview Preview, approvedDigest string) (OperationDraft, error) {
	if err := VerifyApprovalDigest(preview, approvedDigest); err != nil {
		return OperationDraft{}, err
	}
	source := preview.Source
	return OperationDraft{
		SchemaVersion:   SurfaceSchemaVersion,
		Action:          SurfaceApply,
		Status:          OperationPrepared,
		BindingID:       preview.BindingID,
		Connection:      preview.Connection,
		Source:          &source,
		SourceRevision:  preview.SourceRevision,
		PreviewDigest:   preview.Digest,
		RemoteContainer: preview.RemoteContainer,
		RemoteObject:    cloneRemoteObject(preview.RemoteObject),
		MappingVersion:  preview.MappingVersion,
	}, nil
}

// PreparePull validates direction and binding identity before the shared inbox
// requests remote changes. It is a preflight only, not a provider request.
func PreparePull(binding Binding) (OperationDraft, error) {
	if err := ValidateBinding(binding); err != nil {
		return OperationDraft{}, err
	}
	if binding.Direction == DirectionExport {
		return OperationDraft{}, fmt.Errorf("binding %q is export-only; inbound pull is refused", binding.ID)
	}
	return OperationDraft{
		SchemaVersion:   SurfaceSchemaVersion,
		Action:          SurfacePull,
		Status:          OperationPrepared,
		BindingID:       binding.ID,
		Connection:      binding.Connection,
		RemoteContainer: binding.RemoteContainer,
		RemoteObject:    cloneRemoteObject(binding.RemoteObject),
		MappingVersion:  binding.Mapping.Version,
	}, nil
}
