package collabsync

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/log"
	basestore "github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// OperationsStoreSchemaVersion versions delivery state independently from the
// collaboration content store and the adapter wire contract. Future state is
// inspectable but cannot be rewritten by an older binary.
const OperationsStoreSchemaVersion = 6

type Clock interface{ Now() time.Time }

type ClockFunc func() time.Time

func (f ClockFunc) Now() time.Time { return f() }

type systemClock struct{}

func (systemClock) Now() time.Time { return time.Now().UTC() }

// CredentialReference binds one non-secret environment or Keychain reference
// to the exact Profile named by the Connection. Resolution belongs inside a
// configured provider adapter at request time; this package never receives the
// credential value.
type CredentialReference struct {
	Profile   string `json:"profile"`
	Reference string `json:"reference,omitempty"`
}

// RuntimeBinding is the durable operational form of a pure mapping Binding.
// CapabilityRevision records which evidence produced an outbound preview.
type RuntimeBinding struct {
	Binding            Binding             `json:"binding"`
	Credential         CredentialReference `json:"credential"`
	CapabilityRevision string              `json:"capability_revision"`
	CreatedAt          time.Time           `json:"created_at"`
	UpdatedAt          time.Time           `json:"updated_at"`
}

type BindingCheckpoint struct {
	BindingID        string    `json:"binding_id"`
	PullCursor       string    `json:"pull_cursor,omitempty"`
	PushCursor       string    `json:"push_cursor,omitempty"`
	RateLimitedUntil time.Time `json:"rate_limited_until,omitempty"`
	UpdatedAt        time.Time `json:"updated_at"`
}

// NOTE: deliberately NOT given a MarshalJSON that omits RateLimitedUntil
// when zero, unlike CapabilityHealth's identically-named field in
// capability_operations.go.
// menubar/Sources/CommandemMenuBar/CollaborationDestinationRemoval.swift
// parses this exact shape (Checkpoint) through a MANUAL pre-decode
// validation that lists "rate_limited_until" in `required:` -- so omitting
// the key when a binding has never been rate-limited would throw there
// instead of just mis-displaying a date. Left as-is on purpose; see the
// Mission 800 task 1 sweep notes.

type DeliveryState string

const (
	DeliveryQueued    DeliveryState = "queued"
	DeliveryExecuting DeliveryState = "executing"
	DeliveryRetry     DeliveryState = "retry"
	DeliveryDone      DeliveryState = "done"
	DeliveryFailed    DeliveryState = "failed"
)

// OutboxOperation retains the exact reviewed Preview and one stable
// idempotency key across retries and crash recovery.
type OutboxOperation struct {
	ID                 string        `json:"id"`
	BindingID          string        `json:"binding_id"`
	CapabilityRevision string        `json:"capability_revision"`
	Preview            Preview       `json:"preview"`
	IdempotencyKey     string        `json:"idempotency_key"`
	State              DeliveryState `json:"state"`
	Attempts           int           `json:"attempts"`
	NextAttemptAt      time.Time     `json:"next_attempt_at,omitempty"`
	LeaseID            string        `json:"lease_id,omitempty"`
	LeaseExpiresAt     time.Time     `json:"lease_expires_at,omitempty"`
	LastFailureCode    string        `json:"last_failure_code,omitempty"`
	Result             *PushResult   `json:"result,omitempty"`
	CreatedAt          time.Time     `json:"created_at"`
	UpdatedAt          time.Time     `json:"updated_at"`
}

type InboxState string

const (
	InboxPending InboxState = "pending"
	InboxApplied InboxState = "applied"
)

type InboxEvent struct {
	ID         string       `json:"id"`
	BindingID  string       `json:"binding_id"`
	Change     RemoteChange `json:"change"`
	Digest     string       `json:"digest"`
	State      InboxState   `json:"state"`
	ReceivedAt time.Time    `json:"received_at"`
	AppliedAt  time.Time    `json:"applied_at,omitempty"`
}

type TombstoneState string

const (
	TombstonePending      TombstoneState = "pending"
	TombstoneObserved     TombstoneState = "observed"
	TombstoneAcknowledged TombstoneState = "acknowledged"
)

// Tombstone is retained after delivery so a deletion cannot be resurrected by
// replaying an older page or rebuilding an outbox.
type Tombstone struct {
	ID             string         `json:"id"`
	BindingID      string         `json:"binding_id"`
	ArtifactKind   ArtifactKind   `json:"artifact_kind"`
	SourceID       string         `json:"source_id"`
	SourceRevision string         `json:"source_revision"`
	RemoteID       string         `json:"remote_id,omitempty"`
	OperationID    string         `json:"operation_id,omitempty"`
	State          TombstoneState `json:"state"`
	CreatedAt      time.Time      `json:"created_at"`
	AcknowledgedAt time.Time      `json:"acknowledged_at,omitempty"`
}

