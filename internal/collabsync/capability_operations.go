package collabsync

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/wiretime"
)

// CapabilityBinding is the provider-neutral operational identity shared by
// synchronization capabilities. Contract is the capability-owned, validated
// binding JSON; the operations runtime treats it as opaque and binds every
// review and delivery to its digest.
type CapabilityBinding struct {
	ID                 string              `json:"id"`
	Capability         string              `json:"capability"`
	Provider           string              `json:"provider"`
	Account            string              `json:"account"`
	Profile            string              `json:"profile"`
	LocalProject       string              `json:"local_project"`
	RemoteContainer    string              `json:"remote_container"`
	Direction          string              `json:"direction"`
	Authority          string              `json:"authority"`
	PushEnabled        bool                `json:"push_enabled"`
	PullEnabled        bool                `json:"pull_enabled"`
	MappingVersion     string              `json:"mapping_version"`
	CapabilityRevision string              `json:"capability_revision"`
	Credential         CredentialReference `json:"credential"`
	Contract           json.RawMessage     `json:"contract"`
	ContractDigest     string              `json:"contract_digest"`
	CreatedAt          time.Time           `json:"created_at"`
	UpdatedAt          time.Time           `json:"updated_at"`
}

type CapabilityReviewState string

const (
	CapabilityReviewPending  CapabilityReviewState = "pending"
	CapabilityReviewConsumed CapabilityReviewState = "consumed"
)

// CapabilityReview persists a capability-owned approval proof without
// interpreting its contents. Payload contains the exact reviewed envelope;
// PayloadDigest and binding/capability revisions prevent stale substitution.
type CapabilityReview struct {
	ID                 string                `json:"id"`
	Capability         string                `json:"capability"`
	BindingID          string                `json:"binding_id"`
	BindingDigest      string                `json:"binding_digest"`
	CapabilityRevision string                `json:"capability_revision"`
	PreviewDigest      string                `json:"preview_digest"`
	ApprovalDigest     string                `json:"approval_digest"`
	Payload            json.RawMessage       `json:"payload"`
	PayloadDigest      string                `json:"payload_digest"`
	Audit              *CapabilityAudit      `json:"audit,omitempty"`
	Deletion           *CapabilityDeletion   `json:"deletion,omitempty"`
	State              CapabilityReviewState `json:"state"`
	ConsumedBy         string                `json:"consumed_by,omitempty"`
	CreatedAt          time.Time             `json:"created_at"`
	ConsumedAt         time.Time             `json:"consumed_at,omitempty"`
}

// CapabilityOperation is one reviewed operation in the shared outbox. The
// stable idempotency key and lease survive retries and process crashes.
type CapabilityOperation struct {
	ID                 string           `json:"id"`
	Capability         string           `json:"capability"`
	BindingID          string           `json:"binding_id"`
	BindingDigest      string           `json:"binding_digest"`
	CapabilityRevision string           `json:"capability_revision"`
	ReviewID           string           `json:"review_id"`
	ReviewDigest       string           `json:"review_digest"`
	PreviewDigest      string           `json:"preview_digest"`
	Payload            json.RawMessage  `json:"payload"`
	PayloadDigest      string           `json:"payload_digest"`
	Audit              *CapabilityAudit `json:"audit,omitempty"`
	IdempotencyKey     string           `json:"idempotency_key"`
	// LegacyOperationID preserves the identity from a schema-v1-v3
	// collaboration outbox. Its idempotency key must remain stable across the
	// migration or an already-delivered provider mutation could be repeated.
	LegacyOperationID string                `json:"legacy_operation_id,omitempty"`
	State             DeliveryState         `json:"state"`
	Attempts          int                   `json:"attempts"`
	NextAttemptAt     time.Time             `json:"next_attempt_at,omitempty"`
	LeaseID           string                `json:"lease_id,omitempty"`
	LeaseExpiresAt    time.Time             `json:"lease_expires_at,omitempty"`
	LastFailureCode   string                `json:"last_failure_code,omitempty"`
	Result            *CapabilityPushResult `json:"result,omitempty"`
	CreatedAt         time.Time             `json:"created_at"`
	UpdatedAt         time.Time             `json:"updated_at"`
	// claimedBinding is an owned transient authorization snapshot for saved
	// delivery envelopes. It is never persisted or supplied by imported JSON.
	claimedBinding *CapabilityBinding
}

type CapabilityPushResult struct {
	RemoteID       string `json:"remote_id"`
	RemoteRevision string `json:"remote_revision,omitempty"`
	NextCursor     string `json:"next_cursor,omitempty"`
}

type CapabilityInboxEvent struct {
	ID             string              `json:"id"`
	Capability     string              `json:"capability"`
	BindingID      string              `json:"binding_id"`
	EventID        string              `json:"event_id"`
	RemoteID       string              `json:"remote_id"`
	RemoteRevision string              `json:"remote_revision"`
	Payload        json.RawMessage     `json:"payload"`
	PayloadDigest  string              `json:"payload_digest"`
	Deletion       *CapabilityDeletion `json:"deletion,omitempty"`
	State          InboxState          `json:"state"`
	ReceivedAt     time.Time           `json:"received_at"`
	AppliedAt      time.Time           `json:"applied_at,omitempty"`
}

type CapabilityReceipt struct {
	ID             string           `json:"id"`
	Capability     string           `json:"capability"`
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
	At             time.Time        `json:"at"`
}

type CapabilityConflict struct {
	ID             string    `json:"id"`
	Capability     string    `json:"capability"`
	BindingID      string    `json:"binding_id"`
	InboxEventID   string    `json:"inbox_event_id"`
	ObjectID       string    `json:"object_id"`
	Field          string    `json:"field,omitempty"`
	BaseRevision   string    `json:"base_revision"`
	LocalRevision  string    `json:"local_revision"`
	RemoteRevision string    `json:"remote_revision"`
	State          string    `json:"state"`
	CreatedAt      time.Time `json:"created_at"`
}

type CapabilityHealth struct {
	Capability       string    `json:"capability"`
	BindingID        string    `json:"binding_id"`
	State            string    `json:"state"`
	Queued           int       `json:"queued"`
	Retrying         int       `json:"retrying"`
	Failed           int       `json:"failed"`
	PendingInbox     int       `json:"pending_inbox"`
	PendingConflicts int       `json:"pending_conflicts"`
	RateLimitedUntil time.Time `json:"rate_limited_until,omitempty"`
	UpdatedAt        time.Time `json:"updated_at"`
}

// MarshalJSON omits RateLimitedUntil when zero (not currently rate-limited)
// -- the struct tag already said `,omitempty`, which never fires for a
// plain time.Time field.
func (h CapabilityHealth) MarshalJSON() ([]byte, error) {
	type wire CapabilityHealth
	return json.Marshal(struct {
		wire
		RateLimitedUntil *time.Time `json:"rate_limited_until,omitempty"`
	}{
		wire:             wire(h),
		RateLimitedUntil: wiretime.Ptr(h.RateLimitedUntil),
	})
}

