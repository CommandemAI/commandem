package collabsync

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/CommandemAI/commandem/internal/privacy"
)

type DeliveryRetryRequest struct {
	SchemaVersion int          `json:"schema_version"`
	OperationID   string       `json:"operation_id"`
	PrivacyMode   privacy.Mode `json:"privacy_mode,omitempty"`
}

// Recovery has no second payload store. This artifact is reconstructed from
// the original approved capability operation, then compared under its lease
// lock. Display text is not the payload; EvidenceDigest binds every full value.
type DeliveryRetryPlan struct {
	SchemaVersion       int                  `json:"schema_version"`
	Request             DeliveryRetryRequest `json:"request"`
	BindingID           string               `json:"binding_id"`
	Account             string               `json:"account"`
	Profile             string               `json:"profile"`
	Visibility          Visibility           `json:"visibility"`
	OriginalPrivacyMode privacy.Mode         `json:"original_privacy_mode"`
	Destination         string               `json:"destination"`
	SourceID            string               `json:"source_id"`
	SourceRevision      string               `json:"source_revision"`
	Operation           Operation            `json:"operation"`
	State               DeliveryState        `json:"state"`
	Attempts            int                  `json:"attempts"`
	NotBefore           time.Time            `json:"not_before"`
	PreviewDigest       string               `json:"preview_digest"`
	ReviewDigest        string               `json:"review_digest"`
	EvidenceDigest      string               `json:"evidence_digest"`
	Text                string               `json:"text"`
	DisplayTruncated    bool                 `json:"display_truncated"`
	Effect              string               `json:"effect"`
	Digest              string               `json:"digest"`
}

type DeliveryRetryResult struct {
	SchemaVersion int                      `json:"schema_version"`
	RetryDigest   string                   `json:"retry_digest"`
	Delivery      LocalMarkdownWriteResult `json:"delivery"`
}

func validateRetryRequest(request DeliveryRetryRequest) error {
	if request.PrivacyMode == privacy.ModeIncognito {
		return errors.New("Incognito cannot reopen a persistent delivery")
	}
	if request.SchemaVersion != 1 || request.OperationID == "" {
		return errors.New("delivery retry requires schema 1 and an exact operation id")
	}
	_, err := privacy.ParseMode(string(request.PrivacyMode))
	return err
}

