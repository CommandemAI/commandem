package collabsync

import (
	"context"
	"crypto/subtle"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/CommandemAI/commandem/internal/privacy"
)

const GitDeliverySchemaVersion = 1

type GitDeliveryRequest struct {
	SchemaVersion      int          `json:"schema_version"`
	BindingID          string       `json:"binding_id"`
	Account            string       `json:"account"`
	Profile            string       `json:"profile"`
	Selection          GitSelection `json:"selection"`
	Source             Source       `json:"source"`
	Operation          Operation    `json:"operation"`
	PrivacyMode        privacy.Mode `json:"privacy_mode,omitempty"`
	Acknowledged       bool         `json:"acknowledged"`
	PrivateSyncEnabled bool         `json:"private_sync_enabled,omitempty"`
}

// GitDeliveryPlan is private review material. Preview may read the explicitly
// selected remote into a temporary clone, removed before returning. It never
// persists configuration/outbox state or changes the ordinary checkout.
type GitDeliveryPlan struct {
	SchemaVersion    int                `json:"schema_version"`
	Request          GitDeliveryRequest `json:"request"`
	Binding          CapabilityBinding  `json:"binding"`
	Preview          Preview            `json:"preview"`
	Review           OutboundReview     `json:"review"`
	ExpectedRevision string             `json:"expected_revision"`
	Disclosures      []string           `json:"disclosures"`
	Digest           string             `json:"digest"`
}

type GitDeliveryResult struct {
	SchemaVersion  int           `json:"schema_version"`
	OperationID    string        `json:"operation_id"`
	BindingID      string        `json:"binding_id"`
	State          DeliveryState `json:"state"`
	ReviewDigest   string        `json:"review_digest"`
	RemoteID       string        `json:"remote_id,omitempty"`
	RemoteRevision string        `json:"remote_revision,omitempty"`
	Created        bool          `json:"created"`
}

// The extension is deliberately provider-owned. Shared readers may project
// its ordinary Binding fields; only this strict factory may construct Git.
type gitBindingContract struct {
	Binding
	Selection GitSelection `json:"git_selection"`
}

// Embedded Preview keeps existing shared receipts/surfaces compatible while
// the full retained payload also binds the precondition and selection.
type gitDeliveryPayload struct {
	Preview
	ExpectedRevision string `json:"git_expected_revision"`
	SelectionDigest  string `json:"git_selection_digest"`
}

func gitCapabilityBinding(binding Binding, selection GitSelection) CapabilityBinding {
	contract := mustJSON(gitBindingContract{Binding: binding, Selection: selection})
	return CapabilityBinding{ID: binding.ID, Capability: CollaborationCapability, Provider: GenericGitProvider, Account: binding.Connection.Account, Profile: binding.Connection.Profile, LocalProject: binding.LocalProjectID, RemoteContainer: binding.RemoteContainer, Direction: string(binding.Direction), Authority: string(binding.Authority), PushEnabled: binding.Direction != DirectionPull, PullEnabled: binding.Direction != DirectionPush, MappingVersion: binding.Mapping.Version, CapabilityRevision: GenericGitEvidenceRevision, Credential: CredentialReference{Profile: binding.Connection.Profile}, Contract: contract, ContractDigest: rawDigest(contract)}
}

func decodeGitBindingContract(binding CapabilityBinding) (gitBindingContract, error) {
	var contract gitBindingContract
	if decodeOwnedMarkdownJSON(binding.Contract, &contract) != nil || validateCapabilityBinding(binding) != nil || ValidateBinding(contract.Binding) != nil || binding.PushEnabled != (contract.Direction != DirectionPull) || binding.PullEnabled != (contract.Direction != DirectionPush) || binding.Provider != GenericGitProvider || binding.Capability != CollaborationCapability || binding.CapabilityRevision != GenericGitEvidenceRevision || binding.Credential.Reference != "" || binding.Credential.Profile != binding.Profile || contract.Connection.Account != contract.Selection.Remote || canonicalJSON(contract.Mapping) != canonicalJSON(GitAdapterMapping()) {
		return contract, errors.New("Git binding requires its exact current provider contract")
	}
	if _, err := runtimeBindingFromCapability(binding); err != nil || binding.ContractDigest != rawDigest(binding.Contract) || contract.Selection.Repository != binding.RemoteContainer || !gitRemoteURLValid(contract.Selection.RemoteURL) {
		return contract, errors.New("Git binding contract disagrees with its destination identity")
	}
	return contract, nil
}