type CapabilityPushRequest struct {
	Binding        CapabilityBinding `json:"binding"`
	Payload        json.RawMessage   `json:"payload"`
	PreviewDigest  string            `json:"preview_digest"`
	ReviewDigest   string            `json:"review_digest"`
	IdempotencyKey string            `json:"idempotency_key"`
}

type CapabilityRemoteEvent struct {
	EventID        string              `json:"event_id"`
	RemoteID       string              `json:"remote_id"`
	RemoteRevision string              `json:"remote_revision"`
	Payload        json.RawMessage     `json:"payload"`
	Deletion       *CapabilityDeletion `json:"deletion,omitempty"`
}

// CapabilityDeletion is the provider-neutral deletion identity retained by
// the shared runtime. Capability packages choose the object kind and revision;
// the transport only guarantees replay-safe tombstone lifecycle semantics.
type CapabilityDeletion struct {
	ObjectKind string `json:"object_kind"`
	ObjectID   string `json:"object_id"`
	Revision   string `json:"revision"`
}

type CapabilityTombstone struct {
	ID             string             `json:"id"`
	Capability     string             `json:"capability"`
	BindingID      string             `json:"binding_id"`
	Deletion       CapabilityDeletion `json:"deletion"`
	RemoteID       string             `json:"remote_id,omitempty"`
	OperationID    string             `json:"operation_id,omitempty"`
	State          TombstoneState     `json:"state"`
	CreatedAt      time.Time          `json:"created_at"`
	AcknowledgedAt time.Time          `json:"acknowledged_at,omitempty"`
}

type CapabilityPullRequest struct {
	Binding CapabilityBinding `json:"binding"`
	Cursor  string            `json:"cursor,omitempty"`
	Limit   int               `json:"limit"`
}

type CapabilityPullPage struct {
	Events     []CapabilityRemoteEvent `json:"events"`
	NextCursor string                  `json:"next_cursor,omitempty"`
	Complete   bool                    `json:"complete"`
}

// CapabilityOperationsAdapter is the sole runtime transport seam for every
// synchronization capability. Provider adapters receive reference-only
// credentials and opaque reviewed payloads; capability packages own their JSON
// contracts.
type CapabilityOperationsAdapter interface {
	PushCapability(context.Context, CapabilityPushRequest) (CapabilityPushResult, error)
	PullCapability(context.Context, CapabilityPullRequest) (CapabilityPullPage, error)
}

func validCapabilityName(value string) bool {
	if value == "" || len(value) > 64 {
		return false
	}
	for _, r := range value {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_') {
			return false
		}
	}
	return true
}

func rawDigest(raw json.RawMessage) string {
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return ""
	}
	canonical, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(canonical)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func validProofDigest(value string) bool {
	if !strings.HasPrefix(value, "sha256:") || len(value) != len("sha256:")+64 {
		return false
	}
	_, err := hex.DecodeString(strings.TrimPrefix(value, "sha256:"))
	return err == nil
}

func validateCapabilityDeletion(deletion *CapabilityDeletion) error {
	if deletion == nil {
		return nil
	}
	if strings.TrimSpace(deletion.ObjectKind) == "" || strings.TrimSpace(deletion.ObjectID) == "" || strings.TrimSpace(deletion.Revision) == "" {
		return errors.New("capability deletion kind, object id, and revision are required")
	}
	return nil
}

func validateCapabilityAudit(audit *CapabilityAudit) error {
	if audit == nil {
		return nil
	}
	if audit.SchemaVersion != 1 || !validProofDigest(audit.AudienceDigest) || !validProofDigest(audit.Digest) {
		return errors.New("capability audit identity is invalid")
	}
	want, err := capabilityAuditDigest(*audit)
	if err != nil || subtle.ConstantTimeCompare([]byte(want), []byte(audit.Digest)) != 1 {
		return errors.New("capability audit digest is invalid")
	}
	return nil
}

func cloneCapabilityAudit(audit *CapabilityAudit) *CapabilityAudit {
	if audit == nil {
		return nil
	}
	cloned := *audit
	return &cloned
}

func capabilityTombstoneID(capability, bindingID string, deletion CapabilityDeletion) string {
	return stableID("capability-tombstone", capability+"\x00"+bindingID+"\x00"+deletion.ObjectKind+"\x00"+deletion.ObjectID)
}

func upsertCapabilityTombstone(state *OperationsState, next CapabilityTombstone) error {
	for i := range state.CapabilityTombstones {
		current := &state.CapabilityTombstones[i]
		if current.ID != next.ID {
			continue
		}
		if current.Capability != next.Capability || current.BindingID != next.BindingID || current.Deletion.ObjectKind != next.Deletion.ObjectKind || current.Deletion.ObjectID != next.Deletion.ObjectID {
			return fmt.Errorf("capability tombstone %q identity collision", next.ID)
		}
		if current.State == TombstoneAcknowledged && next.State != TombstoneAcknowledged {
			return nil
		}
		if current.OperationID != "" && next.OperationID == "" {
			return nil
		}
		if next.CreatedAt.Before(current.CreatedAt) {
			return nil
		}
		*current = next
		return nil
	}
	state.CapabilityTombstones = append(state.CapabilityTombstones, next)
	return nil
}

func capabilityBinding(state OperationsState, capability, id string) (CapabilityBinding, bool) {
	for _, binding := range state.CapabilityBindings {
		if binding.Capability == capability && binding.ID == id {
			return binding, true
		}
	}
	return CapabilityBinding{}, false
}

func (s *OperationsStore) SaveCapabilityBinding(binding CapabilityBinding) error {
	binding.Capability = strings.TrimSpace(binding.Capability)
	binding.ID = strings.TrimSpace(binding.ID)
	binding.Contract = append(json.RawMessage(nil), binding.Contract...)
	binding.ContractDigest = ""
	if err := validateCapabilityBinding(binding); err != nil {
		return err
	}
	binding.ContractDigest = rawDigest(binding.Contract)
	return s.update(func(state *OperationsState, now time.Time) error {
		for i := range state.CapabilityBindings {
			current := &state.CapabilityBindings[i]
			if current.Capability != binding.Capability || current.ID != binding.ID {
				continue
			}
			bindingChanged := current.ContractDigest != binding.ContractDigest || current.CapabilityRevision != binding.CapabilityRevision
			if bindingChanged {
				for _, op := range state.CapabilityOutbox {
					if op.Capability == binding.Capability && op.BindingID == binding.ID && op.State != DeliveryDone && op.State != DeliveryFailed {
						return fmt.Errorf("binding %q has pending outbox operations; contract or capability changes are refused", binding.ID)
					}
				}
				for _, review := range state.CapabilityReviews {
					if review.Capability == binding.Capability && review.BindingID == binding.ID && review.State == CapabilityReviewPending {
						return fmt.Errorf("binding %q has a pending capability review; contract or capability changes are refused", binding.ID)
					}
				}
				checkpoint := &state.Checkpoints[checkpointIndex(state, capabilityCheckpointID(binding.Capability, binding.ID), now)]
				// Cursors and rate limits belong to the provider/container
				// contract that produced them. A successful retarget starts a
				// new pull/push stream while terminal reviews and operations
				// remain immutable historical evidence.
				checkpoint.PullCursor, checkpoint.PushCursor, checkpoint.RateLimitedUntil, checkpoint.UpdatedAt = "", "", time.Time{}, now
			}
			binding.CreatedAt, binding.UpdatedAt = current.CreatedAt, now
			*current = binding
			return nil
		}
		binding.CreatedAt, binding.UpdatedAt = now, now
		state.CapabilityBindings = append(state.CapabilityBindings, binding)
		state.Checkpoints = append(state.Checkpoints, BindingCheckpoint{BindingID: capabilityCheckpointID(binding.Capability, binding.ID), UpdatedAt: now})
		return nil
	})
}

