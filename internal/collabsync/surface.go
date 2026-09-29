package collabsync

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

const CollaborationSurfaceSchemaVersion = 1

type SurfaceAction string

const (
	SurfaceContract    SurfaceAction = "contract"
	SurfaceAdapters    SurfaceAction = "adapters"
	SurfaceBindings    SurfaceAction = "bindings"
	SurfacePreview     SurfaceAction = "preview"
	SurfaceApply       SurfaceAction = "apply"
	SurfacePull        SurfaceAction = "pull"
	SurfaceHealth      SurfaceAction = "health"
	SurfaceConflicts   SurfaceAction = "conflicts"
	SurfaceReceipts    SurfaceAction = "receipts"
	SurfaceConformance SurfaceAction = "conformance"
)

type SurfaceAvailability struct {
	Action    SurfaceAction `json:"action"`
	Available bool          `json:"available"`
	Reason    string        `json:"reason,omitempty"`
}

type AdapterStatus string

const (
	AdapterReference AdapterStatus = "reference"
	AdapterTestOnly  AdapterStatus = "test_only"
)

type AdapterRecord struct {
	ID           string        `json:"id"`
	Label        string        `json:"label"`
	Status       AdapterStatus `json:"status"`
	Network      bool          `json:"network"`
	TestOnly     bool          `json:"test_only"`
	Credential   string        `json:"credential"`
	Conformance  string        `json:"conformance"`
	Capabilities Capabilities  `json:"capabilities"`
	Limitations  []string      `json:"limitations"`
}

// SurfacePrivacy keeps product privacy copy bound to the same authoritative
// read contract as adapter availability. These invariants come from the shared
// privacy gate; the desktop must not infer them from an adapter label.
type SurfacePrivacy struct {
	ContentFree              bool `json:"content_free"`
	LocalOnlyDefault         bool `json:"local_only_default"`
	IncognitoNoPersistNoSync bool `json:"incognito_no_persist_no_sync"`
	OutboundReviewRequired   bool `json:"outbound_review_required"`
}

type SurfaceBindingRecord struct {
	Binding              Binding `json:"binding"`
	CapabilityRevision   string  `json:"capability_revision"`
	CredentialConfigured bool    `json:"credential_configured"`
	CreatedAt            string  `json:"created_at"`
	UpdatedAt            string  `json:"updated_at"`
}

type SurfaceSourceRef struct {
	Kind       ArtifactKind `json:"kind"`
	ID         string       `json:"id"`
	Revision   string       `json:"revision"`
	Target     TargetRef    `json:"target"`
	Tombstone  bool         `json:"tombstone"`
	Visibility Visibility   `json:"visibility"`
}

type SurfaceOperationRecord struct {
	ID             string           `json:"id"`
	BindingID      string           `json:"binding_id"`
	State          DeliveryState    `json:"state"`
	Attempts       int              `json:"attempts"`
	Source         SurfaceSourceRef `json:"source"`
	Action         Operation        `json:"action"`
	PreviewDigest  string           `json:"preview_digest"`
	ReviewDigest   string           `json:"review_digest"`
	FailureCode    string           `json:"failure_code,omitempty"`
	RemoteID       string           `json:"remote_id,omitempty"`
	RemoteRevision string           `json:"remote_revision,omitempty"`
	NextAttemptAt  string           `json:"next_attempt_at,omitempty"`
	UpdatedAt      string           `json:"updated_at"`
}

type SurfaceInboxRecord struct {
	ID             string           `json:"id"`
	BindingID      string           `json:"binding_id"`
	EventID        string           `json:"event_id"`
	State          InboxState       `json:"state"`
	Source         SurfaceSourceRef `json:"source"`
	RemoteID       string           `json:"remote_id"`
	RemoteRevision string           `json:"remote_revision"`
	ReceivedAt     string           `json:"received_at"`
}