type OperationsState struct {
	SchemaVersion int `json:"schema_version"`
	// Bindings, Outbox, Inbox, and Tombstones are decode-only schema-v1-v3
	// migration inputs. Schema v4 validation refuses to persist them.
	Bindings             []RuntimeBinding       `json:"bindings,omitempty"`
	Checkpoints          []BindingCheckpoint    `json:"checkpoints,omitempty"`
	Outbox               []OutboxOperation      `json:"outbox,omitempty"`
	Inbox                []InboxEvent           `json:"inbox,omitempty"`
	Tombstones           []Tombstone            `json:"tombstones,omitempty"`
	Drafts               []ExternalDraft        `json:"drafts,omitempty"`
	Merges               []MergeRecord          `json:"merges,omitempty"`
	Conflicts            []NoteConflict         `json:"conflicts,omitempty"`
	CapabilityBindings   []CapabilityBinding    `json:"capability_bindings,omitempty"`
	CapabilityReviews    []CapabilityReview     `json:"capability_reviews,omitempty"`
	CapabilityOutbox     []CapabilityOperation  `json:"capability_outbox,omitempty"`
	CapabilityInbox      []CapabilityInboxEvent `json:"capability_inbox,omitempty"`
	CapabilityReceipts   []CapabilityReceipt    `json:"capability_receipts,omitempty"`
	CapabilityConflicts  []CapabilityConflict   `json:"capability_conflicts,omitempty"`
	CapabilityTombstones []CapabilityTombstone  `json:"capability_tombstones,omitempty"`
}

type OperationsStore struct {
	path  string
	clock Clock
}

func DefaultOperationsStore() *OperationsStore {
	return NewOperationsStore(support.Path("collaboration-operations.json"), systemClock{})
}

func NewOperationsStore(path string, clock Clock) *OperationsStore {
	if clock == nil {
		clock = systemClock{}
	}
	return &OperationsStore{path: path, clock: clock}
}

func (s *OperationsStore) Path() string { return s.path }

func emptyOperationsState() OperationsState {
	return OperationsState{SchemaVersion: OperationsStoreSchemaVersion}
}

func (s *OperationsStore) Load() (OperationsState, LoadReport, error) {
	if strings.TrimSpace(s.path) == "" {
		return OperationsState{}, LoadReport{}, errors.New("collaboration operations store path is required")
	}
	release, err := basestore.Lock(s.path)
	if err != nil {
		return OperationsState{}, LoadReport{}, err
	}
	defer release()
	state, report, err := s.loadUnlocked()
	if err != nil || state.SchemaVersion > OperationsStoreSchemaVersion {
		return state, report, err
	}
	migrated, err := migrateLegacyOperationsState(&state)
	if err != nil {
		return OperationsState{}, report, err
	}
	if migrated {
		canonicalizeOperationsState(&state)
		if err := ValidateOperationsState(state); err != nil {
			return OperationsState{}, report, err
		}
		if err := s.writeUnlocked(state); err != nil {
			return OperationsState{}, report, err
		}
	}
	return state, report, nil
}

func (s *OperationsStore) loadUnlocked() (OperationsState, LoadReport, error) {
	b, err := os.ReadFile(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return emptyOperationsState(), LoadReport{Missing: true}, nil
	}
	if err != nil {
		return OperationsState{}, LoadReport{}, fmt.Errorf("read collaboration operations store: %w", err)
	}
	var state OperationsState
	if err := json.Unmarshal(b, &state); err != nil {
		return s.quarantine(err)
	}
	if state.SchemaVersion > OperationsStoreSchemaVersion {
		return state, LoadReport{}, nil
	}
	if err := ValidateOperationsState(state); err != nil {
		return s.quarantine(err)
	}
	return state, LoadReport{}, nil
}

func (s *OperationsStore) quarantine(cause error) (OperationsState, LoadReport, error) {
	q, err := basestore.QuarantineCorrupt(s.path)
	if err != nil {
		return OperationsState{}, LoadReport{}, fmt.Errorf("invalid collaboration operations store (%v); quarantine: %w", cause, err)
	}
	log.Warnf("collabsync: quarantined invalid operations state at %s: %v", q, cause)
	return emptyOperationsState(), LoadReport{QuarantinedPath: q, Cause: cause.Error()}, nil
}

func (s *OperationsStore) update(fn func(*OperationsState, time.Time) error) error {
	release, err := basestore.Lock(s.path)
	if err != nil {
		return err
	}
	defer release()
	state, _, err := s.loadUnlocked()
	if err != nil {
		return err
	}
	if state.SchemaVersion > OperationsStoreSchemaVersion {
		return fmt.Errorf("collaboration-operations.json written by a newer commandem (v%d > v%d); refusing to rewrite (run `commandem update`)", state.SchemaVersion, OperationsStoreSchemaVersion)
	}
	if _, err := migrateLegacyOperationsState(&state); err != nil {
		return err
	}
	now := s.clock.Now().UTC()
	if now.IsZero() {
		return errors.New("operations clock returned zero time")
	}
	if err := fn(&state, now); err != nil {
		return err
	}
	state.SchemaVersion = OperationsStoreSchemaVersion
	canonicalizeOperationsState(&state)
	if err := ValidateOperationsState(state); err != nil {
		return err
	}
	return s.writeUnlocked(state)
}