// CapabilityBindingImportReport describes one all-or-nothing import into a
// capability's shared schema-v4 binding collection.
type CapabilityBindingImportReport struct {
	Created int `json:"created"`
	Reused  int `json:"reused"`
}

// ImportCapabilityBindingsExact lets a capability derive an import from the
// exact binding snapshot held under the operations-store lock. Existing
// bindings are immutable through this seam: an exact replay is reused, while
// any attempt to change the same identity is refused. This is intentionally
// narrower than SaveCapabilityBinding so migrations cannot silently overwrite
// live state or race another importer between their collision check and write.
func (s *OperationsStore) ImportCapabilityBindingsExact(capability string, build func([]CapabilityBinding) ([]CapabilityBinding, error)) (CapabilityBindingImportReport, error) {
	capability = strings.TrimSpace(capability)
	if !validCapabilityName(capability) {
		return CapabilityBindingImportReport{}, fmt.Errorf("invalid capability %q", capability)
	}
	if build == nil {
		return CapabilityBindingImportReport{}, errors.New("capability binding import builder is required")
	}
	var pending CapabilityBindingImportReport
	err := s.update(func(state *OperationsState, now time.Time) error {
		existing := make([]CapabilityBinding, 0)
		for _, binding := range state.CapabilityBindings {
			if binding.Capability == capability {
				existing = append(existing, cloneCapabilityBinding(binding))
			}
		}
		proposed, err := build(existing)
		if err != nil {
			return err
		}
		seen := make(map[string]CapabilityBinding, len(proposed))
		for i := range proposed {
			binding := cloneCapabilityBinding(proposed[i])
			binding.Capability = strings.TrimSpace(binding.Capability)
			binding.ID = strings.TrimSpace(binding.ID)
			binding.ContractDigest = ""
			if binding.Capability != capability {
				return fmt.Errorf("binding %q belongs to capability %q, not %q", binding.ID, binding.Capability, capability)
			}
			if err := validateCapabilityBinding(binding); err != nil {
				return fmt.Errorf("binding %q: %w", binding.ID, err)
			}
			binding.ContractDigest = rawDigest(binding.Contract)
			if prior, ok := seen[binding.ID]; ok {
				if !sameImportedCapabilityBinding(prior, binding) {
					return fmt.Errorf("capability binding import identity collision for %q", binding.ID)
				}
				continue
			}
			seen[binding.ID] = binding
		}
		for _, binding := range seen {
			if current, ok := capabilityBinding(*state, capability, binding.ID); ok {
				if !sameImportedCapabilityBinding(current, binding) {
					return fmt.Errorf("capability binding %q already exists with different state", binding.ID)
				}
				pending.Reused++
				continue
			}
			binding.CreatedAt, binding.UpdatedAt = now, now
			state.CapabilityBindings = append(state.CapabilityBindings, binding)
			state.Checkpoints = append(state.Checkpoints, BindingCheckpoint{BindingID: capabilityCheckpointID(capability, binding.ID), UpdatedAt: now})
			pending.Created++
		}
		return nil
	})
	if err != nil {
		return CapabilityBindingImportReport{}, err
	}
	return pending, nil
}

func cloneCapabilityBinding(binding CapabilityBinding) CapabilityBinding {
	binding.Contract = append(json.RawMessage(nil), binding.Contract...)
	return binding
}

func sameImportedCapabilityBinding(left, right CapabilityBinding) bool {
	left.CreatedAt, left.UpdatedAt = time.Time{}, time.Time{}
	right.CreatedAt, right.UpdatedAt = time.Time{}, time.Time{}
	return canonicalJSON(left) == canonicalJSON(right)
}

func capabilityCheckpointID(capability, bindingID string) string {
	return "capability:" + capability + ":" + bindingID
}

func validateCapabilityBinding(binding CapabilityBinding) error {
	if !validCapabilityName(binding.Capability) {
		return fmt.Errorf("invalid capability %q", binding.Capability)
	}
	for name, value := range map[string]string{"binding id": binding.ID, "provider": binding.Provider, "account": binding.Account, "Profile": binding.Profile, "local project": binding.LocalProject, "remote container": binding.RemoteContainer, "direction": binding.Direction, "authority": binding.Authority, "mapping version": binding.MappingVersion, "capability revision": binding.CapabilityRevision} {
		if strings.TrimSpace(value) == "" {
			return fmt.Errorf("%s is required", name)
		}
	}
	if binding.Credential.Profile != binding.Profile {
		return errors.New("credential Profile does not match capability binding Profile")
	}
	if binding.Credential.Reference != "" && !credentialEnvName.MatchString(binding.Credential.Reference) && !(strings.HasPrefix(binding.Credential.Reference, "keychain:") && strings.TrimSpace(strings.TrimPrefix(binding.Credential.Reference, "keychain:")) != "" && !strings.ContainsAny(binding.Credential.Reference, "\r\n")) {
		return errors.New("credential reference must be an environment variable name or keychain:item; secret values are not accepted")
	}
	if !json.Valid(binding.Contract) {
		return errors.New("capability binding contract must be valid JSON")
	}
	if !binding.PushEnabled && !binding.PullEnabled {
		return errors.New("capability binding must enable push, pull, or both")
	}
	if binding.ContractDigest != "" && binding.ContractDigest != rawDigest(binding.Contract) {
		return errors.New("capability binding contract digest is invalid")
	}
	return nil
}

