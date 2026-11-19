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

const ForgeCommentWriteSchemaVersion = 1

// ForgeCommentWriteRequest is the smallest product-owned write contract for the
// optional GitHub forge comment adapter. Unlike Local Markdown (whose
// destination is always local), a forge write can leave the machine, so the
// destination visibility, retention, and private-resource capability are all
// fixed by this file rather than caller-selected -- the same "cannot
// accidentally weaken the shared privacy gate" discipline as
// local_markdown_write.go. collabsync stays pure (no internal/registry or
// internal/health import): the caller resolves the project's forge posture
// (health.LoadPosture(dir).Forge, normalized by registry.ForgeOrDefault) and
// passes the raw string in as Forge.
type ForgeCommentWriteRequest struct {
	SchemaVersion      int          `json:"schema_version"`
	BindingID          string       `json:"binding_id"`
	Forge              string       `json:"forge"`
	Account            string       `json:"account"`
	Profile            string       `json:"profile"`
	Owner              string       `json:"owner"`
	Repo               string       `json:"repo"`
	Issue              int          `json:"issue"`
	StateDir           string       `json:"state_dir"`
	Source             Source       `json:"source"`
	Operation          Operation    `json:"operation"`
	PrivacyMode        privacy.Mode `json:"privacy_mode,omitempty"`
	Acknowledged       bool         `json:"acknowledged"`
	PrivateSyncEnabled bool         `json:"private_sync_enabled,omitempty"`
}

// ForgeCommentWritePlan is the exact, content-bearing review artifact. It is
// intentionally never persisted by preview. Apply recomputes every field and
// requires the human-supplied review digest before any durable mutation or gh
// invocation.
type ForgeCommentWritePlan struct {
	SchemaVersion int                      `json:"schema_version"`
	Request       ForgeCommentWriteRequest `json:"request"`
	Preview       Preview                  `json:"preview"`
	Review        OutboundReview           `json:"review"`
}