func prepareDeliveryRetry(state OperationsState, request DeliveryRetryRequest) (DeliveryRetryPlan, error) {
	if err := validateRetryRequest(request); err != nil {
		return DeliveryRetryPlan{}, err
	}
	if state.SchemaVersion > OperationsStoreSchemaVersion {
		return DeliveryRetryPlan{}, errors.New("newer collaboration schema; update before delivery recovery")
	}
	var op CapabilityOperation
	for _, candidate := range state.CapabilityOutbox {
		if candidate.ID == request.OperationID && candidate.Capability == CollaborationCapability {
			op = candidate
			break
		}
	}
	if op.ID == "" {
		return DeliveryRetryPlan{}, errors.New("delivery not found; refresh Sync Activity")
	}
	if op.State != DeliveryQueued && op.State != DeliveryRetry && op.State != DeliveryExecuting {
		return DeliveryRetryPlan{}, errors.New("terminal delivery cannot be retried; inspect its receipt")
	}
	if op.Attempts >= (RetryPolicy{}).normalized().MaxAttempts {
		return DeliveryRetryPlan{}, errors.New("delivery attempt limit reached; no retry was started")
	}
	binding, ok := capabilityBinding(state, CollaborationCapability, op.BindingID)
	if !ok || (binding.Provider != LocalMarkdownProvider && binding.Provider != ObsidianVaultFilesProvider) {
		return DeliveryRetryPlan{}, errors.New("relaunch recovery currently supports Local Markdown and configured Obsidian files only; no destination or account was inferred")
	}
	runtime, err := runtimeBindingFromCapability(binding)
	caps, mapping, capabilityErr := markdownFileCapabilities(binding.Provider)
	if err != nil || capabilityErr != nil || !binding.PushEnabled || binding.Credential.Reference != "" || binding.Credential.Profile != binding.Profile || binding.ContractDigest != op.BindingDigest || binding.CapabilityRevision != caps.EvidenceRevision || op.CapabilityRevision != binding.CapabilityRevision || binding.RemoteContainer != filepath.Clean(binding.RemoteContainer) || !filepath.IsAbs(binding.RemoteContainer) || digestValue(runtime.Binding.Mapping) != digestValue(mapping) {
		return DeliveryRetryPlan{}, errors.New("delivery binding, mapping or capability evidence changed; prepare a fresh review")
	}
	if binding.Provider == ObsidianVaultFilesProvider {
		if _, _, err := configuredMarkdownContract(binding); err != nil {
			return DeliveryRetryPlan{}, err
		}
	}
	if op.Audit == nil || validateCapabilityAudit(op.Audit) != nil || (op.Audit.PrivacyMode != privacy.ModeStandard && op.Audit.PrivacyMode != privacy.ModeStrict) || (op.Audit.Decision != privacy.DecisionAllow && op.Audit.Decision != privacy.DecisionRequireAck) || op.Audit.Retention.Provider != RetentionLocalFilesystem {
		return DeliveryRetryPlan{}, errors.New("delivery lacks compatible original privacy evidence; prepare a fresh review")
	}
	converted, err := outboxOperationFromCapability(op)
	if err != nil {
		return DeliveryRetryPlan{}, err
	}
	preview := converted.Preview
	if err := ValidatePreviewForPush(preview); err != nil {
		return DeliveryRetryPlan{}, err
	}
	if preview.Digest != op.PreviewDigest || preview.BindingID != binding.ID || preview.Connection != runtime.Binding.Connection || preview.RemoteContainer != binding.RemoteContainer || preview.Target.ProjectID != binding.LocalProject || preview.MappingVersion != binding.MappingVersion {
		return DeliveryRetryPlan{}, errors.New("delivery payload disagrees with its destination identity")
	}
	audience, err := digestJSON(OutboundAudience{Provider: binding.Provider, Account: binding.Account, Profile: binding.Profile, RemoteContainer: binding.RemoteContainer, Visibility: preview.Egress.Visibility})
	if err != nil || op.Audit.AudienceDigest != audience {
		return DeliveryRetryPlan{}, errors.New("delivery privacy evidence disagrees with its audience")
	}
	checkpoint := checkpointFor(state, capabilityCheckpointID(CollaborationCapability, binding.ID))
	deadline := op.NextAttemptAt
	if checkpoint.RateLimitedUntil.After(deadline) {
		deadline = checkpoint.RateLimitedUntil
	}
	if op.LeaseExpiresAt.After(deadline) {
		deadline = op.LeaseExpiresAt
	}
	plan := DeliveryRetryPlan{SchemaVersion: 1, Request: request, BindingID: binding.ID,
		Account: binding.Account, Profile: binding.Profile, Visibility: preview.Egress.Visibility, OriginalPrivacyMode: op.Audit.PrivacyMode, Destination: binding.RemoteContainer,
		SourceID: preview.SourceID, SourceRevision: preview.SourceRevision, Operation: preview.Operation,
		State: op.State, Attempts: op.Attempts, NotBefore: deadline,
		PreviewDigest: op.PreviewDigest, ReviewDigest: op.ReviewDigest,
		EvidenceDigest: digestValue(struct {
			Operation        CapabilityOperation
			Binding          CapabilityBinding
			RateLimitedUntil time.Time
		}{op, binding, checkpoint.RateLimitedUntil}),
		Effect: "Deliver the original approved revision to the original Local Markdown folder. Later local edits are not included. Preserve the operation and idempotency key; respect leases and retry deadlines. Folder replication outside Commandem is not certified."}
	plan.Text, plan.DisplayTruncated = resolutionText(outboundScanText(preview))
	if binding.Provider == ObsidianVaultFilesProvider {
		plan.Effect = "Deliver the original approved revision to the original Obsidian vault's dedicated Commandem namespace. The existing real vault and .obsidian directory are rechecked before delivery. Preserve the operation and idempotency key; respect leases and retry deadlines. Automatic watching and Obsidian Sync are not enabled."
	}
	plan.Digest = digestValue(plan)
	return plan, nil
}

