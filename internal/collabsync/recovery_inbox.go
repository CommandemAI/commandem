package collabsync

import (
	"errors"
	"sort"
	"time"
)

// RecoveryInbox is an observation of durable pending work, not authorization
// to retry or resolve it. Deadlines and revisions are copied, never recomputed.
type RecoveryInbox struct {
	SchemaVersion int                  `json:"schema_version"`
	Retries       []RecoveryInboxEntry `json:"retries"`
	Conflicts     []RecoveryInboxEntry `json:"conflicts"`
}

type RecoveryEvidence struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// Only identities, revision tokens, fixed mechanisms and proof digests cross
// this boundary. Never embed a Preview, TargetRef, contract or remote body.
type RecoveryInboxEntry struct {
	ID             string             `json:"id"`
	BindingID      string             `json:"binding_id"`
	SourceKind     ArtifactKind       `json:"source_kind"`
	SourceID       string             `json:"source_id"`
	InboxEventID   string             `json:"inbox_event_id,omitempty"`
	Trigger        string             `json:"trigger"`
	Mechanism      string             `json:"mechanism"`
	State          string             `json:"state"`
	At             string             `json:"at"`
	LocalRevision  string             `json:"local_revision"`
	BaseRevision   string             `json:"base_revision"`
	RemoteID       string             `json:"remote_id"`
	RemoteRevision string             `json:"remote_revision"`
	Attempts       *int               `json:"attempts,omitempty"`
	NextAttemptAt  string             `json:"next_attempt_at,omitempty"`
	FailureCode    string             `json:"failure_code,omitempty"`
	Evidence       []RecoveryEvidence `json:"evidence"`
	Unknown        []string           `json:"unknown"`
}

// InspectRecoveryInbox uses the no-lock, no-quarantine inspection path. Older
// schemas migrate in memory only. Missing state is an empty inbox; malformed
// or future state is refused without echoing content from the state file.
func InspectRecoveryInbox(store *OperationsStore) (RecoveryInbox, error) {
	state, _, err := InspectOperationsState(store)
	if err != nil {
		return RecoveryInbox{}, errors.New("inspect recovery inbox: operations state is unreadable or invalid")
	}
	return BuildRecoveryInbox(state)
}

// BuildRecoveryInbox projects current, validated state without modifying it.
// It excludes queued/executing/terminal operations and resolved conflicts.
func BuildRecoveryInbox(state OperationsState) (RecoveryInbox, error) {
	if state.SchemaVersion != OperationsStoreSchemaVersion {
		return RecoveryInbox{}, errors.New("build recovery inbox: current operations schema is required")
	}
	if ValidateOperationsState(state) != nil {
		return RecoveryInbox{}, errors.New("build recovery inbox: operations state is invalid")
	}
	inbox := RecoveryInbox{SchemaVersion: 1, Retries: []RecoveryInboxEntry{}, Conflicts: []RecoveryInboxEntry{}}
	for _, op := range state.CapabilityOutbox {
		if op.Capability != CollaborationCapability || op.State != DeliveryRetry {
			continue
		}
		retained, err := outboxOperationFromCapability(op)
		if err != nil {
			return RecoveryInbox{}, errors.New("build recovery inbox: retained collaboration operation is invalid")
		}
		entry := RecoveryInboxEntry{
			ID: op.ID, BindingID: op.BindingID,
			SourceKind: retained.Preview.SourceKind, SourceID: retained.Preview.SourceID,
			LocalRevision: retained.Preview.SourceRevision,
			Trigger:       "delivery_retry_scheduled", Mechanism: "durable_delivery_retry_schedule",
			State: string(op.State), At: surfaceTime(op.UpdatedAt), Attempts: &op.Attempts,
			NextAttemptAt: surfaceTime(op.NextAttemptAt), FailureCode: op.LastFailureCode,
			Evidence: []RecoveryEvidence{}, Unknown: []string{},
		}
		if op.Result != nil {
			entry.RemoteID, entry.RemoteRevision = op.Result.RemoteID, op.Result.RemoteRevision
		}
		entry.proof("preview_digest", op.PreviewDigest)
		entry.proof("review_digest", op.ReviewDigest)
		entry.proof("payload_digest", op.PayloadDigest)
		auditDigest := ""
		if op.Audit != nil {
			auditDigest = op.Audit.Digest
		}
		entry.proof("audit_digest", auditDigest)
		entry.missing("next_attempt_at", entry.NextAttemptAt)
		entry.missing("failure_code", entry.FailureCode)
		entry.markUnknown()
		inbox.Retries = append(inbox.Retries, entry)
	}
	for _, conflict := range state.Conflicts {
		if conflict.State != ConflictPending {
			continue
		}
		entry := recoveryConflict(conflict.ID, conflict.BindingID, conflict.InboxEventID, conflict.DocumentID, conflict.BaseRevision, conflict.LocalRevision, conflict.RemoteRevision, surfaceTime(conflict.CreatedAt))
		entry.SourceKind = ArtifactNote
		entry.observeEvent(state)
		entry.markUnknown()
		inbox.Conflicts = append(inbox.Conflicts, entry)
	}
	for _, conflict := range state.CapabilityConflicts {
		if conflict.Capability != CollaborationCapability || conflict.State != string(ConflictPending) {
			continue
		}
		entry := recoveryConflict(conflict.ID, conflict.BindingID, conflict.InboxEventID, conflict.ObjectID, conflict.BaseRevision, conflict.LocalRevision, conflict.RemoteRevision, surfaceTime(conflict.CreatedAt))
		// Generic conflicts do not retain an artifact kind. Do not infer it
		// from the object ID, field name, or another event's body.
		entry.observeEvent(state)
		entry.markUnknown()
		inbox.Conflicts = append(inbox.Conflicts, entry)
	}
	sortRecoveryEntries(inbox.Retries)
	sortRecoveryEntries(inbox.Conflicts)
	return inbox, nil
}