func (s *OperationsStore) SaveCapabilityReview(review CapabilityReview) (CapabilityReview, bool, error) {
	review.Payload = append(json.RawMessage(nil), review.Payload...)
	if !validCapabilityName(review.Capability) || review.BindingID == "" || !validProofDigest(review.PreviewDigest) || !validProofDigest(review.ApprovalDigest) || !json.Valid(review.Payload) {
		return CapabilityReview{}, false, errors.New("capability review identity, approval, and valid payload are required")
	}
	if err := validateCapabilityDeletion(review.Deletion); err != nil {
		return CapabilityReview{}, false, err
	}
	if err := validateCapabilityAudit(review.Audit); err != nil {
		return CapabilityReview{}, false, err
	}
	review.PayloadDigest = rawDigest(review.Payload)
	review.ID = stableID("capability-review", review.Capability+"\x00"+review.BindingID+"\x00"+review.ApprovalDigest)
	review.State = CapabilityReviewPending
	var result CapabilityReview
	created := false
	err := s.update(func(state *OperationsState, now time.Time) error {
		binding, ok := capabilityBinding(*state, review.Capability, review.BindingID)
		if !ok {
			return fmt.Errorf("binding %q not found for capability %q", review.BindingID, review.Capability)
		}
		if review.BindingDigest != binding.ContractDigest || review.CapabilityRevision != binding.CapabilityRevision {
			return errors.New("capability review does not match the current binding or capability evidence")
		}
		for _, existing := range state.CapabilityReviews {
			if existing.ID != review.ID {
				continue
			}
			if existing.PayloadDigest != review.PayloadDigest || existing.PreviewDigest != review.PreviewDigest || canonicalJSON(existing.Deletion) != canonicalJSON(review.Deletion) || canonicalJSON(existing.Audit) != canonicalJSON(review.Audit) {
				return errors.New("capability review identity collision")
			}
			result = existing
			return nil
		}
		review.CreatedAt = now
		state.CapabilityReviews = append(state.CapabilityReviews, review)
		result, created = review, true
		return nil
	})
	return result, created, err
}

func capabilityOperationIdentity(review CapabilityReview) string {
	return stableID("capability-outbox", review.Capability+"\x00"+review.BindingID+"\x00"+review.ApprovalDigest)
}

// ConsumeCapabilityReview atomically changes one durable approval from pending
// to consumed and creates its outbox operation. Exact replay returns the same
// operation; a stale binding or different approval cannot mutate state.
func (s *OperationsStore) ConsumeCapabilityReview(capability, reviewID, approvedDigest string) (CapabilityOperation, bool, error) {
	var result CapabilityOperation
	created := false
	err := s.update(func(state *OperationsState, now time.Time) error {
		var review *CapabilityReview
		for i := range state.CapabilityReviews {
			if state.CapabilityReviews[i].Capability == capability && state.CapabilityReviews[i].ID == reviewID {
				review = &state.CapabilityReviews[i]
				break
			}
		}
		if review == nil {
			return fmt.Errorf("capability review %q not found", reviewID)
		}
		if approvedDigest == "" || review.ApprovalDigest != approvedDigest {
			return errors.New("approval digest does not match the durable capability review")
		}
		binding, ok := capabilityBinding(*state, capability, review.BindingID)
		if !ok || binding.ContractDigest != review.BindingDigest || binding.CapabilityRevision != review.CapabilityRevision {
			return errors.New("durable capability review is stale for the current binding")
		}
		if !binding.PushEnabled {
			return errors.New("capability binding is pull-only")
		}
		id := capabilityOperationIdentity(*review)
		for _, existing := range state.CapabilityOutbox {
			if existing.ID == id {
				if existing.ReviewID != review.ID || existing.PayloadDigest != review.PayloadDigest {
					return errors.New("capability outbox identity collision")
				}
				result = existing
				return nil
			}
		}
		if review.State != CapabilityReviewPending {
			return errors.New("capability review was consumed without its durable operation")
		}
		result = CapabilityOperation{ID: id, Capability: capability, BindingID: review.BindingID, BindingDigest: review.BindingDigest, CapabilityRevision: review.CapabilityRevision, ReviewID: review.ID, ReviewDigest: review.ApprovalDigest, PreviewDigest: review.PreviewDigest, Payload: append(json.RawMessage(nil), review.Payload...), PayloadDigest: review.PayloadDigest, Audit: cloneCapabilityAudit(review.Audit), IdempotencyKey: stableID("idem", id), State: DeliveryQueued, CreatedAt: now, UpdatedAt: now}
		state.CapabilityOutbox = append(state.CapabilityOutbox, result)
		if review.Deletion != nil {
			deletion := *review.Deletion
			if err := upsertCapabilityTombstone(state, CapabilityTombstone{ID: capabilityTombstoneID(capability, review.BindingID, deletion), Capability: capability, BindingID: review.BindingID, Deletion: deletion, OperationID: id, State: TombstonePending, CreatedAt: now}); err != nil {
				return err
			}
		}
		review.State, review.ConsumedBy, review.ConsumedAt = CapabilityReviewConsumed, id, now
		created = true
		return nil
	})
	return result, created, err
}

func (s *OperationsStore) ClaimCapabilityDue(capability string, policy RetryPolicy) (CapabilityOperation, bool, error) {
	return s.claimCapabilityDue(capability, "", policy)
}

// ClaimCapabilityOperation claims only the reviewed operation requested by a
// product Apply action. It never falls back to another due operation, nor
// expires leases belonging to other operations in the shared capability queue.
func (s *OperationsStore) ClaimCapabilityOperation(capability, operationID string, policy RetryPolicy) (CapabilityOperation, bool, error) {
	if !validCapabilityName(capability) || strings.TrimSpace(operationID) == "" {
		return CapabilityOperation{}, false, errors.New("capability and operation id are required")
	}
	return s.claimCapabilityDue(capability, operationID, policy)
}

func (s *OperationsStore) claimCapabilityDue(capability, operationID string, policy RetryPolicy) (CapabilityOperation, bool, error) {
	return s.claimCapabilityDueChecked(capability, operationID, policy, nil)
}

// A product recovery review must be checked under the SAME lock as its lease
// claim. Checking a snapshot before RunCapabilityPush leaves a substitution
// window for a concurrent binding/operation update.
func (s *OperationsStore) claimCapabilityDueChecked(capability, operationID string, policy RetryPolicy, check func(OperationsState, time.Time) error) (CapabilityOperation, bool, error) {
	policy = policy.normalized()
	var claimed CapabilityOperation
	found := false
	err := s.update(func(state *OperationsState, now time.Time) error {
		if check != nil {
			if err := check(*state, now); err != nil {
				return err
			}
		}
		for i := range state.CapabilityOutbox {
			op := &state.CapabilityOutbox[i]
			if op.Capability == capability && (operationID == "" || op.ID == operationID) && op.State == DeliveryExecuting && !op.LeaseExpiresAt.After(now) {
				op.State, op.LeaseID, op.LeaseExpiresAt, op.NextAttemptAt, op.LastFailureCode, op.UpdatedAt = DeliveryRetry, "", time.Time{}, now, "lease_expired", now
			}
		}
		for i := range state.CapabilityOutbox {
			op := &state.CapabilityOutbox[i]
			if op.Capability != capability || operationID != "" && op.ID != operationID || op.State != DeliveryQueued && op.State != DeliveryRetry || op.NextAttemptAt.After(now) {
				continue
			}
			checkpoint := checkpointFor(*state, capabilityCheckpointID(capability, op.BindingID))
			if checkpoint.RateLimitedUntil.After(now) {
				continue
			}
			binding, err := savedLocalMarkdownCommentDeliveryClaimBinding(*state, *op)
			if err != nil {
				return err
			}
			op.Attempts++
			op.State = DeliveryExecuting
			op.LeaseID = stableID("lease", op.ID+"\x00"+fmt.Sprint(op.Attempts)+"\x00"+now.Format(time.RFC3339Nano))
			op.LeaseExpiresAt, op.UpdatedAt = now.Add(policy.Lease), now
			claimed, found = *op, true
			claimed.claimedBinding = binding
			if binding != nil {
				claimed.Payload = append(json.RawMessage(nil), op.Payload...)
			}
			return nil
		}
		return nil
	})
	return claimed, found, err
}

