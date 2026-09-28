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
const OperationsStoreSchemaVersion = 3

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
	SchemaVersion       int                    `json:"schema_version"`
	Bindings            []RuntimeBinding       `json:"bindings,omitempty"`
	Checkpoints         []BindingCheckpoint    `json:"checkpoints,omitempty"`
	Outbox              []OutboxOperation      `json:"outbox,omitempty"`
	Inbox               []InboxEvent           `json:"inbox,omitempty"`
	Tombstones          []Tombstone            `json:"tombstones,omitempty"`
	Drafts              []ExternalDraft        `json:"drafts,omitempty"`
	Merges              []MergeRecord          `json:"merges,omitempty"`
	Conflicts           []NoteConflict         `json:"conflicts,omitempty"`
	CapabilityBindings  []CapabilityBinding    `json:"capability_bindings,omitempty"`
	CapabilityReviews   []CapabilityReview     `json:"capability_reviews,omitempty"`
	CapabilityOutbox    []CapabilityOperation  `json:"capability_outbox,omitempty"`
	CapabilityInbox     []CapabilityInboxEvent `json:"capability_inbox,omitempty"`
	CapabilityReceipts  []CapabilityReceipt    `json:"capability_receipts,omitempty"`
	CapabilityConflicts []CapabilityConflict   `json:"capability_conflicts,omitempty"`
}

type OperationsStore struct {
	path  string
	clock Clock
}

// PushOperationRequest is the complete provider-neutral delivery envelope. A
// provider implementation may resolve Credential.Reference at request time,
// but neither a resolved secret nor provider-specific request enters this
// shared engine.
type PushOperationRequest struct {
	Binding        RuntimeBinding `json:"binding"`
	Preview        Preview        `json:"preview"`
	IdempotencyKey string         `json:"idempotency_key"`
}

type PullOperationRequest struct {
	Binding RuntimeBinding `json:"binding"`
	Cursor  string         `json:"cursor,omitempty"`
	Limit   int            `json:"limit"`
}

// OperationsAdapter is the runtime transport seam. The pure Adapter remains
// the conformance/mapping contract; runtime providers implement this envelope
// so idempotency and Profile credential references cannot be dropped.
type OperationsAdapter interface {
	PushOperation(context.Context, PushOperationRequest) (PushResult, error)
	PullOperation(context.Context, PullOperationRequest) (PullPage, error)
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
	return s.loadUnlocked()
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
	return s.update(func(state *OperationsState, now time.Time) error {
		for i := range state.Bindings {
			if state.Bindings[i].Binding.ID != binding.ID {
				continue
			}
			// Changing identity underneath queued work would deliver approved
			// content to a destination that was never reviewed.
			if hasActiveOutbox(*state, binding.ID) && (canonicalJSON(state.Bindings[i].Binding) != canonicalJSON(binding) || state.Bindings[i].CapabilityRevision != capabilityRevision) {
				return fmt.Errorf("binding %q has pending outbox operations; identity, mapping, or capability-evidence changes are refused", binding.ID)
			}
			state.Bindings[i].Binding = binding
			state.Bindings[i].Credential = credential
			state.Bindings[i].CapabilityRevision = capabilityRevision
			state.Bindings[i].UpdatedAt = now
			return nil
		}
		state.Bindings = append(state.Bindings, RuntimeBinding{Binding: binding, Credential: credential, CapabilityRevision: capabilityRevision, CreatedAt: now, UpdatedAt: now})
		state.Checkpoints = append(state.Checkpoints, BindingCheckpoint{BindingID: binding.ID, UpdatedAt: now})
		return nil
	})
}

func hasActiveOutbox(state OperationsState, bindingID string) bool {
	for _, op := range state.Outbox {
		if op.BindingID == bindingID && op.State != DeliveryDone && op.State != DeliveryFailed {
			return true
		}
	}
	return false
}