func recoveryConflict(id, binding, event, source, base, local, remote, at string) RecoveryInboxEntry {
	return RecoveryInboxEntry{
		ID: id, BindingID: binding, InboxEventID: event, SourceID: source,
		BaseRevision: base, LocalRevision: local, RemoteRevision: remote,
		Trigger: "conflict_detected", Mechanism: "retained_revision_conflict",
		State: string(ConflictPending), At: at,
		Evidence: []RecoveryEvidence{}, Unknown: []string{},
	}
}

func (entry *RecoveryInboxEntry) observeEvent(state OperationsState) {
	for _, event := range state.CapabilityInbox {
		if event.Capability == CollaborationCapability && event.BindingID == entry.BindingID && event.ID == entry.InboxEventID {
			entry.RemoteID = event.RemoteID
			entry.proof("inbox_payload_digest", event.PayloadDigest)
			return
		}
	}
	entry.Unknown = append(entry.Unknown, "inbox_event")
}

func (entry *RecoveryInboxEntry) proof(name, value string) {
	if value == "" {
		entry.Unknown = append(entry.Unknown, name)
	} else {
		entry.Evidence = append(entry.Evidence, RecoveryEvidence{Name: name, Value: value})
	}
}

func (entry *RecoveryInboxEntry) missing(name, value string) {
	if value == "" {
		entry.Unknown = append(entry.Unknown, name)
	}
}

func (entry *RecoveryInboxEntry) markUnknown() {
	entry.missing("source_kind", string(entry.SourceKind))
	entry.missing("source_id", entry.SourceID)
	entry.missing("local_revision", entry.LocalRevision)
	entry.missing("base_revision", entry.BaseRevision)
	entry.missing("remote_id", entry.RemoteID)
	entry.missing("remote_revision", entry.RemoteRevision)
	entry.missing("at", entry.At)
	sort.Strings(entry.Unknown)
}

func sortRecoveryEntries(entries []RecoveryInboxEntry) {
	sort.Slice(entries, func(i, j int) bool {
		// Stored times are canonical UTC RFC3339Nano strings. Compare parsed
		// instants because fractional seconds do not sort lexically.
		left, _ := time.Parse(time.RFC3339Nano, entries[i].At)
		right, _ := time.Parse(time.RFC3339Nano, entries[j].At)
		if !left.Equal(right) {
			return left.After(right)
		}
		return entries[i].ID < entries[j].ID
	})
}
