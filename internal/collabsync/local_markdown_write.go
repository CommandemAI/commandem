package collabsync

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/CommandemAI/commandem/internal/privacy"
)

const LocalMarkdownWriteSchemaVersion = 1

// LocalMarkdownWriteRequest is the smallest product-owned write contract for
// the network-free reference adapter. Mapping, provider posture, retention,
// and destination visibility are derived rather than caller-selected so the
// product cannot accidentally weaken the shared privacy gate.
type LocalMarkdownWriteRequest struct {
	SchemaVersion      int          `json:"schema_version"`
	BindingID          string       `json:"binding_id"`
	Account            string       `json:"account"`
	Profile            string       `json:"profile"`
	Directory          string       `json:"directory"`
	ObsidianVault      string       `json:"obsidian_vault,omitempty"`
	Source             Source       `json:"source"`
	Operation          Operation    `json:"operation"`
	PrivacyMode        privacy.Mode `json:"privacy_mode,omitempty"`
	Acknowledged       bool         `json:"acknowledged"`
	PrivateSyncEnabled bool         `json:"private_sync_enabled,omitempty"`
}

// LocalMarkdownWritePlan is the exact, content-bearing review artifact. It is
// intentionally never persisted by preview. Apply recomputes every field and
// requires the human-supplied review digest before any durable mutation.
type LocalMarkdownWritePlan struct {
	SchemaVersion int                       `json:"schema_version"`
	Request       LocalMarkdownWriteRequest `json:"request"`
	Preview       Preview                   `json:"preview"`
	Review        OutboundReview            `json:"review"`
}

// LocalMarkdownWriteResult is content-free and safe for logs or automation.
// Detailed failure state remains visible through sync collaboration.
type LocalMarkdownWriteResult struct {
	SchemaVersion  int           `json:"schema_version"`
	OperationID    string        `json:"operation_id"`
	BindingID      string        `json:"binding_id"`
	State          DeliveryState `json:"state"`
	PreviewDigest  string        `json:"preview_digest"`
	ReviewDigest   string        `json:"review_digest"`
	RemoteID       string        `json:"remote_id,omitempty"`
	RemoteRevision string        `json:"remote_revision,omitempty"`
	Created        bool          `json:"created"`
}

func PrepareLocalMarkdownWrite(request LocalMarkdownWriteRequest) (LocalMarkdownWritePlan, error) {
	if request.SchemaVersion != LocalMarkdownWriteSchemaVersion {
		return LocalMarkdownWritePlan{}, fmt.Errorf("unsupported Local Markdown write schema version %d", request.SchemaVersion)
	}
	if strings.TrimSpace(request.Directory) == "" && strings.TrimSpace(request.ObsidianVault) == "" {
		return LocalMarkdownWritePlan{}, errors.New("directory is required")
	}
	for name, value := range map[string]string{
		"binding id": request.BindingID,
		"account":    request.Account,
		"Profile":    request.Profile,
	} {
		if strings.TrimSpace(value) == "" {
			return LocalMarkdownWritePlan{}, fmt.Errorf("%s is required", name)
		}
	}
	adapter, err := localMarkdownWriteAdapter(request)
	if err != nil {
		return LocalMarkdownWritePlan{}, err
	}
	caps, mapping, err := markdownFileCapabilities(adapter.markdownProvider())
	if err != nil {
		return LocalMarkdownWritePlan{}, err
	}
	binding := Binding{
		ID:              request.BindingID,
		Connection:      ConnectionRef{Provider: adapter.markdownProvider(), Account: request.Account, Profile: request.Profile},
		LocalProjectID:  request.Source.Target.ProjectID,
		RemoteContainer: adapter.Root(),
		Direction:       DirectionBoth,
		Authority:       AuthorityLocalPrimary,
		Mapping:         mapping,
	}
	preview, err := PreviewProjection(request.Source, binding, caps, request.Operation)
	if err != nil {
		return LocalMarkdownWritePlan{}, err
	}
	mode := request.PrivacyMode
	if mode == "" {
		mode = privacy.ModeStandard
	}
	review, err := ReviewOutbound(preview, caps.EvidenceRevision, PrivacyReviewInput{
		SyncPosture:           SyncPostureBound,
		PrivacyMode:           mode,
		ProjectPolicy:         privacy.ProjectPolicy{Classification: privacy.ClassificationInternal},
		ProviderPosture:       privacy.StatusLocal,
		DestinationVisibility: request.Source.Visibility,
		ProviderRetention:     RetentionLocalFilesystem,
		PrivateResources:      Capability{Support: SupportSupported},
		Acknowledged:          request.Acknowledged,
		PrivateSyncEnabled:    request.PrivateSyncEnabled,
	})
	if err != nil {
		return LocalMarkdownWritePlan{}, err
	}
	request.Directory = adapter.Root()
	request.ObsidianVault = adapter.vaultRoot
	request.PrivacyMode = mode
	return LocalMarkdownWritePlan{SchemaVersion: LocalMarkdownWriteSchemaVersion, Request: request, Preview: preview, Review: review}, nil
}