func runtimeBinding(state OperationsState, id string) (RuntimeBinding, bool) {
	for _, b := range state.Bindings {
		if b.Binding.ID == id {
			return b, true
		}
	}
	return RuntimeBinding{}, false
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

// Enqueue persists an already-reviewed preview. Replaying the same preview is
// idempotent and returns the original operation without resetting its state.
func (s *OperationsStore) Enqueue(preview Preview, capabilityRevision string) (OutboxOperation, bool, error) {
	if err := ValidatePreviewForPush(preview); err != nil {
		return OutboxOperation{}, false, err
	}
	var result OutboxOperation
	created := false
	err := s.update(func(state *OperationsState, now time.Time) error {
		binding, ok := runtimeBinding(*state, preview.BindingID)
		if !ok {
			return fmt.Errorf("binding %q not found", preview.BindingID)
		}
		if binding.Binding.Direction == DirectionPull {
			return fmt.Errorf("binding %q is pull-only", preview.BindingID)
		}
		if canonicalJSON(binding.Binding.Connection) != canonicalJSON(preview.Connection) || binding.Binding.LocalProjectID != preview.Target.ProjectID || binding.Binding.RemoteContainer != preview.RemoteContainer || binding.Binding.Mapping.Version != preview.MappingVersion {
			return errors.New("preview no longer matches the saved binding")
		}
		if capabilityRevision != binding.CapabilityRevision {
			return errors.New("preview capability evidence no longer matches the saved binding")
		}
		id := outboxIdentity(preview, capabilityRevision)
		for _, existing := range state.Outbox {
			if existing.ID == id {
				if existing.Preview.Digest != preview.Digest {
					return errors.New("outbox identity collision")
				}
				result = existing
				return nil
			}
		}
		result = OutboxOperation{ID: id, BindingID: preview.BindingID, CapabilityRevision: capabilityRevision, Preview: preview, IdempotencyKey: stableID("idem", id), State: DeliveryQueued, CreatedAt: now, UpdatedAt: now}
		state.Outbox = append(state.Outbox, result)
		created = true
		if preview.Operation == OperationDelete {
			upsertTombstone(state, Tombstone{ID: stableID("tombstone", preview.BindingID+"\x00"+preview.SourceKind.String()+"\x00"+preview.SourceID), BindingID: preview.BindingID, ArtifactKind: preview.SourceKind, SourceID: preview.SourceID, SourceRevision: preview.SourceRevision, OperationID: id, State: TombstonePending, CreatedAt: now})
		}
		return nil
	})
	return result, created, err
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
	policy = policy.normalized()
	var claimed OutboxOperation
	found := false
	err := s.update(func(state *OperationsState, now time.Time) error {
		for i := range state.Outbox {
			op := &state.Outbox[i]
			if op.State == DeliveryExecuting && !op.LeaseExpiresAt.After(now) {
				op.State = DeliveryRetry
				op.LeaseID = ""
				op.LeaseExpiresAt = time.Time{}
				op.NextAttemptAt = now
				op.LastFailureCode = "lease_expired"
				op.UpdatedAt = now
			}
		}
		for i := range state.Outbox {
			op := &state.Outbox[i]
			if op.State != DeliveryQueued && op.State != DeliveryRetry {
				continue
			}
			if op.NextAttemptAt.After(now) {
				continue
			}
			checkpoint := checkpointFor(*state, op.BindingID)
			if checkpoint.RateLimitedUntil.After(now) {
				continue
			}
			op.Attempts++
			op.State = DeliveryExecuting
			op.LeaseID = stableID("lease", op.ID+"\x00"+fmt.Sprint(op.Attempts)+"\x00"+now.Format(time.RFC3339Nano))
			op.LeaseExpiresAt = now.Add(policy.Lease)
			op.UpdatedAt = now
			claimed = *op
			found = true
			return nil
		}
		return nil
	})
	return claimed, found, err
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
	if strings.TrimSpace(result.RemoteID) == "" {
		return errors.New("push result remote id is required")
	}
	return s.update(func(state *OperationsState, now time.Time) error {
		for i := range state.Outbox {
			op := &state.Outbox[i]
			if op.ID != operationID {
				continue
			}
			if op.State != DeliveryExecuting || op.LeaseID == "" || op.LeaseID != leaseID {
				return errors.New("stale or invalid outbox lease")
			}
			op.State, op.Result, op.LeaseID, op.LeaseExpiresAt, op.NextAttemptAt, op.LastFailureCode = DeliveryDone, &result, "", time.Time{}, time.Time{}, ""
			op.UpdatedAt = now
			checkpoint := &state.Checkpoints[checkpointIndex(state, op.BindingID, now)]
			if result.NextCursor != "" {
				checkpoint.PushCursor = result.NextCursor
			}
			checkpoint.UpdatedAt = now
			for j := range state.Tombstones {
				if state.Tombstones[j].OperationID == op.ID {
					state.Tombstones[j].State = TombstoneAcknowledged
					state.Tombstones[j].RemoteID = result.RemoteID
					state.Tombstones[j].AcknowledgedAt = now
				}
			}
			return nil
		}
		return fmt.Errorf("outbox operation %q not found", operationID)
	})
}

func (s *OperationsStore) FailPush(operationID, leaseID string, failure error, policy RetryPolicy) error {
	if failure == nil {
		return errors.New("delivery failure is required")
	}
	policy = policy.normalized()
	kind, code, retryAfter := classifyFailure(failure)
	return s.update(func(state *OperationsState, now time.Time) error {
		for i := range state.Outbox {
			op := &state.Outbox[i]
			if op.ID != operationID {
				continue
			}
			if op.State != DeliveryExecuting || op.LeaseID != leaseID {
				return errors.New("stale or invalid outbox lease")
			}
			op.LeaseID, op.LeaseExpiresAt, op.LastFailureCode, op.UpdatedAt = "", time.Time{}, code, now
			if kind == FailurePermanent || op.Attempts >= policy.MaxAttempts {
				op.State, op.NextAttemptAt = DeliveryFailed, time.Time{}
				return nil
			}
			delay := backoff(policy, op.Attempts)
			if retryAfter > delay {
				delay = retryAfter
			}
			op.State, op.NextAttemptAt = DeliveryRetry, now.Add(delay)
			if kind == FailureRateLimit {
				checkpoint := &state.Checkpoints[checkpointIndex(state, op.BindingID, now)]
				checkpoint.RateLimitedUntil, checkpoint.UpdatedAt = now.Add(delay), now
			}
			return nil
		}
		return fmt.Errorf("outbox operation %q not found", operationID)
	})
}

// RunNextPush performs one provider-neutral delivery. The configured adapter
// is responsible for resolving the RuntimeBinding credential reference; the
// engine passes only the exact stored Preview to the narrow Adapter boundary.
func (s *OperationsStore) RunNextPush(ctx context.Context, adapter OperationsAdapter, policy RetryPolicy) (OutboxOperation, bool, error) {
	op, found, err := s.ClaimDue(policy)
	if err != nil || !found {
		return op, found, err
	}
	if adapter == nil {
		err = errors.New("adapter is required")
		_ = s.FailPush(op.ID, op.LeaseID, &DeliveryError{Kind: FailurePermanent, Code: "adapter_missing", Cause: err}, policy)
		return op, true, err
	}
	state, _, loadErr := s.Load()
	if loadErr != nil {
		_ = s.FailPush(op.ID, op.LeaseID, &DeliveryError{Kind: FailureTransient, Code: "state_read_failed", Cause: loadErr}, policy)
		return op, true, loadErr
	}
	binding, ok := runtimeBinding(state, op.BindingID)
	if !ok {
		err = fmt.Errorf("binding %q not found", op.BindingID)
		_ = s.FailPush(op.ID, op.LeaseID, &DeliveryError{Kind: FailurePermanent, Code: "binding_missing", Cause: err}, policy)
		return op, true, err
	}
	result, pushErr := adapter.PushOperation(ctx, PushOperationRequest{Binding: binding, Preview: op.Preview, IdempotencyKey: op.IdempotencyKey})
	if pushErr != nil {
		if stateErr := s.FailPush(op.ID, op.LeaseID, pushErr, policy); stateErr != nil {
			return op, true, errors.Join(pushErr, stateErr)
		}
		return op, true, pushErr
	}
	if strings.TrimSpace(result.RemoteID) == "" {
		err = errors.New("provider returned an invalid push result")
		if stateErr := s.FailPush(op.ID, op.LeaseID, &DeliveryError{Kind: FailurePermanent, Code: "invalid_push_result", Cause: err}, policy); stateErr != nil {
			return op, true, errors.Join(err, stateErr)
		}
		return op, true, err
	}
	if err := s.CompletePush(op.ID, op.LeaseID, result); err != nil {
		return op, true, err
	}
	return op, true, nil
}

// RunPullPage requests one bounded page from the saved checkpoint and commits
// its inbox events and next cursor atomically only after full validation.
func (s *OperationsStore) RunPullPage(ctx context.Context, adapter OperationsAdapter, bindingID string, limit int) ([]InboxEvent, error) {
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
	binding, ok := runtimeBinding(state, bindingID)
	if !ok {
		return nil, fmt.Errorf("binding %q not found", bindingID)
	}
	if binding.Binding.Direction == DirectionPush {
		return nil, fmt.Errorf("binding %q is push-only", bindingID)
	}
	checkpoint := checkpointFor(state, bindingID)
	page, err := adapter.PullOperation(ctx, PullOperationRequest{Binding: binding, Cursor: checkpoint.PullCursor, Limit: limit})
	if err != nil {
		return nil, err
	}
	if len(page.Changes) > limit {
		return nil, fmt.Errorf("adapter returned %d changes for limit %d", len(page.Changes), limit)
	}
	return s.ApplyPullPage(bindingID, page)
}

// ApplyPullPage validates the whole page before atomically inserting events and
// advancing its cursor. Duplicate exact events are harmless; an EventID reused
// for different bytes fails the page without moving the cursor.
func (s *OperationsStore) ApplyPullPage(bindingID string, page PullPage) ([]InboxEvent, error) {
	added := []InboxEvent{}
	err := s.update(func(state *OperationsState, now time.Time) error {
		binding, ok := runtimeBinding(*state, bindingID)
		if !ok {
			return fmt.Errorf("binding %q not found", bindingID)
		}
		if binding.Binding.Direction == DirectionPush {
			return fmt.Errorf("binding %q is push-only", bindingID)
		}
		if !page.Complete && strings.TrimSpace(page.NextCursor) == "" {
			return errors.New("an incomplete pull page requires a next cursor")
		}
		type prepared struct {
			change RemoteChange
			digest string
		}
		preparedEvents := make([]prepared, 0, len(page.Changes))
		seenPage := map[string]string{}
		for _, change := range page.Changes {
			if err := validateRemoteChange(binding.Binding, change); err != nil {
				return err
			}
			digest := digestValue(change)
			if prior, exists := seenPage[change.EventID]; exists && prior != digest {
				return fmt.Errorf("pull page reuses event id %q for different content", change.EventID)
			}
			seenPage[change.EventID] = digest
			for _, existing := range state.Inbox {
				if existing.BindingID == bindingID && existing.Change.EventID == change.EventID && existing.Digest != digest {
					return fmt.Errorf("event id %q conflicts with durable inbox content", change.EventID)
				}
			}
			preparedEvents = append(preparedEvents, prepared{change, digest})
		}
		for _, prepared := range preparedEvents {
			exists := false
			for _, existing := range state.Inbox {
				if existing.BindingID == bindingID && existing.Change.EventID == prepared.change.EventID {
					exists = true
					break
				}
			}
			if exists {
				continue
			}
			event := InboxEvent{ID: stableID("inbox", bindingID+"\x00"+prepared.change.EventID), BindingID: bindingID, Change: prepared.change, Digest: prepared.digest, State: InboxPending, ReceivedAt: now}
			state.Inbox = append(state.Inbox, event)
			added = append(added, event)
			if prepared.change.Source.Tombstone {
				upsertTombstone(state, Tombstone{ID: stableID("tombstone", bindingID+"\x00"+prepared.change.Source.Kind.String()+"\x00"+prepared.change.Source.ID), BindingID: bindingID, ArtifactKind: prepared.change.Source.Kind, SourceID: prepared.change.Source.ID, SourceRevision: prepared.change.Source.Revision, RemoteID: prepared.change.RemoteID, State: TombstoneObserved, CreatedAt: now})
			}
		}
		checkpoint := &state.Checkpoints[checkpointIndex(state, bindingID, now)]
		checkpoint.PullCursor, checkpoint.UpdatedAt = page.NextCursor, now
		return nil
	})
	return added, err
}

func upsertTombstone(state *OperationsState, next Tombstone) {
	for i := range state.Tombstones {
		if state.Tombstones[i].ID != next.ID {
			continue
		}
		// An acknowledged outbound deletion is stronger than a subsequent
		// replay observation. Otherwise retain the newest exact revision.
		if state.Tombstones[i].State == TombstoneAcknowledged && next.State != TombstoneAcknowledged {
			return
		}
		if state.Tombstones[i].OperationID != "" && next.OperationID == "" {
			return
		}
		if next.CreatedAt.Before(state.Tombstones[i].CreatedAt) {
			return
		}
		state.Tombstones[i] = next
		return
	}
	state.Tombstones = append(state.Tombstones, next)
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
	return s.update(func(state *OperationsState, now time.Time) error {
		for i := range state.Inbox {
			if state.Inbox[i].ID != eventID {
				continue
			}
			if state.Inbox[i].State == InboxApplied {
				return nil
			}
			state.Inbox[i].State, state.Inbox[i].AppliedAt = InboxApplied, now
			return nil
		}
		return fmt.Errorf("inbox event %q not found", eventID)
	})
}

func ValidateOperationsState(state OperationsState) error {
	if state.SchemaVersion <= 0 || state.SchemaVersion > OperationsStoreSchemaVersion {
		return fmt.Errorf("unsupported collaboration operations schema version %d", state.SchemaVersion)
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
}

// StateFileMode is a focused diagnostic used by setup/health surfaces.
func (s *OperationsStore) StateFileMode() (fs.FileMode, error) {
	info, err := os.Stat(filepath.Clean(s.path))
	if err != nil {
		return 0, err
	}
	return info.Mode().Perm(), nil
}