func (s *OperationsStore) CompleteCapabilityPush(operationID, leaseID string, result CapabilityPushResult) error {
	if strings.TrimSpace(result.RemoteID) == "" {
		return errors.New("capability push result remote id is required")
	}
	return s.update(func(state *OperationsState, now time.Time) error {
		for i := range state.CapabilityOutbox {
			op := &state.CapabilityOutbox[i]
			if op.ID != operationID {
				continue
			}
			if op.State != DeliveryExecuting || op.LeaseID == "" || op.LeaseID != leaseID {
				return errors.New("stale or invalid capability outbox lease")
			}
			op.State, op.Result, op.LeaseID, op.LeaseExpiresAt, op.NextAttemptAt, op.LastFailureCode, op.UpdatedAt = DeliveryDone, &result, "", time.Time{}, time.Time{}, "", now
			checkpoint := &state.Checkpoints[checkpointIndex(state, capabilityCheckpointID(op.Capability, op.BindingID), now)]
			if result.NextCursor != "" {
				checkpoint.PushCursor = result.NextCursor
			}
			checkpoint.UpdatedAt = now
			receipt := CapabilityReceipt{ID: stableID("capability-receipt", "push\x00"+op.ID), Capability: op.Capability, BindingID: op.BindingID, OperationID: op.ID, Status: string(DeliveryDone), PreviewDigest: op.PreviewDigest, ReviewDigest: op.ReviewDigest, RemoteID: result.RemoteID, RemoteRevision: result.RemoteRevision, Audit: cloneCapabilityAudit(op.Audit), At: now}
			upsertCapabilityReceipt(state, receipt)
			for i := range state.CapabilityTombstones {
				if state.CapabilityTombstones[i].OperationID == op.ID {
					state.CapabilityTombstones[i].State = TombstoneAcknowledged
					state.CapabilityTombstones[i].RemoteID = result.RemoteID
					state.CapabilityTombstones[i].AcknowledgedAt = now
				}
			}
			return nil
		}
		return fmt.Errorf("capability outbox operation %q not found", operationID)
	})
}

func (s *OperationsStore) FailCapabilityPush(operationID, leaseID string, failure error, policy RetryPolicy) error {
	if failure == nil {
		return errors.New("delivery failure is required")
	}
	policy = policy.normalized()
	kind, code, retryAfter := classifyFailure(failure)
	return s.update(func(state *OperationsState, now time.Time) error {
		for i := range state.CapabilityOutbox {
			op := &state.CapabilityOutbox[i]
			if op.ID != operationID {
				continue
			}
			if op.State != DeliveryExecuting || op.LeaseID != leaseID {
				return errors.New("stale or invalid capability outbox lease")
			}
			op.LeaseID, op.LeaseExpiresAt, op.LastFailureCode, op.UpdatedAt = "", time.Time{}, code, now
			if kind == FailurePermanent || op.Attempts >= policy.MaxAttempts {
				op.State, op.NextAttemptAt = DeliveryFailed, time.Time{}
				upsertCapabilityReceipt(state, CapabilityReceipt{ID: stableID("capability-receipt", "push\x00"+op.ID), Capability: op.Capability, BindingID: op.BindingID, OperationID: op.ID, Status: string(DeliveryFailed), PreviewDigest: op.PreviewDigest, ReviewDigest: op.ReviewDigest, FailureCode: code, Audit: cloneCapabilityAudit(op.Audit), At: now})
				return nil
			}
			delay := backoff(policy, op.Attempts)
			if retryAfter > delay {
				delay = retryAfter
			}
			op.State, op.NextAttemptAt = DeliveryRetry, now.Add(delay)
			if kind == FailureRateLimit {
				checkpoint := &state.Checkpoints[checkpointIndex(state, capabilityCheckpointID(op.Capability, op.BindingID), now)]
				checkpoint.RateLimitedUntil, checkpoint.UpdatedAt = now.Add(delay), now
			}
			return nil
		}
		return fmt.Errorf("capability outbox operation %q not found", operationID)
	})
}

func (s *OperationsStore) RunNextCapabilityPush(ctx context.Context, capability string, adapter CapabilityOperationsAdapter, policy RetryPolicy) (CapabilityOperation, bool, error) {
	op, found, err := s.ClaimCapabilityDue(capability, policy)
	return s.runClaimedCapabilityPush(ctx, capability, op, found, err, adapter, policy)
}

// RunCapabilityPush delivers only operationID. A not-yet-due retry, active
// lease, or missing operation returns found=false without invoking an adapter.
func (s *OperationsStore) RunCapabilityPush(ctx context.Context, capability, operationID string, adapter CapabilityOperationsAdapter, policy RetryPolicy) (CapabilityOperation, bool, error) {
	op, found, err := s.ClaimCapabilityOperation(capability, operationID, policy)
	return s.runClaimedCapabilityPush(ctx, capability, op, found, err, adapter, policy)
}