// ForgeCommentWriteResult is content-free and safe for logs or automation.
// Detailed failure state remains visible through sync collaboration.
type ForgeCommentWriteResult struct {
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

func forgeCommentContainer(owner, repo string, issue int) string {
	return fmt.Sprintf("%s/%s#%d", owner, repo, issue)
}

func forgeCommentBindingFor(request ForgeCommentWriteRequest) Binding {
	return Binding{
		ID:              request.BindingID,
		Connection:      ConnectionRef{Provider: ForgeGitHubProvider, Account: request.Account, Profile: request.Profile},
		LocalProjectID:  request.Source.Target.ProjectID,
		RemoteContainer: forgeCommentContainer(request.Owner, request.Repo, request.Issue),
		Direction:       DirectionBoth,
		Authority:       AuthorityLocalPrimary,
		Mapping:         ForgeGitHubMapping(),
	}
}

// PrepareForgeCommentWrite validates the request, discloses cleanly when the
// project's forge posture is not github (forge=none or an unsupported forge),
// and builds the reviewed plan. The GitHub destination is treated as Shared
// visibility (rank above Private and Project) and unable to prove
// private-resource preservation, so ReviewOutbound denies a Private or
// Project-visibility source by construction -- a Note or comment marked
// anything but Shared never mirrors to GitHub even with a binding configured.
func PrepareForgeCommentWrite(request ForgeCommentWriteRequest) (ForgeCommentWritePlan, error) {
	if request.SchemaVersion != ForgeCommentWriteSchemaVersion {
		return ForgeCommentWritePlan{}, fmt.Errorf("unsupported forge comment write schema version %d", request.SchemaVersion)
	}
	for name, value := range map[string]string{
		"binding id": request.BindingID, "account": request.Account, "Profile": request.Profile,
		"owner": request.Owner, "repo": request.Repo, "state directory": request.StateDir,
	} {
		if strings.TrimSpace(value) == "" {
			return ForgeCommentWritePlan{}, fmt.Errorf("%s is required", name)
		}
	}
	if request.Issue <= 0 {
		return ForgeCommentWritePlan{}, errors.New("issue is required")
	}
	if !githubAccountLogin.MatchString(request.Account) || strings.Contains(request.Account, "--") {
		return ForgeCommentWritePlan{}, errors.New("the reviewed GitHub account must be a login, not an email or credential")
	}
	adapter, err := NewGitHubForgeCommentAdapter(request.Forge, nil, request.StateDir)
	if err != nil {
		return ForgeCommentWritePlan{}, err
	}
	if _, err := adapter.Describe(context.Background(), ConnectionRef{Provider: ForgeGitHubProvider, Account: request.Account, Profile: request.Profile}); err != nil {
		// Clean disclosure (forge=none, or an unsupported forge) surfaces here,
		// before any privacy review or state mutation runs.
		return ForgeCommentWritePlan{}, err
	}
	binding := forgeCommentBindingFor(request)
	caps := ForgeGitHubCapabilities()
	preview, err := PreviewProjection(request.Source, binding, caps, request.Operation)
	if err != nil {
		return ForgeCommentWritePlan{}, err
	}
	mode := request.PrivacyMode
	if mode == "" {
		mode = privacy.ModeStandard
	}
	review, err := ReviewOutbound(preview, caps.EvidenceRevision, PrivacyReviewInput{
		SyncPosture:           SyncPostureBound,
		PrivacyMode:           mode,
		ProjectPolicy:         privacy.ProjectPolicy{Classification: privacy.ClassificationInternal},
		ProviderPosture:       privacy.StatusUnknown,
		DestinationVisibility: VisibilityShared,
		ProviderRetention:     RetentionProviderManaged,
		PrivateResources:      Capability{Support: SupportUnsupported, Reason: "a GitHub issue comment is provider-managed and cannot prove private-resource preservation"},
		Acknowledged:          request.Acknowledged,
		PrivateSyncEnabled:    request.PrivateSyncEnabled,
	})
	if err != nil {
		return ForgeCommentWritePlan{}, err
	}
	request.PrivacyMode = mode
	return ForgeCommentWritePlan{SchemaVersion: ForgeCommentWriteSchemaVersion, Request: request, Preview: preview, Review: review}, nil
}

func ApplyForgeCommentWrite(ctx context.Context, store *OperationsStore, plan ForgeCommentWritePlan, approvedDigest string) (ForgeCommentWriteResult, error) {
	return applyForgeCommentWrite(ctx, store, plan, approvedDigest, nil)
}

func applyForgeCommentWrite(ctx context.Context, store *OperationsStore, plan ForgeCommentWritePlan, approvedDigest string, runner GHRunner) (ForgeCommentWriteResult, error) {
	if store == nil {
		return ForgeCommentWriteResult{}, errors.New("collaboration operations store is required")
	}
	if plan.SchemaVersion != ForgeCommentWriteSchemaVersion {
		return ForgeCommentWriteResult{}, fmt.Errorf("unsupported forge comment write plan schema version %d", plan.SchemaVersion)
	}
	recomputed, err := PrepareForgeCommentWrite(plan.Request)
	if err != nil {
		return ForgeCommentWriteResult{}, err
	}
	want, err := json.Marshal(recomputed)
	if err != nil {
		return ForgeCommentWriteResult{}, err
	}
	got, err := json.Marshal(plan)
	if err != nil {
		return ForgeCommentWriteResult{}, err
	}
	if subtle.ConstantTimeCompare(want, got) != 1 {
		return ForgeCommentWriteResult{}, errors.New("forge comment write plan no longer matches its reviewed request")
	}
	if !plan.Review.Allowed {
		return ForgeCommentWriteResult{}, fmt.Errorf("forge comment write review is blocked: %s", strings.Join(plan.Review.Denials, "; "))
	}
	if err := VerifyOutboundApproval(plan.Review, plan.Preview, approvedDigest); err != nil {
		return ForgeCommentWriteResult{}, err
	}

	binding := forgeCommentBindingFor(plan.Request)
	binding.Connection = plan.Preview.Connection
	caps := ForgeGitHubCapabilities()
	queued, replayed, err := existingForgeCommentWrite(store, plan)
	if err != nil {
		return ForgeCommentWriteResult{}, err
	}
	created := false
	if !replayed {
		if err := store.SaveBinding(binding, CredentialReference{Profile: plan.Request.Profile}, caps.EvidenceRevision); err != nil {
			return ForgeCommentWriteResult{}, fmt.Errorf("save forge comment binding: %w", err)
		}
		queued, created, err = store.EnqueueReviewed(plan.Preview, caps.EvidenceRevision, plan.Review, approvedDigest)
		if err != nil {
			return ForgeCommentWriteResult{}, fmt.Errorf("enqueue reviewed forge comment write: %w", err)
		}
	}
	if queued.State != DeliveryDone {
		if runner == nil {
			runner, err = NewAccountGHRunner(ctx, plan.Request.Account)
			if err != nil {
				return ForgeCommentWriteResult{}, fmt.Errorf("authenticate forge comment write (operation %s is retained; no provider delivery attempted): %w", queued.ID, err)
			}
		}
		adapter, err := NewGitHubForgeCommentAdapter(plan.Request.Forge, runner, plan.Request.StateDir)
		if err != nil {
			return ForgeCommentWriteResult{}, err
		}
		if _, found, pushErr := store.RunCapabilityPush(ctx, CollaborationCapability, queued.ID, adapter, RetryPolicy{}); pushErr != nil {
			return ForgeCommentWriteResult{}, fmt.Errorf("deliver forge comment write (operation %s; inspect sync collaboration for durable failure state): %w", queued.ID, pushErr)
		} else if !found {
			return ForgeCommentWriteResult{}, fmt.Errorf("forge comment operation %s was queued but no due operation was claimable", queued.ID)
		}
	}
	state, _, err := store.Load()
	if err != nil {
		return ForgeCommentWriteResult{}, err
	}
	for _, operation := range state.CapabilityOutbox {
		if operation.ID != queued.ID {
			continue
		}
		result := ForgeCommentWriteResult{SchemaVersion: ForgeCommentWriteSchemaVersion, OperationID: operation.ID, BindingID: operation.BindingID, State: operation.State, PreviewDigest: operation.PreviewDigest, ReviewDigest: operation.ReviewDigest, Created: created}
		if operation.Result != nil {
			result.RemoteID, result.RemoteRevision = operation.Result.RemoteID, operation.Result.RemoteRevision
		}
		return result, nil
	}
	return ForgeCommentWriteResult{}, fmt.Errorf("forge comment operation %s disappeared from the durable outbox", queued.ID)
}

// existingForgeCommentWrite recognizes an exact reviewed replay before
// SaveBinding, matching existingLocalMarkdownWrite's ordering rationale: without
// it, replaying an old already-delivered plan after an intentional binding
// retarget would silently retarget the current issue back to the historical
// destination even though no provider mutation was replayed.
func existingForgeCommentWrite(store *OperationsStore, plan ForgeCommentWritePlan) (OutboxOperation, bool, error) {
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
			return OutboxOperation{}, false, errors.New("forge comment reviewed operation identity collision")
		}
		converted, err := outboxOperationFromCapability(operation)
		return converted, true, err
	}
	return OutboxOperation{}, false, nil
}