func (s *OperationsStore) writeUnlocked(state OperationsState) error {
	b, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return fmt.Errorf("encode collaboration operations store: %w", err)
	}
	b = append(b, '\n')
	return basestore.WriteAtomic(s.path, b, 0o600)
}

var credentialEnvName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func validateCredentialReference(binding Binding, credential CredentialReference) error {
	if credential.Profile != binding.Connection.Profile {
		return fmt.Errorf("credential Profile %q does not match binding Profile %q", credential.Profile, binding.Connection.Profile)
	}
	ref := credential.Reference
	if ref == "" {
		return nil
	}
	if credentialEnvName.MatchString(ref) {
		return nil
	}
	if strings.HasPrefix(ref, "keychain:") && strings.TrimSpace(strings.TrimPrefix(ref, "keychain:")) != "" && !strings.ContainsAny(ref, "\r\n") {
		return nil
	}
	return errors.New("credential reference must be an environment variable name or keychain:item; secret values are not accepted")
}

// SaveBinding stores references only; it never resolves or tests a credential.
func (s *OperationsStore) SaveBinding(binding Binding, credential CredentialReference, capabilityRevision string) error {
	if binding.Authority == "" {
		binding.Authority = AuthorityLocalPrimary
	}
	if err := ValidateBinding(binding); err != nil {
		return err
	}
	if err := validateCredentialReference(binding, credential); err != nil {
		return err
	}
	capabilityRevision = strings.TrimSpace(capabilityRevision)
	if capabilityRevision == "" {
		return errors.New("capability revision is required")
	}
	contract, err := json.Marshal(binding)
	if err != nil {
		return err
	}
	return s.SaveCapabilityBinding(CapabilityBinding{ID: binding.ID, Capability: CollaborationCapability, Provider: binding.Connection.Provider, Account: binding.Connection.Account, Profile: binding.Connection.Profile, LocalProject: binding.LocalProjectID, RemoteContainer: binding.RemoteContainer, Direction: string(binding.Direction), Authority: string(binding.Authority), PushEnabled: binding.Direction != DirectionPull, PullEnabled: binding.Direction != DirectionPush, MappingVersion: binding.Mapping.Version, CapabilityRevision: capabilityRevision, Credential: credential, Contract: contract})
}

func runtimeBinding(state OperationsState, id string) (RuntimeBinding, bool) {
	binding, ok := capabilityBinding(state, CollaborationCapability, id)
	if !ok {
		return RuntimeBinding{}, false
	}
	runtime, err := runtimeBindingFromCapability(binding)
	return runtime, err == nil
}

// Preview is a no-write dry run. Capability evidence must match the saved
// binding evidence, which keeps review from silently drifting between preview
// and enqueue.
func (s *OperationsStore) Preview(source Source, bindingID string, caps Capabilities, operation Operation) (Preview, error) {
	state, _, err := s.Load()
	if err != nil {
		return Preview{}, err
	}
	if state.SchemaVersion > OperationsStoreSchemaVersion {
		return Preview{}, fmt.Errorf("operations state uses future schema v%d", state.SchemaVersion)
	}
	binding, ok := runtimeBinding(state, bindingID)
	if !ok {
		return Preview{}, fmt.Errorf("binding %q not found", bindingID)
	}
	if caps.EvidenceRevision != binding.CapabilityRevision {
		return Preview{}, fmt.Errorf("capability evidence %q does not match saved binding evidence %q", caps.EvidenceRevision, binding.CapabilityRevision)
	}
	return PreviewProjection(source, binding.Binding, caps, operation)
}

func outboxIdentity(preview Preview, capabilityRevision string) string {
	return stableID("outbox", preview.BindingID+"\x00"+preview.Digest+"\x00"+capabilityRevision)
}

// Enqueue is retained as a fail-closed compatibility boundary. A Preview alone
// does not prove Data Use Gate approval, so it can no longer create an outbox
// operation.
func (s *OperationsStore) Enqueue(preview Preview, capabilityRevision string) (OutboxOperation, bool, error) {
	return OutboxOperation{}, false, errors.New("collaboration privacy review is required before enqueue")
}