func gitPlanWithoutObservation(ctx context.Context, request GitDeliveryRequest, expected string) (GitDeliveryPlan, *GitAdapter, error) {
	if ctx == nil || ctx.Err() != nil || request.SchemaVersion != GitDeliverySchemaVersion || !validLocalMarkdownSetupIdentity(request.BindingID) || !validLocalMarkdownSetupIdentity(request.Account) || !validLocalMarkdownSetupIdentity(request.Profile) {
		return GitDeliveryPlan{}, nil, errors.New("Git delivery request identity or schema is invalid")
	}
	mode, err := privacy.ParseMode(string(request.PrivacyMode))
	if err != nil || mode == privacy.ModeIncognito || !request.Acknowledged {
		return GitDeliveryPlan{}, nil, errors.New("Git delivery requires acknowledgement and refuses Incognito")
	}
	selection, _, err := resolveGitSelection(ctx, request.Selection)
	if err != nil || request.Account != selection.Remote {
		return GitDeliveryPlan{}, nil, errors.New("Git delivery must select its explicit configured remote account")
	}
	adapter, err := NewGitAdapterWithRemote(selection.Repository, selection.Branch, selection.Namespace, selection.Remote)
	if err != nil {
		return GitDeliveryPlan{}, nil, err
	}
	request.Selection, request.PrivacyMode = selection, mode
	binding := Binding{ID: request.BindingID, Connection: ConnectionRef{Provider: GenericGitProvider, Account: request.Account, Profile: request.Profile}, LocalProjectID: request.Source.Target.ProjectID, RemoteContainer: selection.Repository, Direction: DirectionBoth, Authority: AuthorityLocalPrimary, Mapping: GitAdapterMapping()}
	preview, err := PreviewProjection(request.Source, binding, GitAdapterCapabilities(), request.Operation)
	if err != nil {
		return GitDeliveryPlan{}, nil, err
	}
	posture, retention := privacy.StatusUnknown, RetentionUnknown
	privateResources := GitAdapterCapabilities().Resources[request.Source.Kind].Features[FeaturePrivateResources]
	if gitSelectionLocalOnly(selection) {
		posture, retention = privacy.StatusLocal, RetentionLocalFilesystem
		privateResources = Capability{Support: SupportSupported, Reason: "selected local filesystem remote only; no network private-resource certification"}
	}
	review, err := ReviewOutbound(preview, GenericGitEvidenceRevision, PrivacyReviewInput{SyncPosture: SyncPostureBound, PrivacyMode: mode, ProjectPolicy: privacy.ProjectPolicy{Classification: privacy.ClassificationInternal}, ProviderPosture: posture, DestinationVisibility: request.Source.Visibility, ProviderRetention: retention, PrivateResources: privateResources, Acknowledged: request.Acknowledged, PrivateSyncEnabled: request.PrivateSyncEnabled})
	if err != nil {
		return GitDeliveryPlan{}, nil, err
	}
	plan := GitDeliveryPlan{SchemaVersion: GitDeliverySchemaVersion, Request: request, Binding: gitCapabilityBinding(binding, selection), Preview: preview, Review: review, ExpectedRevision: expected, Disclosures: []string{
		"Only the selected remote branch and managed namespace receive the reviewed content. No repository is created or made public.",
		"The ordinary checkout is read only; synchronization writes use a dedicated private clone under its Git metadata.",
		"Preview reads the explicit remote through Git into temporary files; apply records durable reviewed delivery and content-free receipts.",
		"Git credentials and SSH authentication delegate to existing noninteractive Git configuration; Profile is a logical identity, not certified account isolation.",
		"Remote privacy, collaborator ACLs and private authentication are not certified. Portable attachment references are preserved, not attachment files.",
		"Pull exposes current managed Markdown and explicit or observed file deletion; intermediate revisions and Note ancestry are not imported.",
	}}
	plan.Digest = rawDigest(mustJSON(plan))
	return plan, adapter, nil
}