type SurfaceHealthRecord struct {
	BindingID                   string `json:"binding_id"`
	State                       string `json:"state"`
	Queued                      int    `json:"queued"`
	Retrying                    int    `json:"retrying"`
	Failed                      int    `json:"failed"`
	PendingInbox                int    `json:"pending_inbox"`
	PendingConflicts            int    `json:"pending_conflicts"`
	RateLimitedUntil            string `json:"rate_limited_until,omitempty"`
	UpdatedAt                   string `json:"updated_at"`
	WatcherState                string `json:"watcher_state,omitempty"`
	WatcherLastReconciliationAt string `json:"watcher_last_reconciliation_at,omitempty"`
	WatcherFailureCode          string `json:"watcher_failure_code,omitempty"`
}

type SurfaceConflictRecord struct {
	ID             string       `json:"id"`
	BindingID      string       `json:"binding_id"`
	Kind           ArtifactKind `json:"kind"`
	ObjectID       string       `json:"object_id"`
	Field          string       `json:"field,omitempty"`
	BaseRevision   string       `json:"base_revision,omitempty"`
	LocalRevision  string       `json:"local_revision"`
	RemoteRevision string       `json:"remote_revision"`
	State          string       `json:"state"`
	CreatedAt      string       `json:"created_at"`
}

type SurfaceReceiptRecord struct {
	ID             string           `json:"id"`
	BindingID      string           `json:"binding_id"`
	OperationID    string           `json:"operation_id,omitempty"`
	InboxEventID   string           `json:"inbox_event_id,omitempty"`
	Status         string           `json:"status"`
	PreviewDigest  string           `json:"preview_digest,omitempty"`
	ReviewDigest   string           `json:"review_digest,omitempty"`
	RemoteID       string           `json:"remote_id,omitempty"`
	RemoteRevision string           `json:"remote_revision,omitempty"`
	FailureCode    string           `json:"failure_code,omitempty"`
	Audit          *CapabilityAudit `json:"audit,omitempty"`
	At             string           `json:"at"`
}

type SurfaceTombstoneRecord struct {
	ID             string             `json:"id"`
	BindingID      string             `json:"binding_id"`
	Deletion       CapabilityDeletion `json:"deletion"`
	RemoteID       string             `json:"remote_id,omitempty"`
	State          TombstoneState     `json:"state"`
	CreatedAt      string             `json:"created_at"`
	AcknowledgedAt string             `json:"acknowledged_at,omitempty"`
}

// CollaborationSurfaceSnapshot is the provider-neutral JSON read contract.
// It deliberately excludes bodies, titles, filenames, credential references,
// reviewed payloads, and idempotency keys. Every collection stays an array.
type CollaborationSurfaceSnapshot struct {
	SchemaVersion int                      `json:"schema_version"`
	Capability    string                   `json:"capability"`
	Availability  []SurfaceAvailability    `json:"availability"`
	Privacy       SurfacePrivacy           `json:"privacy"`
	Adapters      []AdapterRecord          `json:"adapters"`
	Bindings      []SurfaceBindingRecord   `json:"bindings"`
	Operations    []SurfaceOperationRecord `json:"operations"`
	Inbox         []SurfaceInboxRecord     `json:"inbox"`
	Health        []SurfaceHealthRecord    `json:"health"`
	Conflicts     []SurfaceConflictRecord  `json:"conflicts"`
	Receipts      []SurfaceReceiptRecord   `json:"receipts"`
	Tombstones    []SurfaceTombstoneRecord `json:"tombstones"`
	Open          []ConformanceGap         `json:"open"`
}