// EnqueueReviewed persists and consumes the exact approved review. Replaying
// the same review is idempotent and returns the original operation.
func (s *OperationsStore) EnqueueReviewed(preview Preview, capabilityRevision string, review OutboundReview, approvedDigest string) (OutboxOperation, bool, error) {
	if err := ValidatePreviewForPush(preview); err != nil {
		return OutboxOperation{}, false, err
	}
	if err := VerifyOutboundApproval(review, preview, approvedDigest); err != nil {
		return OutboxOperation{}, false, err
	}
	state, _, err := s.Load()
	if err != nil {
		return OutboxOperation{}, false, err
	}
	binding, ok := capabilityBinding(state, CollaborationCapability, preview.BindingID)
	if !ok {
		return OutboxOperation{}, false, fmt.Errorf("binding %q not found", preview.BindingID)
	}
	runtime, err := runtimeBindingFromCapability(binding)
	if err != nil {
		return OutboxOperation{}, false, err
	}
	if canonicalJSON(runtime.Binding.Connection) != canonicalJSON(preview.Connection) || runtime.Binding.LocalProjectID != preview.Target.ProjectID || runtime.Binding.RemoteContainer != preview.RemoteContainer || runtime.Binding.Mapping.Version != preview.MappingVersion {
		return OutboxOperation{}, false, errors.New("preview no longer matches the saved binding")
	}
	if capabilityRevision != binding.CapabilityRevision {
		return OutboxOperation{}, false, errors.New("preview capability evidence no longer matches the saved binding")
	}
	if review.CapabilityEvidence != capabilityRevision {
		return OutboxOperation{}, false, errors.New("privacy review capability evidence no longer matches the saved binding")
	}
	payload, err := capabilityPreviewPayload(preview)
	if err != nil {
		return OutboxOperation{}, false, err
	}
	durableReview, _, err := s.SaveCapabilityReview(CapabilityReview{Capability: CollaborationCapability, BindingID: preview.BindingID, BindingDigest: binding.ContractDigest, CapabilityRevision: capabilityRevision, PreviewDigest: preview.Digest, ApprovalDigest: approvedDigest, Payload: payload, Audit: cloneCapabilityAudit(&review.Audit), Deletion: collaborationDeletion(preview)})
	if err != nil {
		return OutboxOperation{}, false, err
	}
	op, created, err := s.ConsumeCapabilityReview(CollaborationCapability, durableReview.ID, durableReview.ApprovalDigest)
	if err != nil {
		return OutboxOperation{}, false, err
	}
	result, err := outboxOperationFromCapability(op)
	return result, created, err
}

func outboxOperationFromCapability(op CapabilityOperation) (OutboxOperation, error) {
	var preview Preview
	plan, saved, err := savedLocalMarkdownCommentDeliveryPayload(op.Payload)
	if err != nil {
		return OutboxOperation{}, err
	}
	if saved {
		preview = plan.Inspection.Preview
	} else if err := json.Unmarshal(op.Payload, &preview); err != nil {
		return OutboxOperation{}, fmt.Errorf("decode collaboration outbox %q: %w", op.ID, err)
	}
	result := OutboxOperation{ID: op.ID, BindingID: op.BindingID, CapabilityRevision: op.CapabilityRevision, Preview: preview, IdempotencyKey: op.IdempotencyKey, State: op.State, Attempts: op.Attempts, NextAttemptAt: op.NextAttemptAt, LeaseID: op.LeaseID, LeaseExpiresAt: op.LeaseExpiresAt, LastFailureCode: op.LastFailureCode, CreatedAt: op.CreatedAt, UpdatedAt: op.UpdatedAt}
	if op.Result != nil {
		result.Result = &PushResult{RemoteID: op.Result.RemoteID, RemoteRevision: op.Result.RemoteRevision, NextCursor: op.Result.NextCursor}
	}
	return result, nil
}

// String is intentionally defined for stable identities without formatting
// implementation-specific integer values.
func (k ArtifactKind) String() string { return string(k) }

type RetryPolicy struct {
	MaxAttempts int
	BaseDelay   time.Duration
	MaxDelay    time.Duration
	Lease       time.Duration
}

func (p RetryPolicy) normalized() RetryPolicy {
	if p.MaxAttempts <= 0 {
		p.MaxAttempts = 8
	}
	if p.BaseDelay <= 0 {
		p.BaseDelay = time.Second
	}
	if p.MaxDelay <= 0 {
		p.MaxDelay = 5 * time.Minute
	}
	if p.MaxDelay < p.BaseDelay {
		p.MaxDelay = p.BaseDelay
	}
	if p.Lease <= 0 {
		p.Lease = 2 * time.Minute
	}
	return p
}

type FailureKind string

const (
	FailureTransient FailureKind = "transient"
	FailureRateLimit FailureKind = "rate_limited"
	FailurePermanent FailureKind = "permanent"
)

// DeliveryError carries a bounded non-secret code and scheduling intent. Its
// wrapped cause is returned to the caller but is never persisted.
type DeliveryError struct {
	Kind       FailureKind
	Code       string
	RetryAfter time.Duration
	Cause      error
}

func (e *DeliveryError) Error() string {
	if e.Cause != nil {
		return e.Cause.Error()
	}
	if e.Code != "" {
		return e.Code
	}
	return string(e.Kind)
}

func (e *DeliveryError) Unwrap() error { return e.Cause }