func PrepareGitDelivery(ctx context.Context, request GitDeliveryRequest) (GitDeliveryPlan, error) {
	plan, adapter, err := gitPlanWithoutObservation(ctx, request, "missing")
	if err != nil {
		return GitDeliveryPlan{}, err
	}
	if !plan.Review.Allowed {
		return plan, nil
	}
	expected, err := adapter.expectedRevision(ctx, plan.Binding, plan.Preview.SourceKind, plan.Preview.SourceID)
	if err != nil {
		return GitDeliveryPlan{}, err
	}
	plan.ExpectedRevision, plan.Digest = expected, ""
	plan.Digest = rawDigest(mustJSON(plan))
	return plan, nil
}

func (a *GitAdapter) expectedRevision(ctx context.Context, binding CapabilityBinding, kind ArtifactKind, sourceID string) (string, error) {
	if ctx == nil {
		return "", errors.New("Git delivery requires a context")
	}
	if err := a.validateRequestBinding(binding, false); err != nil {
		return "", err
	}
	temp, err := os.MkdirTemp("", "commandem-git-preview-")
	if err != nil {
		return "", errors.New("temporary Git review workspace could not be created")
	}
	defer os.RemoveAll(temp)
	copy := *a
	copy.worktree = filepath.Join(temp, "tree")
	git, release, err := copy.ensureOwnedWorkspace(ctx)
	if err != nil {
		return "", err
	}
	defer release()
	tip, err := copy.alignToRemote(ctx, git)
	if err != nil {
		return "", err
	}
	index, err := copy.loadIndex()
	if err != nil {
		return "", err
	}
	docs, err := copy.readGitDocuments(ctx, git, tip, index, binding)
	if err != nil {
		return "", err
	}
	if document, exists := docs[gitRemoteID(binding.ID, kind, sourceID)]; exists {
		return document.remoteRevision, nil
	}
	return "missing", nil
}

func ApplyGitDelivery(ctx context.Context, store *OperationsStore, plan GitDeliveryPlan, approvedDigest string) (GitDeliveryResult, error) {
	if store == nil || ctx == nil || plan.SchemaVersion != GitDeliverySchemaVersion || !validProofDigest(plan.Digest) || subtle.ConstantTimeCompare([]byte(plan.Digest), []byte(approvedDigest)) != 1 || !validGitExpectedRevision(plan.ExpectedRevision) {
		return GitDeliveryResult{}, errors.New("Git delivery requires its exact reviewed plan approval")
	}
	recomputed, adapter, err := gitPlanWithoutObservation(ctx, plan.Request, plan.ExpectedRevision)
	if err != nil || canonicalJSON(recomputed) != canonicalJSON(plan) || !plan.Review.Allowed || VerifyOutboundApproval(plan.Review, plan.Preview, plan.Review.Digest) != nil {
		return GitDeliveryResult{}, errors.New("Git delivery plan no longer matches its reviewed request")
	}
	// Keep the store and its lock outside both the ordinary checkout and the
	// owned namespace, using the existing physical containment check.
	if err := gitDeliveryStateOutside(store, adapter); err != nil {
		return GitDeliveryResult{}, err
	}
	if _, err := store.CreateCapabilityBinding(plan.Binding); err != nil {
		return GitDeliveryResult{}, err
	}
	payload := mustJSON(gitDeliveryPayload{Preview: plan.Preview, ExpectedRevision: plan.ExpectedRevision, SelectionDigest: rawDigest(mustJSON(plan.Request.Selection))})
	review, _, err := store.SaveCapabilityReview(CapabilityReview{Capability: CollaborationCapability, BindingID: plan.Binding.ID, BindingDigest: plan.Binding.ContractDigest, CapabilityRevision: GenericGitEvidenceRevision, PreviewDigest: plan.Preview.Digest, ApprovalDigest: plan.Digest, Payload: payload, Audit: cloneCapabilityAudit(&plan.Review.Audit), Deletion: collaborationDeletion(plan.Preview)})
	if err != nil {
		return GitDeliveryResult{}, err
	}
	op, created, err := store.ConsumeCapabilityReview(CollaborationCapability, review.ID, plan.Digest)
	if err != nil {
		return GitDeliveryResult{}, err
	}
	if op.State != DeliveryDone {
		current, found, pushErr := store.RunCapabilityPush(ctx, CollaborationCapability, op.ID, adapter, RetryPolicy{})
		if found {
			op = current
		}
		if pushErr != nil {
			if failedState, _, readErr := InspectOperationsState(store); readErr == nil {
				for _, failed := range failedState.CapabilityOutbox {
					if failed.ID == op.ID {
						op = failed
						break
					}
				}
			}
			return gitDeliveryResult(op, created), pushErr
		}
		if !found {
			return gitDeliveryResult(op, created), errors.New("reviewed Git delivery is not due; retained in durable outbox")
		}
	}
	state, _, err := InspectOperationsState(store)
	if err != nil {
		return GitDeliveryResult{}, err
	}
	for _, current := range state.CapabilityOutbox {
		if current.ID == op.ID {
			return gitDeliveryResult(current, created), nil
		}
	}
	return GitDeliveryResult{}, errors.New("reviewed Git delivery disappeared from its durable outbox")
}