func ApplyLocalMarkdownWrite(ctx context.Context, store *OperationsStore, plan LocalMarkdownWritePlan, approvedDigest string) (LocalMarkdownWriteResult, error) {
	if store == nil {
		return LocalMarkdownWriteResult{}, errors.New("collaboration operations store is required")
	}
	if plan.SchemaVersion != LocalMarkdownWriteSchemaVersion {
		return LocalMarkdownWriteResult{}, fmt.Errorf("unsupported Local Markdown write plan schema version %d", plan.SchemaVersion)
	}
	recomputed, err := PrepareLocalMarkdownWrite(plan.Request)
	if err != nil {
		return LocalMarkdownWriteResult{}, err
	}
	want, err := json.Marshal(recomputed)
	if err != nil {
		return LocalMarkdownWriteResult{}, err
	}
	got, err := json.Marshal(plan)
	if err != nil {
		return LocalMarkdownWriteResult{}, err
	}
	if subtle.ConstantTimeCompare(want, got) != 1 {
		return LocalMarkdownWriteResult{}, errors.New("Local Markdown write plan no longer matches its reviewed request")
	}
	if !plan.Review.Allowed {
		return LocalMarkdownWriteResult{}, fmt.Errorf("Local Markdown write review is blocked: %s", strings.Join(plan.Review.Denials, "; "))
	}
	if err := VerifyOutboundApproval(plan.Review, plan.Preview, approvedDigest); err != nil {
		return LocalMarkdownWriteResult{}, err
	}

	adapter, err := localMarkdownWriteAdapter(plan.Request)
	if err != nil {
		return LocalMarkdownWriteResult{}, err
	}
	caps, mapping, err := markdownFileCapabilities(adapter.markdownProvider())
	if err != nil {
		return LocalMarkdownWriteResult{}, err
	}
	binding := Binding{
		ID:              plan.Request.BindingID,
		Connection:      plan.Preview.Connection,
		LocalProjectID:  plan.Request.Source.Target.ProjectID,
		RemoteContainer: adapter.Root(),
		Direction:       DirectionBoth,
		Authority:       AuthorityLocalPrimary,
		Mapping:         mapping,
	}
	queued, replayed, err := existingLocalMarkdownWrite(store, plan)
	if err != nil {
		return LocalMarkdownWriteResult{}, err
	}
	created := false
	if !replayed {
		if err := store.SaveBinding(binding, CredentialReference{Profile: plan.Request.Profile}, caps.EvidenceRevision); err != nil {
			return LocalMarkdownWriteResult{}, fmt.Errorf("save Local Markdown binding: %w", err)
		}
		queued, created, err = store.EnqueueReviewed(plan.Preview, caps.EvidenceRevision, plan.Review, approvedDigest)
		if err != nil {
			return LocalMarkdownWriteResult{}, fmt.Errorf("enqueue reviewed Local Markdown write: %w", err)
		}
	}
	if queued.State != DeliveryDone {
		if _, found, pushErr := store.RunCapabilityPush(ctx, CollaborationCapability, queued.ID, adapter, RetryPolicy{}); pushErr != nil {
			return LocalMarkdownWriteResult{}, fmt.Errorf("deliver Local Markdown write (operation %s; inspect sync collaboration for durable failure state): %w", queued.ID, pushErr)
		} else if !found {
			return LocalMarkdownWriteResult{}, fmt.Errorf("Local Markdown operation %s was queued but no due operation was claimable", queued.ID)
		}
	}
	state, _, err := store.Load()
	if err != nil {
		return LocalMarkdownWriteResult{}, err
	}
	for _, operation := range state.CapabilityOutbox {
		if operation.ID != queued.ID {
			continue
		}
		result := LocalMarkdownWriteResult{SchemaVersion: LocalMarkdownWriteSchemaVersion, OperationID: operation.ID, BindingID: operation.BindingID, State: operation.State, PreviewDigest: operation.PreviewDigest, ReviewDigest: operation.ReviewDigest, Created: created}
		if operation.Result != nil {
			result.RemoteID, result.RemoteRevision = operation.Result.RemoteID, operation.Result.RemoteRevision
		}
		return result, nil
	}
	return LocalMarkdownWriteResult{}, fmt.Errorf("Local Markdown operation %s disappeared from the durable outbox", queued.ID)
}

// existingLocalMarkdownWrite recognizes an exact reviewed replay before
// SaveBinding. Without this ordering, replaying an old already-delivered plan
// after an intentional binding retarget would silently retarget the current
// folder back to the historical destination even though no provider mutation
// was replayed.
func existingLocalMarkdownWrite(store *OperationsStore, plan LocalMarkdownWritePlan) (OutboxOperation, bool, error) {
	state, _, err := store.Load()
	if err != nil {
		return OutboxOperation{}, false, err
	}
	review := CapabilityReview{Capability: CollaborationCapability, BindingID: plan.Preview.BindingID, ApprovalDigest: plan.Review.Digest}
	wantID := capabilityOperationIdentity(review)
	payload, err := json.Marshal(plan.Preview)
	if err != nil {
		return OutboxOperation{}, false, err
	}
	for _, operation := range state.CapabilityOutbox {
		if operation.ID != wantID {
			continue
		}
		if operation.Capability != CollaborationCapability || operation.BindingID != plan.Preview.BindingID || operation.PreviewDigest != plan.Preview.Digest || operation.ReviewDigest != plan.Review.Digest || operation.PayloadDigest != rawDigest(payload) {
			return OutboxOperation{}, false, errors.New("Local Markdown reviewed operation identity collision")
		}
		converted, err := outboxOperationFromCapability(operation)
		return converted, true, err
	}
	return OutboxOperation{}, false, nil
}