func classifyFailure(err error) (FailureKind, string, time.Duration) {
	kind, code, after := FailureTransient, "adapter_error", time.Duration(0)
	var delivery *DeliveryError
	if errors.As(err, &delivery) {
		if delivery.Kind == FailureTransient || delivery.Kind == FailureRateLimit || delivery.Kind == FailurePermanent {
			kind = delivery.Kind
		}
		if safeFailureCode(delivery.Code) {
			code = delivery.Code
		}
		if delivery.RetryAfter > 0 {
			after = delivery.RetryAfter
		}
	}
	return kind, code, after
}

func safeFailureCode(code string) bool {
	if code == "" || len(code) > 64 {
		return false
	}
	for _, r := range code {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_' || r == '-') {
			return false
		}
	}
	return true
}

func backoff(policy RetryPolicy, attempts int) time.Duration {
	d := policy.BaseDelay
	for i := 1; i < attempts && d < policy.MaxDelay; i++ {
		if d > policy.MaxDelay/2 {
			return policy.MaxDelay
		}
		d *= 2
	}
	if d > policy.MaxDelay {
		return policy.MaxDelay
	}
	return d
}

// ClaimDue durably leases one due operation. Expired executing operations are
// first replayed with the same operation and idempotency identities.
func (s *OperationsStore) ClaimDue(policy RetryPolicy) (OutboxOperation, bool, error) {
	op, found, err := s.ClaimCapabilityDue(CollaborationCapability, policy)
	if err != nil || !found {
		return OutboxOperation{}, found, err
	}
	converted, err := outboxOperationFromCapability(op)
	return converted, true, err
}

func checkpointFor(state OperationsState, bindingID string) BindingCheckpoint {
	for _, checkpoint := range state.Checkpoints {
		if checkpoint.BindingID == bindingID {
			return checkpoint
		}
	}
	return BindingCheckpoint{BindingID: bindingID}
}

func checkpointIndex(state *OperationsState, bindingID string, now time.Time) int {
	for i := range state.Checkpoints {
		if state.Checkpoints[i].BindingID == bindingID {
			return i
		}
	}
	state.Checkpoints = append(state.Checkpoints, BindingCheckpoint{BindingID: bindingID, UpdatedAt: now})
	return len(state.Checkpoints) - 1
}

func (s *OperationsStore) CompletePush(operationID, leaseID string, result PushResult) error {
	return s.CompleteCapabilityPush(operationID, leaseID, CapabilityPushResult{RemoteID: result.RemoteID, RemoteRevision: result.RemoteRevision, NextCursor: result.NextCursor})
}

func (s *OperationsStore) FailPush(operationID, leaseID string, failure error, policy RetryPolicy) error {
	return s.FailCapabilityPush(operationID, leaseID, failure, policy)
}

// ApplyPullPage validates the whole page before atomically inserting events and
// advancing its cursor. Duplicate exact events are harmless; an EventID reused
// for different bytes fails the page without moving the cursor.
func (s *OperationsStore) ApplyPullPage(bindingID string, page PullPage) ([]InboxEvent, error) {
	return s.applyPullPage(bindingID, page, nil)
}

func (s *OperationsStore) applyPullPage(bindingID string, page PullPage, captured *CapabilityPullRequest) ([]InboxEvent, error) {
	var runtime RuntimeBinding
	if captured != nil {
		var err error
		runtime, err = runtimeBindingFromCapability(captured.Binding)
		if err != nil {
			return nil, err
		}
	} else {
		state, _, err := s.Load()
		if err != nil {
			return nil, err
		}
		var ok bool
		runtime, ok = runtimeBinding(state, bindingID)
		if !ok {
			return nil, fmt.Errorf("binding %q not found", bindingID)
		}
	}
	events := make([]CapabilityRemoteEvent, 0, len(page.Changes))
	for _, change := range page.Changes {
		if err := validateRemoteChange(runtime.Binding, change); err != nil {
			return nil, err
		}
		payload, err := json.Marshal(change)
		if err != nil {
			return nil, err
		}
		var deletion *CapabilityDeletion
		if change.Source.Tombstone {
			deletion = &CapabilityDeletion{ObjectKind: change.Source.Kind.String(), ObjectID: change.Source.ID, Revision: change.Source.Revision}
		}
		events = append(events, CapabilityRemoteEvent{EventID: change.EventID, RemoteID: change.RemoteID, RemoteRevision: change.RemoteRevision, Payload: payload, Deletion: deletion})
	}
	added, err := s.applyCapabilityPullPage(CollaborationCapability, bindingID, CapabilityPullPage{Events: events, NextCursor: page.NextCursor, Complete: page.Complete}, captured)
	if err != nil {
		return nil, err
	}
	result := make([]InboxEvent, 0, len(added))
	for _, event := range added {
		converted, err := inboxEventFromCapability(event)
		if err != nil {
			return nil, err
		}
		result = append(result, converted)
	}
	return result, nil
}