func (s *OperationsStore) runClaimedCapabilityPush(ctx context.Context, capability string, op CapabilityOperation, found bool, err error, adapter CapabilityOperationsAdapter, policy RetryPolicy) (CapabilityOperation, bool, error) {
	if err != nil || !found {
		return op, found, err
	}
	if adapter == nil {
		err = errors.New("adapter is required")
		_ = s.FailCapabilityPush(op.ID, op.LeaseID, &DeliveryError{Kind: FailurePermanent, Code: "adapter_missing", Cause: err}, policy)
		return op, true, err
	}
	var binding CapabilityBinding
	payload := append(json.RawMessage(nil), op.Payload...)
	var saved bool
	var plan SavedLocalMarkdownCommentDeliveryPlan
	if capability == CollaborationCapability {
		plan, saved, err = savedLocalMarkdownCommentDeliveryPayload(op.Payload)
		if err != nil {
			_ = s.FailCapabilityPush(op.ID, op.LeaseID, &DeliveryError{Kind: FailurePermanent, Code: "invalid_saved_proof", Cause: err}, policy)
			return op, true, err
		}
	}
	if saved {
		// Never reload the destination after claim. A concurrent update cannot
		// replace the exact binding authorized while the lease was acquired.
		if op.claimedBinding == nil {
			err = errors.New("saved Local Markdown Comment delivery lacks its captured claim binding")
			_ = s.FailCapabilityPush(op.ID, op.LeaseID, &DeliveryError{Kind: FailurePermanent, Code: "saved_claim_missing", Cause: err}, policy)
			return op, true, err
		}
		binding = cloneCapabilityBinding(*op.claimedBinding)
		payload, err = capabilityPreviewPayload(plan.Inspection.Preview)
		if err != nil {
			return op, true, errors.New("saved Local Markdown Comment delivery cannot encode its adapter payload")
		}
	} else {
		state, _, loadErr := s.Load()
		if loadErr != nil {
			_ = s.FailCapabilityPush(op.ID, op.LeaseID, &DeliveryError{Kind: FailureTransient, Code: "state_read_failed", Cause: loadErr}, policy)
			return op, true, loadErr
		}
		var ok bool
		binding, ok = capabilityBinding(state, capability, op.BindingID)
		if !ok {
			err = fmt.Errorf("binding %q not found", op.BindingID)
			_ = s.FailCapabilityPush(op.ID, op.LeaseID, &DeliveryError{Kind: FailurePermanent, Code: "binding_missing", Cause: err}, policy)
			return op, true, err
		}
	}
	result, pushErr := adapter.PushCapability(ctx, CapabilityPushRequest{Binding: binding, Payload: payload, PreviewDigest: op.PreviewDigest, ReviewDigest: op.ReviewDigest, IdempotencyKey: op.IdempotencyKey})
	if pushErr != nil {
		if stateErr := s.FailCapabilityPush(op.ID, op.LeaseID, pushErr, policy); stateErr != nil {
			return op, true, errors.Join(pushErr, stateErr)
		}
		return op, true, pushErr
	}
	if strings.TrimSpace(result.RemoteID) == "" {
		err = errors.New("provider returned an invalid capability push result")
		if stateErr := s.FailCapabilityPush(op.ID, op.LeaseID, &DeliveryError{Kind: FailurePermanent, Code: "invalid_push_result", Cause: err}, policy); stateErr != nil {
			return op, true, errors.Join(err, stateErr)
		}
		return op, true, err
	}
	if err := s.CompleteCapabilityPush(op.ID, op.LeaseID, result); err != nil {
		return op, true, err
	}
	return op, true, nil
}

func (s *OperationsStore) ApplyCapabilityPullPage(capability, bindingID string, page CapabilityPullPage) ([]CapabilityInboxEvent, error) {
	return s.applyCapabilityPullPage(capability, bindingID, page, nil)
}

// A Run page belongs to the configuration and Pull cursor captured before
// provider I/O. Compare both under the same lock as the inbox/cursor commit;
// timestamps and Push-only checkpoint changes do not invalidate a Pull.
// Equal or reused cursors are not an ordering token or ABA protection.
func (s *OperationsStore) applyCapabilityPullPage(capability, bindingID string, page CapabilityPullPage, captured *CapabilityPullRequest) ([]CapabilityInboxEvent, error) {
	added := []CapabilityInboxEvent{}
	err := s.update(func(state *OperationsState, now time.Time) error {
		binding, ok := capabilityBinding(*state, capability, bindingID)
		if !ok {
			return fmt.Errorf("binding %q not found for capability %q", bindingID, capability)
		}
		if captured != nil {
			if !sameImportedCapabilityBinding(binding, captured.Binding) {
				return fmt.Errorf("capability pull binding %q changed during the provider request; retry Pull with the current binding", bindingID)
			}
			if checkpointFor(*state, capabilityCheckpointID(capability, bindingID)).PullCursor != captured.Cursor {
				return fmt.Errorf("capability pull cursor for binding %q changed during the provider request; retry Pull from the current cursor", bindingID)
			}
		}
		if !binding.PullEnabled {
			return errors.New("capability binding is push-only")
		}
		if !page.Complete && strings.TrimSpace(page.NextCursor) == "" {
			return errors.New("an incomplete capability pull page requires a next cursor")
		}
		seen := map[string]string{}
		for _, event := range page.Events {
			if event.EventID == "" || event.RemoteID == "" || event.RemoteRevision == "" || !json.Valid(event.Payload) {
				return errors.New("capability event identity, revision, and valid payload are required")
			}
			if err := validateCapabilityDeletion(event.Deletion); err != nil {
				return err
			}
			digest := rawDigest(event.Payload)
			if prior, ok := seen[event.EventID]; ok && prior != digest {
				return fmt.Errorf("capability pull page reuses event id %q for different content", event.EventID)
			}
			seen[event.EventID] = digest
			for _, existing := range state.CapabilityInbox {
				if existing.Capability == capability && existing.BindingID == bindingID && existing.EventID == event.EventID && (existing.PayloadDigest != digest || canonicalJSON(existing.Deletion) != canonicalJSON(event.Deletion)) {
					return fmt.Errorf("capability event id %q conflicts with durable inbox content", event.EventID)
				}
			}
		}
		for _, event := range page.Events {
			digest := rawDigest(event.Payload)
			exists := false
			for _, existing := range state.CapabilityInbox {
				if existing.Capability == capability && existing.BindingID == bindingID && existing.EventID == event.EventID {
					exists = true
					break
				}
			}
			if exists {
				continue
			}
			stored := CapabilityInboxEvent{ID: stableID("capability-inbox", capability+"\x00"+bindingID+"\x00"+event.EventID), Capability: capability, BindingID: bindingID, EventID: event.EventID, RemoteID: event.RemoteID, RemoteRevision: event.RemoteRevision, Payload: append(json.RawMessage(nil), event.Payload...), PayloadDigest: digest, Deletion: event.Deletion, State: InboxPending, ReceivedAt: now}
			state.CapabilityInbox = append(state.CapabilityInbox, stored)
			added = append(added, stored)
			if event.Deletion != nil {
				deletion := *event.Deletion
				if err := upsertCapabilityTombstone(state, CapabilityTombstone{ID: capabilityTombstoneID(capability, bindingID, deletion), Capability: capability, BindingID: bindingID, Deletion: deletion, RemoteID: event.RemoteID, State: TombstoneObserved, CreatedAt: now}); err != nil {
					return err
				}
			}
		}
		checkpoint := &state.Checkpoints[checkpointIndex(state, capabilityCheckpointID(capability, bindingID), now)]
		checkpoint.PullCursor, checkpoint.UpdatedAt = page.NextCursor, now
		return nil
	})
	return added, err
}

func (s *OperationsStore) RunCapabilityPullPage(ctx context.Context, capability, bindingID string, limit int, adapter CapabilityOperationsAdapter) ([]CapabilityInboxEvent, error) {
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
	binding, ok := capabilityBinding(state, capability, bindingID)
	if !ok {
		return nil, fmt.Errorf("binding %q not found for capability %q", bindingID, capability)
	}
	checkpoint := checkpointFor(state, capabilityCheckpointID(capability, bindingID))
	captured := CapabilityPullRequest{Binding: cloneCapabilityBinding(binding), Cursor: checkpoint.PullCursor, Limit: limit}
	page, err := adapter.PullCapability(ctx, CapabilityPullRequest{Binding: binding, Cursor: checkpoint.PullCursor, Limit: limit})
	if err != nil {
		return nil, err
	}
	if len(page.Events) > limit {
		return nil, fmt.Errorf("adapter returned %d events for limit %d", len(page.Events), limit)
	}
	return s.applyCapabilityPullPage(capability, bindingID, page, &captured)
}