func gitDeliveryResult(op CapabilityOperation, created bool) GitDeliveryResult {
	result := GitDeliveryResult{SchemaVersion: GitDeliverySchemaVersion, OperationID: op.ID, BindingID: op.BindingID, State: op.State, ReviewDigest: op.ReviewDigest, Created: created}
	if op.Result != nil {
		result.RemoteID, result.RemoteRevision = op.Result.RemoteID, op.Result.RemoteRevision
	}
	return result
}

// PullGitDelivery uses only a saved strict provider contract. It records typed
// inbox observations, without applying or silently merging them into native Notes.
func PullGitDelivery(ctx context.Context, store *OperationsStore, bindingID string, limit int) ([]InboxEvent, error) {
	if store == nil || ctx == nil {
		return nil, errors.New("Git pull requires a store and context")
	}
	state, _, err := InspectOperationsState(store)
	if err != nil {
		return nil, err
	}
	binding, ok := capabilityBinding(state, CollaborationCapability, bindingID)
	if !ok {
		return nil, errors.New("saved Git binding was not found")
	}
	contract, err := decodeGitBindingContract(binding)
	if err != nil {
		return nil, err
	}
	adapter, err := NewGitAdapterWithRemote(contract.Selection.Repository, contract.Selection.Branch, contract.Selection.Namespace, contract.Selection.Remote)
	if err != nil || canonicalJSON(adapter.selection()) != canonicalJSON(contract.Selection) {
		return nil, errors.New("saved Git selection no longer matches its configured remote")
	}
	if err := gitDeliveryStateOutside(store, adapter); err != nil {
		return nil, err
	}
	return store.RunCollaborationPullPage(ctx, bindingID, limit, adapter)
}

func gitDeliveryStateOutside(store *OperationsStore, adapter *GitAdapter) error {
	statePath, err := localMarkdownSetupStatePath(store.path, adapter.Repository())
	if err != nil {
		return errors.New("Git delivery state must be outside the ordinary checkout and owned workspace")
	}
	// The metadata may be outside Repository for a linked/separate-git-dir
	// checkout. Resolve through existing ancestors before comparing a possibly
	// not-yet-created private clone subtree; no directory is created by this check.
	metadata := filepath.Dir(filepath.Dir(filepath.Dir(adapter.worktree)))
	if _, err := localMarkdownSetupStatePath(statePath, metadata); err != nil {
		return errors.New("Git delivery state must be outside the ordinary checkout and owned workspace")
	}
	return nil
}

func validGitExpectedRevision(value string) bool {
	return value == "missing" || validGitCommitID(value)
}

func gitSelectionLocalOnly(selection GitSelection) bool {
	return filepath.IsAbs(selection.RemoteURL) || strings.HasPrefix(selection.RemoteURL, "file://")
}