// RunCollaborationPullPage is the typed collaboration pull boundary. The
// shared capability runtime intentionally treats payloads as opaque, so Notes
// and Comments must decode and validate every RemoteChange before the atomic
// inbox/cursor commit. This prevents hostile JSON or cross-account provenance
// from advancing a collaboration cursor.
func (s *OperationsStore) RunCollaborationPullPage(ctx context.Context, bindingID string, limit int, adapter CapabilityOperationsAdapter) ([]InboxEvent, error) {
	if adapter == nil {
		return nil, errors.New("adapter is required")
	}
	if limit <= 0 || limit > 500 {
		return nil, errors.New("pull limit must be between 1 and 500")
	}
	state, _, err := s.Load()
	if err != nil {
		return nil, err
	}
	binding, ok := capabilityBinding(state, CollaborationCapability, bindingID)
	if !ok {
		return nil, fmt.Errorf("binding %q not found for capability %q", bindingID, CollaborationCapability)
	}
	if !binding.PullEnabled {
		return nil, errors.New("collaboration binding is push-only")
	}
	checkpoint := checkpointFor(state, capabilityCheckpointID(CollaborationCapability, bindingID))
	captured := CapabilityPullRequest{Binding: cloneCapabilityBinding(binding), Cursor: checkpoint.PullCursor, Limit: limit}
	page, err := adapter.PullCapability(ctx, CapabilityPullRequest{Binding: binding, Cursor: checkpoint.PullCursor, Limit: limit})
	if err != nil {
		return nil, err
	}
	if len(page.Events) > limit {
		return nil, fmt.Errorf("adapter returned %d events for limit %d", len(page.Events), limit)
	}
	changes := make([]RemoteChange, 0, len(page.Events))
	for _, event := range page.Events {
		var change RemoteChange
		if err := json.Unmarshal(event.Payload, &change); err != nil {
			return nil, errors.New("collaboration adapter returned an invalid canonical payload")
		}
		if change.EventID != event.EventID || change.RemoteID != event.RemoteID || change.RemoteRevision != event.RemoteRevision {
			return nil, errors.New("collaboration event envelope does not match its canonical payload")
		}
		var expectedDeletion *CapabilityDeletion
		if change.Source.Tombstone {
			expectedDeletion = &CapabilityDeletion{ObjectKind: change.Source.Kind.String(), ObjectID: change.Source.ID, Revision: change.Source.Revision}
		}
		if canonicalJSON(expectedDeletion) != canonicalJSON(event.Deletion) {
			return nil, errors.New("collaboration deletion envelope does not match its canonical payload")
		}
		changes = append(changes, change)
	}
	return s.applyPullPage(bindingID, PullPage{Changes: changes, NextCursor: page.NextCursor, Complete: page.Complete}, &captured)
}

func inboxEventFromCapability(event CapabilityInboxEvent) (InboxEvent, error) {
	var change RemoteChange
	if err := json.Unmarshal(event.Payload, &change); err != nil {
		return InboxEvent{}, fmt.Errorf("decode collaboration inbox %q: %w", event.ID, err)
	}
	return InboxEvent{ID: event.ID, BindingID: event.BindingID, Change: change, Digest: digestValue(change), State: event.State, ReceivedAt: event.ReceivedAt, AppliedAt: event.AppliedAt}, nil
}

func validateRemoteChange(binding Binding, change RemoteChange) error {
	if strings.TrimSpace(change.EventID) == "" || strings.TrimSpace(change.RemoteID) == "" || strings.TrimSpace(change.RemoteRevision) == "" {
		return errors.New("remote change event id, remote id, and remote revision are required")
	}
	if err := validateSource(change.Source); err != nil {
		return err
	}
	if change.Source.Target.ProjectID != binding.LocalProjectID {
		return errors.New("remote change target does not match binding project")
	}
	p := change.Source.Provenance
	if p.Origin != OriginProvider || p.Provider != binding.Connection.Provider || p.Account != binding.Connection.Account || p.RemoteID != change.RemoteID {
		return errors.New("remote change provenance does not match binding connection and remote identity")
	}
	return nil
}

func (s *OperationsStore) MarkInboxApplied(eventID string) error {
	return s.MarkCapabilityInboxApplied(CollaborationCapability, eventID)
}