func PrepareDeliveryRetry(store *OperationsStore, request DeliveryRetryRequest) (DeliveryRetryPlan, error) {
	// Incognito/invalid requests are refused before any persistent-state read.
	if err := validateRetryRequest(request); err != nil {
		return DeliveryRetryPlan{}, err
	}
	state, _, err := InspectOperationsState(store)
	if err != nil {
		return DeliveryRetryPlan{}, err
	}
	return prepareDeliveryRetry(state, request)
}

func ApplyDeliveryRetry(ctx context.Context, store *OperationsStore, plan DeliveryRetryPlan, approvedDigest string) (DeliveryRetryResult, error) {
	if store == nil {
		return DeliveryRetryResult{}, errors.New("collaboration operations store is required")
	}
	if err := validateRetryRequest(plan.Request); err != nil {
		return DeliveryRetryResult{}, err
	}
	unsigned := plan
	unsigned.Digest = ""
	if plan.SchemaVersion != 1 || approvedDigest == "" || approvedDigest != plan.Digest || digestValue(unsigned) != plan.Digest {
		return DeliveryRetryResult{}, errors.New("delivery retry approval does not match the exact review")
	}
	// Reject invalid state without quarantine or migration before taking a write lock.
	current, err := PrepareDeliveryRetry(store, plan.Request)
	if err != nil {
		return DeliveryRetryResult{}, err
	}
	if digestValue(current) != digestValue(plan) {
		return DeliveryRetryResult{}, errors.New("delivery changed after review; refresh before retrying")
	}
	state, _, err := InspectOperationsState(store)
	if err != nil {
		return DeliveryRetryResult{}, err
	}
	binding, found := capabilityBinding(state, CollaborationCapability, plan.BindingID)
	if !found {
		return DeliveryRetryResult{}, errors.New("delivery binding is no longer present")
	}
	adapter, err := NewConfiguredMarkdownAdapter(binding)
	if err != nil {
		return DeliveryRetryResult{}, err
	}
	op, found, err := store.claimCapabilityDueChecked(CollaborationCapability, plan.Request.OperationID, RetryPolicy{}, func(state OperationsState, now time.Time) error {
		rechecked, err := prepareDeliveryRetry(state, plan.Request)
		if err != nil {
			return err
		}
		if digestValue(rechecked) != digestValue(plan) {
			return errors.New("delivery changed after review; refresh before retrying")
		}
		if rechecked.NotBefore.After(now) {
			return fmt.Errorf("delivery is not due before %s; no retry was started", rechecked.NotBefore.Format(time.RFC3339))
		}
		return nil
	})
	if err != nil {
		return DeliveryRetryResult{}, err
	}
	if !found {
		return DeliveryRetryResult{}, errors.New("reviewed delivery was not claimable; no other operation was attempted")
	}
	_, _, err = store.runClaimedCapabilityPush(ctx, CollaborationCapability, op, found, nil, adapter, RetryPolicy{})
	if err != nil {
		return DeliveryRetryResult{}, fmt.Errorf("delivery retry failed; original operation remains in Sync Activity: %w", err)
	}
	state, _, err = InspectOperationsState(store)
	if err != nil {
		return DeliveryRetryResult{}, err
	}
	for _, delivered := range state.CapabilityOutbox {
		if delivered.ID == op.ID && delivered.State == DeliveryDone && delivered.Result != nil {
			return DeliveryRetryResult{SchemaVersion: 1, RetryDigest: plan.Digest, Delivery: LocalMarkdownWriteResult{SchemaVersion: 1, OperationID: delivered.ID, BindingID: delivered.BindingID, State: delivered.State, PreviewDigest: delivered.PreviewDigest, ReviewDigest: delivered.ReviewDigest, RemoteID: delivered.Result.RemoteID, RemoteRevision: delivered.Result.RemoteRevision}}, nil
		}
	}
	return DeliveryRetryResult{}, errors.New("delivery was not confirmed by the shared runtime; refresh Sync Activity")
}