func CollaborationContractSnapshot() CollaborationSurfaceSnapshot {
	return CollaborationSurfaceSnapshot{
		SchemaVersion: CollaborationSurfaceSchemaVersion,
		Capability:    CollaborationCapability,
		Availability: []SurfaceAvailability{
			{Action: SurfaceAdapters, Available: true},
			{Action: SurfaceBindings, Available: true},
			{Action: SurfacePreview, Available: true},
			{Action: SurfaceApply, Available: true},
			{Action: SurfacePull, Available: true},
			{Action: SurfaceHealth, Available: true},
			{Action: SurfaceConflicts, Available: true},
			{Action: SurfaceReceipts, Available: true},
			{Action: SurfaceConformance, Available: true},
		},
		Privacy: SurfacePrivacy{
			ContentFree: true, LocalOnlyDefault: true,
			IncognitoNoPersistNoSync: true, OutboundReviewRequired: true,
		},
		Adapters: []AdapterRecord{
			{
				ID: LocalMarkdownProvider, Label: "Local Markdown", Status: AdapterReference,
				Network: false, TestOnly: false, Credential: "none",
				Conformance:  "reviewed outbox plus typed pull round trip",
				Capabilities: LocalMarkdownCapabilities(),
				Limitations:  []string{"event-driven while commandem daemon is running", "current Markdown plus tombstones; no immutable remote revision history", "filesystem-owner permissions only"},
			},
			{
				ID: "adversarial_fake", Label: "Adversarial fake", Status: AdapterTestOnly,
				Network: false, TestOnly: true, Credential: "none",
				Conformance:  "deterministic reusable adapter suite",
				Capabilities: AdversarialFakeCapabilities(),
				Limitations:  []string{"test fixture only", "no external provider or live authorization"},
			},
		},
		Bindings: []SurfaceBindingRecord{}, Operations: []SurfaceOperationRecord{},
		Inbox: []SurfaceInboxRecord{}, Health: []SurfaceHealthRecord{},
		Conflicts: []SurfaceConflictRecord{}, Receipts: []SurfaceReceiptRecord{},
		Tombstones: []SurfaceTombstoneRecord{},
		Open: []ConformanceGap{
			{Name: "desktop_write_actions", Reason: "the CLI has reviewed Local Markdown preview/apply; desktop binding setup and write actions remain unavailable"},
			{Name: "live_provider_round_trip", Reason: "real providers require opt-in private-resource, credential-revocation, and API evidence"},
		},
	}
}