func ValidateOperationsState(state OperationsState) error {
	if state.SchemaVersion <= 0 || state.SchemaVersion > OperationsStoreSchemaVersion {
		return fmt.Errorf("unsupported collaboration operations schema version %d", state.SchemaVersion)
	}
	if state.SchemaVersion >= 4 && (len(state.Bindings) != 0 || len(state.Outbox) != 0 || len(state.Inbox) != 0 || len(state.Tombstones) != 0) {
		return errors.New("schema-v4 operations state contains retired concrete collaboration records")
	}
	bindings := map[string]RuntimeBinding{}
	for _, binding := range state.Bindings {
		if _, exists := bindings[binding.Binding.ID]; exists {
			return fmt.Errorf("duplicate binding %q", binding.Binding.ID)
		}
		if err := ValidateBinding(binding.Binding); err != nil {
			return err
		}
		if err := validateCredentialReference(binding.Binding, binding.Credential); err != nil {
			return err
		}
		if binding.CapabilityRevision == "" || binding.CreatedAt.IsZero() || binding.UpdatedAt.IsZero() {
			return fmt.Errorf("binding %q lacks capability revision or timestamps", binding.Binding.ID)
		}
		bindings[binding.Binding.ID] = binding
	}
	checkpoints := map[string]bool{}
	for _, checkpoint := range state.Checkpoints {
		_, collaborationBinding := bindings[checkpoint.BindingID]
		if !collaborationBinding && !strings.HasPrefix(checkpoint.BindingID, "capability:") {
			return fmt.Errorf("checkpoint references unknown binding %q", checkpoint.BindingID)
		}
		if checkpoints[checkpoint.BindingID] {
			return fmt.Errorf("duplicate checkpoint for binding %q", checkpoint.BindingID)
		}
		if checkpoint.UpdatedAt.IsZero() {
			return fmt.Errorf("checkpoint %q lacks timestamp", checkpoint.BindingID)
		}
		checkpoints[checkpoint.BindingID] = true
	}
	for id := range bindings {
		if !checkpoints[id] {
			return fmt.Errorf("binding %q lacks a checkpoint", id)
		}
	}
	outbox := map[string]bool{}
	for _, op := range state.Outbox {
		if outbox[op.ID] {
			return fmt.Errorf("duplicate outbox operation %q", op.ID)
		}
		outbox[op.ID] = true
		if _, ok := bindings[op.BindingID]; !ok {
			return fmt.Errorf("outbox references unknown binding %q", op.BindingID)
		}
		if op.ID != outboxIdentity(op.Preview, op.CapabilityRevision) || op.IdempotencyKey != stableID("idem", op.ID) || op.BindingID != op.Preview.BindingID {
			return fmt.Errorf("outbox operation %q identity is invalid", op.ID)
		}
		if err := ValidatePreviewForPush(op.Preview); err != nil {
			return fmt.Errorf("outbox operation %q: %w", op.ID, err)
		}
		if op.State != DeliveryQueued && op.State != DeliveryExecuting && op.State != DeliveryRetry && op.State != DeliveryDone && op.State != DeliveryFailed {
			return fmt.Errorf("outbox operation %q has invalid state", op.ID)
		}
		if op.State == DeliveryExecuting && (op.LeaseID == "" || op.LeaseExpiresAt.IsZero()) {
			return fmt.Errorf("executing outbox operation %q lacks lease", op.ID)
		}
		if op.State != DeliveryExecuting && (op.LeaseID != "" || !op.LeaseExpiresAt.IsZero()) {
			return fmt.Errorf("non-executing outbox operation %q carries a lease", op.ID)
		}
		if op.CreatedAt.IsZero() || op.UpdatedAt.IsZero() || op.Attempts < 0 || !safeFailureCodeOrEmpty(op.LastFailureCode) {
			return fmt.Errorf("outbox operation %q has invalid metadata", op.ID)
		}
	}
	inbox := map[string]string{}
	for _, event := range state.Inbox {
		if _, ok := bindings[event.BindingID]; !ok {
			return fmt.Errorf("inbox references unknown binding %q", event.BindingID)
		}
		key := event.BindingID + "\x00" + event.Change.EventID
		if prior, exists := inbox[key]; exists && prior != event.Digest {
			return fmt.Errorf("inbox event %q has conflicting durable content", event.Change.EventID)
		}
		if prior, exists := inbox[key]; exists && prior == event.Digest {
			return fmt.Errorf("duplicate inbox event %q", event.Change.EventID)
		}
		inbox[key] = event.Digest
		if event.ID != stableID("inbox", key) || event.Digest != digestValue(event.Change) {
			return fmt.Errorf("inbox event %q identity is invalid", event.ID)
		}
		if err := validateRemoteChange(bindings[event.BindingID].Binding, event.Change); err != nil {
			return err
		}
		if event.State != InboxPending && event.State != InboxApplied {
			return fmt.Errorf("inbox event %q has invalid state", event.ID)
		}
		if event.ReceivedAt.IsZero() || event.State == InboxApplied && event.AppliedAt.IsZero() {
			return fmt.Errorf("inbox event %q has invalid timestamps", event.ID)
		}
	}
	tombstones := map[string]bool{}
	for _, tombstone := range state.Tombstones {
		if tombstones[tombstone.ID] {
			return fmt.Errorf("duplicate tombstone %q", tombstone.ID)
		}
		tombstones[tombstone.ID] = true
		if _, ok := bindings[tombstone.BindingID]; !ok || !validArtifactKind(tombstone.ArtifactKind) || tombstone.SourceID == "" || tombstone.SourceRevision == "" || tombstone.CreatedAt.IsZero() {
			return fmt.Errorf("tombstone %q is invalid", tombstone.ID)
		}
		if tombstone.ID != stableID("tombstone", tombstone.BindingID+"\x00"+tombstone.ArtifactKind.String()+"\x00"+tombstone.SourceID) {
			return fmt.Errorf("tombstone %q identity is invalid", tombstone.ID)
		}
		if tombstone.State != TombstonePending && tombstone.State != TombstoneObserved && tombstone.State != TombstoneAcknowledged {
			return fmt.Errorf("tombstone %q has invalid state", tombstone.ID)
		}
		if tombstone.OperationID != "" && !outbox[tombstone.OperationID] {
			return fmt.Errorf("tombstone %q references unknown operation", tombstone.ID)
		}
	}
	if err := validateAuthorityState(state, bindings); err != nil {
		return err
	}
	return validateCapabilityOperationsState(state)
}