func (s *OperationsStore) RecordCapabilityConflict(conflict CapabilityConflict) (CapabilityConflict, bool, error) {
	conflict.ID = stableID("capability-conflict", conflict.Capability+"\x00"+conflict.BindingID+"\x00"+conflict.InboxEventID+"\x00"+conflict.ObjectID+"\x00"+conflict.Field+"\x00"+conflict.LocalRevision+"\x00"+conflict.RemoteRevision)
	conflict.State = "pending"
	var result CapabilityConflict
	created := false
	err := s.update(func(state *OperationsState, now time.Time) error {
		if _, ok := capabilityBinding(*state, conflict.Capability, conflict.BindingID); !ok {
			return CapabilityBindingError(conflict.BindingID)
		}
		inboxFound := false
		for _, event := range state.CapabilityInbox {
			if event.ID == conflict.InboxEventID && event.Capability == conflict.Capability && event.BindingID == conflict.BindingID {
				inboxFound = true
				break
			}
		}
		if !inboxFound {
			return fmt.Errorf("capability inbox event %q not found", conflict.InboxEventID)
		}
		for _, existing := range state.CapabilityConflicts {
			if existing.ID == conflict.ID {
				result = existing
				return nil
			}
		}
		conflict.CreatedAt = now
		state.CapabilityConflicts = append(state.CapabilityConflicts, conflict)
		result, created = conflict, true
		return nil
	})
	return result, created, err
}

func (s *OperationsStore) MarkCapabilityInboxApplied(capability, eventID string) error {
	return s.update(func(state *OperationsState, now time.Time) error {
		for i := range state.CapabilityInbox {
			event := &state.CapabilityInbox[i]
			if event.Capability != capability || event.ID != eventID {
				continue
			}
			if event.State == InboxApplied {
				return nil
			}
			event.State, event.AppliedAt = InboxApplied, now
			upsertCapabilityReceipt(state, CapabilityReceipt{ID: stableID("capability-receipt", "pull\x00"+event.ID), Capability: event.Capability, BindingID: event.BindingID, InboxEventID: event.ID, Status: string(InboxApplied), RemoteID: event.RemoteID, RemoteRevision: event.RemoteRevision, At: now})
			return nil
		}
		return fmt.Errorf("capability inbox event %q not found", eventID)
	})
}

func CapabilityBindingError(id string) error {
	return fmt.Errorf("capability binding %q not found", id)
}

func (s *OperationsStore) CapabilityHealth(capability string) ([]CapabilityHealth, error) {
	state, _, err := s.Load()
	if err != nil {
		return nil, err
	}
	result := []CapabilityHealth{}
	for _, binding := range state.CapabilityBindings {
		if binding.Capability != capability {
			continue
		}
		health := CapabilityHealth{Capability: capability, BindingID: binding.ID, State: "healthy", UpdatedAt: binding.UpdatedAt}
		for _, op := range state.CapabilityOutbox {
			if op.Capability != capability || op.BindingID != binding.ID {
				continue
			}
			switch op.State {
			case DeliveryQueued, DeliveryExecuting:
				health.Queued++
			case DeliveryRetry:
				health.Retrying++
			case DeliveryFailed:
				health.Failed++
			}
			if op.UpdatedAt.After(health.UpdatedAt) {
				health.UpdatedAt = op.UpdatedAt
			}
		}
		for _, event := range state.CapabilityInbox {
			if event.Capability == capability && event.BindingID == binding.ID && event.State == InboxPending {
				health.PendingInbox++
			}
		}
		for _, conflict := range state.CapabilityConflicts {
			if conflict.Capability == capability && conflict.BindingID == binding.ID && conflict.State == "pending" {
				health.PendingConflicts++
			}
		}
		checkpoint := checkpointFor(state, capabilityCheckpointID(capability, binding.ID))
		health.RateLimitedUntil = checkpoint.RateLimitedUntil
		if health.Failed > 0 || health.PendingConflicts > 0 {
			health.State = "attention"
		} else if health.Retrying > 0 || health.RateLimitedUntil.After(s.clock.Now()) {
			health.State = "degraded"
		}
		result = append(result, health)
	}
	return result, nil
}

func upsertCapabilityReceipt(state *OperationsState, receipt CapabilityReceipt) {
	for i := range state.CapabilityReceipts {
		if state.CapabilityReceipts[i].ID == receipt.ID {
			state.CapabilityReceipts[i] = receipt
			return
		}
	}
	state.CapabilityReceipts = append(state.CapabilityReceipts, receipt)
}