// CollaborationSurfaceFromState projects already validated operations state
// into the content-free consumer contract. The caller chooses how state is
// inspected so previews and diagnostics can use a genuinely read-only loader.
func CollaborationSurfaceFromState(state OperationsState, now time.Time) (CollaborationSurfaceSnapshot, error) {
	if state.SchemaVersion > OperationsStoreSchemaVersion {
		return CollaborationSurfaceSnapshot{}, fmt.Errorf("collaboration operations state uses future schema v%d", state.SchemaVersion)
	}
	snapshot := CollaborationContractSnapshot()
	bindings := map[string]CapabilityBinding{}
	for _, stored := range state.CapabilityBindings {
		if stored.Capability != CollaborationCapability {
			continue
		}
		var binding Binding
		if err := json.Unmarshal(stored.Contract, &binding); err != nil {
			return CollaborationSurfaceSnapshot{}, fmt.Errorf("decode collaboration binding %q: %w", stored.ID, err)
		}
		bindings[stored.ID] = stored
		snapshot.Bindings = append(snapshot.Bindings, SurfaceBindingRecord{Binding: binding, CapabilityRevision: stored.CapabilityRevision, CredentialConfigured: stored.Credential.Reference != "", CreatedAt: surfaceTime(stored.CreatedAt), UpdatedAt: surfaceTime(stored.UpdatedAt)})
	}
	for _, stored := range state.CapabilityOutbox {
		if stored.Capability != CollaborationCapability {
			continue
		}
		var preview Preview
		if err := json.Unmarshal(stored.Payload, &preview); err != nil {
			return CollaborationSurfaceSnapshot{}, fmt.Errorf("decode collaboration operation %q: %w", stored.ID, err)
		}
		record := SurfaceOperationRecord{ID: stored.ID, BindingID: stored.BindingID, State: stored.State, Attempts: stored.Attempts, Source: sourceRefFromPreview(preview), Action: preview.Operation, PreviewDigest: stored.PreviewDigest, ReviewDigest: stored.ReviewDigest, FailureCode: stored.LastFailureCode, NextAttemptAt: surfaceTime(stored.NextAttemptAt), UpdatedAt: surfaceTime(stored.UpdatedAt)}
		if stored.Result != nil {
			record.RemoteID, record.RemoteRevision = stored.Result.RemoteID, stored.Result.RemoteRevision
		}
		snapshot.Operations = append(snapshot.Operations, record)
	}
	for _, stored := range state.CapabilityInbox {
		if stored.Capability != CollaborationCapability {
			continue
		}
		var change RemoteChange
		if err := json.Unmarshal(stored.Payload, &change); err != nil {
			return CollaborationSurfaceSnapshot{}, fmt.Errorf("decode collaboration inbox %q: %w", stored.ID, err)
		}
		snapshot.Inbox = append(snapshot.Inbox, SurfaceInboxRecord{ID: stored.ID, BindingID: stored.BindingID, EventID: stored.EventID, State: stored.State, Source: sourceRef(change.Source), RemoteID: stored.RemoteID, RemoteRevision: stored.RemoteRevision, ReceivedAt: surfaceTime(stored.ReceivedAt)})
	}
	for _, stored := range state.Conflicts {
		snapshot.Conflicts = append(snapshot.Conflicts, SurfaceConflictRecord{ID: stored.ID, BindingID: stored.BindingID, Kind: ArtifactNote, ObjectID: stored.DocumentID, BaseRevision: stored.BaseRevision, LocalRevision: stored.LocalRevision, RemoteRevision: stored.RemoteRevision, State: string(stored.State), CreatedAt: surfaceTime(stored.CreatedAt)})
	}
	for _, stored := range state.CapabilityConflicts {
		if stored.Capability != CollaborationCapability {
			continue
		}
		snapshot.Conflicts = append(snapshot.Conflicts, SurfaceConflictRecord{ID: stored.ID, BindingID: stored.BindingID, ObjectID: stored.ObjectID, Field: stored.Field, BaseRevision: stored.BaseRevision, LocalRevision: stored.LocalRevision, RemoteRevision: stored.RemoteRevision, State: stored.State, CreatedAt: surfaceTime(stored.CreatedAt)})
	}
	for _, stored := range state.CapabilityReceipts {
		if stored.Capability != CollaborationCapability {
			continue
		}
		snapshot.Receipts = append(snapshot.Receipts, SurfaceReceiptRecord{ID: stored.ID, BindingID: stored.BindingID, OperationID: stored.OperationID, InboxEventID: stored.InboxEventID, Status: stored.Status, PreviewDigest: stored.PreviewDigest, ReviewDigest: stored.ReviewDigest, RemoteID: stored.RemoteID, RemoteRevision: stored.RemoteRevision, FailureCode: stored.FailureCode, Audit: cloneCapabilityAudit(stored.Audit), At: surfaceTime(stored.At)})
	}
	for _, stored := range state.CapabilityTombstones {
		if stored.Capability != CollaborationCapability {
			continue
		}
		snapshot.Tombstones = append(snapshot.Tombstones, SurfaceTombstoneRecord{ID: stored.ID, BindingID: stored.BindingID, Deletion: stored.Deletion, RemoteID: stored.RemoteID, State: stored.State, CreatedAt: surfaceTime(stored.CreatedAt), AcknowledgedAt: surfaceTime(stored.AcknowledgedAt)})
	}
	snapshot.Health = collaborationSurfaceHealth(state, bindings, now)
	sortCollaborationSurface(&snapshot)
	return snapshot, nil
}

func LoadCollaborationSurface(store *OperationsStore, now time.Time) (CollaborationSurfaceSnapshot, error) {
	if store == nil {
		return CollaborationSurfaceSnapshot{}, errors.New("collaboration operations store is required")
	}
	state, _, err := InspectOperationsState(store)
	if err != nil {
		return CollaborationSurfaceSnapshot{}, err
	}
	return CollaborationSurfaceFromState(state, now)
}