func safeFailureCodeOrEmpty(code string) bool { return code == "" || safeFailureCode(code) }

func digestValue(value any) string {
	b, _ := json.Marshal(value)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func canonicalizeOperationsState(state *OperationsState) {
	if state.Bindings == nil {
		state.Bindings = []RuntimeBinding{}
	}
	if state.Checkpoints == nil {
		state.Checkpoints = []BindingCheckpoint{}
	}
	if state.Outbox == nil {
		state.Outbox = []OutboxOperation{}
	}
	if state.Inbox == nil {
		state.Inbox = []InboxEvent{}
	}
	if state.Tombstones == nil {
		state.Tombstones = []Tombstone{}
	}
	if state.Drafts == nil {
		state.Drafts = []ExternalDraft{}
	}
	if state.Merges == nil {
		state.Merges = []MergeRecord{}
	}
	if state.Conflicts == nil {
		state.Conflicts = []NoteConflict{}
	}
	if state.CapabilityBindings == nil {
		state.CapabilityBindings = []CapabilityBinding{}
	}
	if state.CapabilityReviews == nil {
		state.CapabilityReviews = []CapabilityReview{}
	}
	if state.CapabilityOutbox == nil {
		state.CapabilityOutbox = []CapabilityOperation{}
	}
	if state.CapabilityInbox == nil {
		state.CapabilityInbox = []CapabilityInboxEvent{}
	}
	if state.CapabilityReceipts == nil {
		state.CapabilityReceipts = []CapabilityReceipt{}
	}
	if state.CapabilityConflicts == nil {
		state.CapabilityConflicts = []CapabilityConflict{}
	}
	if state.CapabilityTombstones == nil {
		state.CapabilityTombstones = []CapabilityTombstone{}
	}
	sort.Slice(state.Bindings, func(i, j int) bool { return state.Bindings[i].Binding.ID < state.Bindings[j].Binding.ID })
	sort.Slice(state.Checkpoints, func(i, j int) bool { return state.Checkpoints[i].BindingID < state.Checkpoints[j].BindingID })
	sort.Slice(state.Outbox, func(i, j int) bool { return state.Outbox[i].ID < state.Outbox[j].ID })
	sort.Slice(state.Inbox, func(i, j int) bool { return state.Inbox[i].ID < state.Inbox[j].ID })
	sort.Slice(state.Tombstones, func(i, j int) bool { return state.Tombstones[i].ID < state.Tombstones[j].ID })
	sort.Slice(state.Drafts, func(i, j int) bool { return state.Drafts[i].ID < state.Drafts[j].ID })
	sort.Slice(state.Merges, func(i, j int) bool { return state.Merges[i].ID < state.Merges[j].ID })
	sort.Slice(state.Conflicts, func(i, j int) bool { return state.Conflicts[i].ID < state.Conflicts[j].ID })
	sort.Slice(state.CapabilityBindings, func(i, j int) bool {
		left := state.CapabilityBindings[i].Capability + "\x00" + state.CapabilityBindings[i].ID
		right := state.CapabilityBindings[j].Capability + "\x00" + state.CapabilityBindings[j].ID
		return left < right
	})
	sort.Slice(state.CapabilityReviews, func(i, j int) bool { return state.CapabilityReviews[i].ID < state.CapabilityReviews[j].ID })
	sort.Slice(state.CapabilityOutbox, func(i, j int) bool { return state.CapabilityOutbox[i].ID < state.CapabilityOutbox[j].ID })
	sort.Slice(state.CapabilityInbox, func(i, j int) bool { return state.CapabilityInbox[i].ID < state.CapabilityInbox[j].ID })
	sort.Slice(state.CapabilityReceipts, func(i, j int) bool { return state.CapabilityReceipts[i].ID < state.CapabilityReceipts[j].ID })
	sort.Slice(state.CapabilityConflicts, func(i, j int) bool { return state.CapabilityConflicts[i].ID < state.CapabilityConflicts[j].ID })
	sort.Slice(state.CapabilityTombstones, func(i, j int) bool { return state.CapabilityTombstones[i].ID < state.CapabilityTombstones[j].ID })
}

// StateFileMode is a focused diagnostic used by setup/health surfaces.
func (s *OperationsStore) StateFileMode() (fs.FileMode, error) {
	info, err := os.Stat(filepath.Clean(s.path))
	if err != nil {
		return 0, err
	}
	return info.Mode().Perm(), nil
}