func validateCapabilityOperationsState(state OperationsState) error {
	bindings := map[string]CapabilityBinding{}
	for _, binding := range state.CapabilityBindings {
		key := binding.Capability + "\x00" + binding.ID
		if _, exists := bindings[key]; exists {
			return fmt.Errorf("duplicate capability binding %q", binding.ID)
		}
		if err := validateCapabilityBinding(binding); err != nil {
			return fmt.Errorf("invalid capability binding %q: %w", binding.ID, err)
		}
		if binding.ContractDigest != rawDigest(binding.Contract) || binding.CreatedAt.IsZero() || binding.UpdatedAt.IsZero() {
			return fmt.Errorf("invalid capability binding %q metadata", binding.ID)
		}
		bindings[key] = binding
		if checkpointFor(state, capabilityCheckpointID(binding.Capability, binding.ID)).UpdatedAt.IsZero() {
			return fmt.Errorf("capability binding %q lacks checkpoint", binding.ID)
		}
	}
	reviews := map[string]CapabilityReview{}
	for _, review := range state.CapabilityReviews {
		binding, ok := bindings[review.Capability+"\x00"+review.BindingID]
		if !ok || review.ID != stableID("capability-review", review.Capability+"\x00"+review.BindingID+"\x00"+review.ApprovalDigest) || !validProofDigest(review.BindingDigest) || strings.TrimSpace(review.CapabilityRevision) == "" || !validProofDigest(review.PreviewDigest) || !validProofDigest(review.ApprovalDigest) || !json.Valid(review.Payload) || review.PayloadDigest != rawDigest(review.Payload) || review.CreatedAt.IsZero() || validateCapabilityDeletion(review.Deletion) != nil || validateCapabilityAudit(review.Audit) != nil {
			return fmt.Errorf("invalid capability review %q", review.ID)
		}
		if review.State != CapabilityReviewPending && review.State != CapabilityReviewConsumed || review.State == CapabilityReviewConsumed && (review.ConsumedBy == "" || review.ConsumedAt.IsZero()) {
			return fmt.Errorf("invalid capability review state %q", review.ID)
		}
		if review.State == CapabilityReviewPending && (review.BindingDigest != binding.ContractDigest || review.CapabilityRevision != binding.CapabilityRevision) {
			return fmt.Errorf("pending capability review %q is stale for its binding", review.ID)
		}
		if _, exists := reviews[review.ID]; exists {
			return fmt.Errorf("duplicate capability review %q", review.ID)
		}
		reviews[review.ID] = review
	}
	operations := map[string]CapabilityOperation{}
	for _, op := range state.CapabilityOutbox {
		review, ok := reviews[op.ReviewID]
		binding := bindings[op.Capability+"\x00"+op.BindingID]
		validIdempotency := op.IdempotencyKey == stableID("idem", op.ID)
		if op.LegacyOperationID != "" {
			validIdempotency = op.Capability == CollaborationCapability && op.IdempotencyKey == stableID("idem", op.LegacyOperationID)
		}
		if !ok || op.ID != capabilityOperationIdentity(review) || !validIdempotency || op.BindingID != review.BindingID || op.BindingDigest != review.BindingDigest || op.CapabilityRevision != review.CapabilityRevision || op.PayloadDigest != rawDigest(op.Payload) || op.PayloadDigest != review.PayloadDigest || op.ReviewDigest != review.ApprovalDigest || op.PreviewDigest != review.PreviewDigest || canonicalJSON(op.Audit) != canonicalJSON(review.Audit) || validateCapabilityAudit(op.Audit) != nil || op.CreatedAt.IsZero() || op.UpdatedAt.IsZero() || !safeFailureCodeOrEmpty(op.LastFailureCode) {
			return fmt.Errorf("invalid capability outbox operation %q", op.ID)
		}
		if op.State != DeliveryQueued && op.State != DeliveryExecuting && op.State != DeliveryRetry && op.State != DeliveryDone && op.State != DeliveryFailed {
			return fmt.Errorf("invalid capability outbox state %q", op.ID)
		}
		if op.State == DeliveryExecuting && (op.LeaseID == "" || op.LeaseExpiresAt.IsZero()) || op.State != DeliveryExecuting && (op.LeaseID != "" || !op.LeaseExpiresAt.IsZero()) {
			return fmt.Errorf("invalid capability outbox lease %q", op.ID)
		}
		if op.State != DeliveryDone && op.State != DeliveryFailed && (op.BindingDigest != binding.ContractDigest || op.CapabilityRevision != binding.CapabilityRevision) {
			return fmt.Errorf("pending capability outbox operation %q is stale for its binding", op.ID)
		}
		if _, exists := operations[op.ID]; exists {
			return fmt.Errorf("duplicate capability outbox operation %q", op.ID)
		}
		operations[op.ID] = op
	}
	for _, review := range reviews {
		if review.State == CapabilityReviewConsumed {
			if op, ok := operations[review.ConsumedBy]; !ok || op.ReviewID != review.ID {
				return fmt.Errorf("consumed capability review %q lacks operation", review.ID)
			}
		}
	}
	inbox := map[string]string{}
	inboxIDs := map[string]CapabilityInboxEvent{}
	for _, event := range state.CapabilityInbox {
		if _, ok := bindings[event.Capability+"\x00"+event.BindingID]; !ok || event.ID != stableID("capability-inbox", event.Capability+"\x00"+event.BindingID+"\x00"+event.EventID) || !json.Valid(event.Payload) || event.PayloadDigest != rawDigest(event.Payload) || event.ReceivedAt.IsZero() || event.State != InboxPending && event.State != InboxApplied || validateCapabilityDeletion(event.Deletion) != nil {
			return fmt.Errorf("invalid capability inbox event %q", event.ID)
		}
		key := event.Capability + "\x00" + event.BindingID + "\x00" + event.EventID
		if prior, exists := inbox[key]; exists && prior != event.PayloadDigest {
			return fmt.Errorf("conflicting capability inbox event %q", event.EventID)
		} else if exists {
			return fmt.Errorf("duplicate capability inbox event %q", event.EventID)
		}
		inbox[key] = event.PayloadDigest
		inboxIDs[event.ID] = event
	}
	receiptIDs := map[string]bool{}
	for _, receipt := range state.CapabilityReceipts {
		if _, ok := bindings[receipt.Capability+"\x00"+receipt.BindingID]; !ok || receipt.ID == "" || receipt.At.IsZero() || !safeFailureCodeOrEmpty(receipt.FailureCode) || validateCapabilityAudit(receipt.Audit) != nil {
			return fmt.Errorf("invalid capability receipt %q", receipt.ID)
		}
		if receipt.OperationID != "" {
			if op, ok := operations[receipt.OperationID]; !ok || canonicalJSON(receipt.Audit) != canonicalJSON(op.Audit) {
				return fmt.Errorf("capability receipt %q audit does not match its operation", receipt.ID)
			}
		}
		if receiptIDs[receipt.ID] {
			return fmt.Errorf("duplicate capability receipt %q", receipt.ID)
		}
		receiptIDs[receipt.ID] = true
	}
	conflictIDs := map[string]bool{}
	for _, conflict := range state.CapabilityConflicts {
		event, eventOK := inboxIDs[conflict.InboxEventID]
		if _, ok := bindings[conflict.Capability+"\x00"+conflict.BindingID]; !ok || !eventOK || event.Capability != conflict.Capability || event.BindingID != conflict.BindingID || conflict.ID == "" || conflict.ObjectID == "" || conflict.LocalRevision == "" || conflict.RemoteRevision == "" || conflict.State != "pending" || conflict.CreatedAt.IsZero() {
			return fmt.Errorf("invalid capability conflict %q", conflict.ID)
		}
		want := stableID("capability-conflict", conflict.Capability+"\x00"+conflict.BindingID+"\x00"+conflict.InboxEventID+"\x00"+conflict.ObjectID+"\x00"+conflict.Field+"\x00"+conflict.LocalRevision+"\x00"+conflict.RemoteRevision)
		if conflict.ID != want || conflictIDs[conflict.ID] {
			return fmt.Errorf("invalid or duplicate capability conflict %q", conflict.ID)
		}
		conflictIDs[conflict.ID] = true
	}
	tombstoneIDs := map[string]bool{}
	for _, tombstone := range state.CapabilityTombstones {
		bindingKey := tombstone.Capability + "\x00" + tombstone.BindingID
		if _, ok := bindings[bindingKey]; !ok || validateCapabilityDeletion(&tombstone.Deletion) != nil || tombstone.ID != capabilityTombstoneID(tombstone.Capability, tombstone.BindingID, tombstone.Deletion) || tombstone.CreatedAt.IsZero() {
			return fmt.Errorf("invalid capability tombstone %q", tombstone.ID)
		}
		if tombstone.State != TombstonePending && tombstone.State != TombstoneObserved && tombstone.State != TombstoneAcknowledged {
			return fmt.Errorf("invalid capability tombstone state %q", tombstone.ID)
		}
		if tombstone.OperationID != "" {
			op, ok := operations[tombstone.OperationID]
			if !ok || op.Capability != tombstone.Capability || op.BindingID != tombstone.BindingID {
				return fmt.Errorf("capability tombstone %q references unknown operation", tombstone.ID)
			}
		}
		if tombstoneIDs[tombstone.ID] {
			return fmt.Errorf("duplicate capability tombstone %q", tombstone.ID)
		}
		tombstoneIDs[tombstone.ID] = true
	}
	return nil
}