// LoadCollaborationSurfaceWithWatchHealth adds the daemon-owned watcher state
// to the existing provider-neutral read model. Watcher-health corruption never
// erases the collaboration catalog: configured Local Markdown pull bindings
// surface a fixed degraded code instead, without returning paths or accounts.
func LoadCollaborationSurfaceWithWatchHealth(store *OperationsStore, healthStore *LocalMarkdownWatchHealthStore, now time.Time) (CollaborationSurfaceSnapshot, error) {
	if store == nil {
		return CollaborationSurfaceSnapshot{}, errors.New("collaboration operations store is required")
	}
	state, _, err := InspectOperationsState(store)
	if err != nil {
		return CollaborationSurfaceSnapshot{}, err
	}
	snapshot, err := CollaborationSurfaceFromState(state, now)
	if err != nil {
		return CollaborationSurfaceSnapshot{}, err
	}
	records := map[string]LocalMarkdownWatchHealth{}
	healthUnavailable := healthStore == nil
	if healthStore != nil {
		records, err = healthStore.Load()
		healthUnavailable = err != nil
	}
	mergeLocalMarkdownWatchHealth(&snapshot, state, records, healthUnavailable, now)
	return snapshot, nil
}

func mergeLocalMarkdownWatchHealth(snapshot *CollaborationSurfaceSnapshot, state OperationsState, records map[string]LocalMarkdownWatchHealth, unavailable bool, now time.Time) {
	bindings := map[string]CapabilityBinding{}
	for _, binding := range state.CapabilityBindings {
		if binding.Capability == CollaborationCapability && binding.Provider == LocalMarkdownProvider && binding.PullEnabled {
			bindings[binding.ID] = binding
		}
	}
	for i := range snapshot.Health {
		health := &snapshot.Health[i]
		if _, ok := bindings[health.BindingID]; !ok {
			continue
		}
		collaborationState := health.State
		health.WatcherState = string(LocalMarkdownWatchDegraded)
		if health.State == "healthy" {
			health.State = "degraded"
		}
		if unavailable {
			health.WatcherFailureCode = "watcher_health_unavailable"
			continue
		}
		record, ok := records[health.BindingID]
		if !ok {
			health.WatcherFailureCode = "watcher_not_started"
			continue
		}
		health.WatcherLastReconciliationAt = record.LastReconciliationAt
		switch record.State {
		case LocalMarkdownWatchRunning:
			updated, err := time.Parse(time.RFC3339Nano, record.UpdatedAt)
			if err != nil || now.Sub(updated) > localMarkdownWatchStaleAfter {
				health.WatcherFailureCode = "watcher_stale"
				continue
			}
			health.WatcherState = string(LocalMarkdownWatchRunning)
			health.WatcherFailureCode = ""
			health.State = collaborationState
		case LocalMarkdownWatchDegraded:
			health.WatcherFailureCode = record.FailureCode
		case LocalMarkdownWatchStopped:
			health.WatcherFailureCode = "watcher_stopped"
		}
	}
}

func sourceRefFromPreview(preview Preview) SurfaceSourceRef {
	target := preview.Target
	target.DisplayPath = ""
	return SurfaceSourceRef{Kind: preview.SourceKind, ID: preview.SourceID, Revision: preview.SourceRevision, Target: target, Tombstone: preview.Operation == OperationDelete, Visibility: preview.Egress.Visibility}
}

func sourceRef(source Source) SurfaceSourceRef {
	target := source.Target
	target.DisplayPath = ""
	return SurfaceSourceRef{Kind: source.Kind, ID: source.ID, Revision: source.Revision, Target: target, Tombstone: source.Tombstone, Visibility: source.Visibility}
}

func collaborationSurfaceHealth(state OperationsState, bindings map[string]CapabilityBinding, now time.Time) []SurfaceHealthRecord {
	result := make([]SurfaceHealthRecord, 0, len(bindings))
	for id, binding := range bindings {
		health := SurfaceHealthRecord{BindingID: id, State: "healthy", UpdatedAt: surfaceTime(binding.UpdatedAt)}
		updated := binding.UpdatedAt
		for _, operation := range state.CapabilityOutbox {
			if operation.Capability != CollaborationCapability || operation.BindingID != id {
				continue
			}
			switch operation.State {
			case DeliveryQueued, DeliveryExecuting:
				health.Queued++
			case DeliveryRetry:
				health.Retrying++
			case DeliveryFailed:
				health.Failed++
			}
			if operation.UpdatedAt.After(updated) {
				updated = operation.UpdatedAt
			}
		}
		for _, event := range state.CapabilityInbox {
			if event.Capability == CollaborationCapability && event.BindingID == id && event.State == InboxPending {
				health.PendingInbox++
			}
		}
		for _, conflict := range state.Conflicts {
			if conflict.BindingID == id && conflict.State == ConflictPending {
				health.PendingConflicts++
			}
		}
		for _, conflict := range state.CapabilityConflicts {
			if conflict.Capability == CollaborationCapability && conflict.BindingID == id && conflict.State == "pending" {
				health.PendingConflicts++
			}
		}
		checkpoint := checkpointFor(state, capabilityCheckpointID(CollaborationCapability, id))
		health.RateLimitedUntil = surfaceTime(checkpoint.RateLimitedUntil)
		health.UpdatedAt = surfaceTime(updated)
		if health.Failed > 0 || health.PendingConflicts > 0 {
			health.State = "attention"
		} else if health.Retrying > 0 || checkpoint.RateLimitedUntil.After(now) {
			health.State = "degraded"
		}
		result = append(result, health)
	}
	return result
}

func sortCollaborationSurface(snapshot *CollaborationSurfaceSnapshot) {
	sort.Slice(snapshot.Adapters, func(i, j int) bool { return snapshot.Adapters[i].ID < snapshot.Adapters[j].ID })
	sort.Slice(snapshot.Bindings, func(i, j int) bool { return snapshot.Bindings[i].Binding.ID < snapshot.Bindings[j].Binding.ID })
	sort.Slice(snapshot.Operations, func(i, j int) bool { return snapshot.Operations[i].ID < snapshot.Operations[j].ID })
	sort.Slice(snapshot.Inbox, func(i, j int) bool { return snapshot.Inbox[i].ID < snapshot.Inbox[j].ID })
	sort.Slice(snapshot.Health, func(i, j int) bool { return snapshot.Health[i].BindingID < snapshot.Health[j].BindingID })
	sort.Slice(snapshot.Conflicts, func(i, j int) bool { return snapshot.Conflicts[i].ID < snapshot.Conflicts[j].ID })
	sort.Slice(snapshot.Receipts, func(i, j int) bool { return snapshot.Receipts[i].ID < snapshot.Receipts[j].ID })
	sort.Slice(snapshot.Tombstones, func(i, j int) bool { return snapshot.Tombstones[i].ID < snapshot.Tombstones[j].ID })
}

func surfaceTime(value time.Time) string {
	if value.IsZero() {
		return ""
	}
	return value.UTC().Format(time.RFC3339Nano)
}

func ValidateCollaborationSurface(snapshot CollaborationSurfaceSnapshot) error {
	if snapshot.SchemaVersion != CollaborationSurfaceSchemaVersion || snapshot.Capability != CollaborationCapability {
		return errors.New("unsupported collaboration sync surface")
	}
	if !snapshot.Privacy.ContentFree || !snapshot.Privacy.LocalOnlyDefault || !snapshot.Privacy.IncognitoNoPersistNoSync || !snapshot.Privacy.OutboundReviewRequired {
		return errors.New("collaboration surface has an invalid privacy posture")
	}
	seenActions := map[SurfaceAction]bool{}
	for _, availability := range snapshot.Availability {
		if strings.TrimSpace(string(availability.Action)) == "" || seenActions[availability.Action] {
			return errors.New("collaboration surface has an invalid availability contract")
		}
		seenActions[availability.Action] = true
	}
	for _, action := range []SurfaceAction{SurfaceAdapters, SurfaceBindings, SurfacePreview, SurfaceApply, SurfacePull, SurfaceHealth, SurfaceConflicts, SurfaceReceipts, SurfaceConformance} {
		if !seenActions[action] {
			return fmt.Errorf("collaboration surface omits %s availability", action)
		}
	}
	for _, adapter := range snapshot.Adapters {
		if adapter.ID == "" || adapter.Label == "" || adapter.Credential == "" || adapter.Conformance == "" || ValidateCapabilities(adapter.Capabilities) != nil || adapter.Capabilities.Provider != adapter.ID {
			return fmt.Errorf("collaboration surface adapter %q is invalid", adapter.ID)
		}
	}
	return nil
}
