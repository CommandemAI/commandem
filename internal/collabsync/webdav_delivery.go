package collabsync

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/privacy"
)

const WebDAVDeliverySchemaVersion = 1

type WebDAVDeliveryRequest struct {
	SchemaVersion       int          `json:"schema_version"`
	BindingID           string       `json:"binding_id"`
	Account             string       `json:"account"`
	Profile             string       `json:"profile"`
	Collection          string       `json:"collection"`
	CredentialReference string       `json:"credential_reference"`
	Source              Source       `json:"source"`
	Operation           Operation    `json:"operation"`
	PrivacyMode         privacy.Mode `json:"privacy_mode,omitempty"`
	Acknowledged        bool         `json:"acknowledged"`
	PrivateSyncEnabled  bool         `json:"private_sync_enabled,omitempty"`
}

// This is private, content-bearing review material. Preparation is pure:
// acknowledgement approves these bytes, not a login or any future revision.
type WebDAVDeliveryPlan struct {
	SchemaVersion int                   `json:"schema_version"`
	Request       WebDAVDeliveryRequest `json:"request"`
	Binding       CapabilityBinding     `json:"binding"`
	Preview       Preview               `json:"preview"`
	Review        OutboundReview        `json:"review"`
	Disclosures   []string              `json:"disclosures"`
	Digest        string                `json:"digest"`
}

type WebDAVDeliveryResult struct {
	SchemaVersion  int           `json:"schema_version"`
	OperationID    string        `json:"operation_id"`
	BindingID      string        `json:"binding_id"`
	State          DeliveryState `json:"state"`
	ReviewDigest   string        `json:"review_digest"`
	RemoteID       string        `json:"remote_id,omitempty"`
	RemoteRevision string        `json:"remote_revision,omitempty"`
	Created        bool          `json:"created"`
}

// Options are a trusted transport boundary, never part of saved configuration.
// The resolver receives the saved Profile/reference for each actual request.
type WebDAVDeliveryOptions struct {
	Client            *http.Client
	ResolveCredential WebDAVCredentialResolver
}

// Preserve ordinary Preview fields for existing content-free projections.
// The extension binds the credential reference, which the ordinary mapping
// contract digest alone does not cover. Only this wrapper may unwrap it.
type webDAVDeliveryPayload struct {
	Preview
	WebDAVBindingDigest string `json:"webdav_binding_digest"`
}

func PrepareWebDAVDelivery(ctx context.Context, request WebDAVDeliveryRequest) (WebDAVDeliveryPlan, error) {
	if ctx == nil || ctx.Err() != nil || request.SchemaVersion != WebDAVDeliverySchemaVersion || !webDAVDeliveryUTF8(reflect.ValueOf(request)) {
		return WebDAVDeliveryPlan{}, errors.New("WebDAV delivery request schema or encoding is invalid")
	}
	for _, value := range []string{request.BindingID, request.Account, request.Profile, request.Source.Target.ProjectID, request.CredentialReference} {
		if !validLocalMarkdownSetupIdentity(value) {
			return WebDAVDeliveryPlan{}, errors.New("WebDAV delivery requires exact nonempty destination identities")
		}
	}
	collection, err := url.Parse(request.Collection)
	if err != nil || !webDAVHTTPCanonicalCollection(request.Collection, collection) {
		return WebDAVDeliveryPlan{}, errors.New("WebDAV delivery requires an exact canonical HTTPS collection")
	}
	mode, err := privacy.ParseMode(string(request.PrivacyMode))
	if err != nil || mode == privacy.ModeIncognito {
		return WebDAVDeliveryPlan{}, errors.New("WebDAV delivery refuses invalid privacy mode or Incognito")
	}
	request.PrivacyMode = mode
	// Detach portable slices from the caller without changing body bytes.
	request.Source.Mentions = cloneMentions(request.Source.Mentions)
	request.Source.Attachments = cloneAttachments(request.Source.Attachments)
	request.Source.Reactions = cloneReactions(request.Source.Reactions)
	binding := Binding{ID: request.BindingID, Connection: ConnectionRef{Provider: WebDAVManagedFilesProvider, Account: request.Account, Profile: request.Profile, Endpoint: request.Collection}, LocalProjectID: request.Source.Target.ProjectID, RemoteContainer: request.Collection, Direction: DirectionBoth, Authority: AuthorityLocalPrimary, Mapping: WebDAVManagedFilesMapping()}
	credential := CredentialReference{Profile: request.Profile, Reference: request.CredentialReference}
	if validateCredentialReference(binding, credential) != nil {
		return WebDAVDeliveryPlan{}, errors.New("WebDAV delivery credential reference is invalid")
	}
	capBinding, err := capabilityBindingFromRuntime(RuntimeBinding{Binding: binding, Credential: credential, CapabilityRevision: WebDAVManagedFilesEvidenceRevision})
	if err != nil {
		return WebDAVDeliveryPlan{}, errors.New("WebDAV destination configuration is invalid")
	}
	preview, err := PreviewProjection(request.Source, binding, WebDAVManagedFilesCapabilities(), request.Operation)
	if err != nil || validateWebDAVWrites(preview) != nil || len(mustJSON(preview)) > webDAVMaxFileBytes {
		return WebDAVDeliveryPlan{}, errors.New("WebDAV delivery source or portable projection is invalid")
	}
	review, err := ReviewOutbound(preview, WebDAVManagedFilesEvidenceRevision, PrivacyReviewInput{SyncPosture: SyncPostureBound, PrivacyMode: mode, ProjectPolicy: privacy.ProjectPolicy{Classification: privacy.ClassificationInternal}, ProviderPosture: privacy.StatusUnknown, DestinationVisibility: request.Source.Visibility, ProviderRetention: RetentionUnknown, PrivateResources: WebDAVManagedFilesCapabilities().Resources[request.Source.Kind].Features[FeaturePrivateResources], Acknowledged: request.Acknowledged, PrivateSyncEnabled: request.PrivateSyncEnabled})
	if err != nil {
		return WebDAVDeliveryPlan{}, errors.New("WebDAV delivery privacy review is invalid")
	}
	plan := WebDAVDeliveryPlan{SchemaVersion: WebDAVDeliverySchemaVersion, Request: request, Binding: capBinding, Preview: preview, Review: review, Disclosures: []string{
		"Only the explicit existing HTTPS collection receives managed Markdown; setup creates no collection and changes no destination default.",
		"Preview resolves no credential, contacts no server and saves no configuration or content. Apply retains the exact reviewed operation in the shared durable outbox.",
		"Credentials resolve only from the exact saved Profile and reference at request time. Profile is a logical identity, not certified account isolation.",
		"Strong ETag writes protect acknowledged baselines and in-flight races; the review does not bind an expected remote ETag or certify arbitrary stale reviews.",
		"Remote ACLs, private-resource preservation and retention are unknown. Private exports are refused; Nextcloud services and native comments are not integrated.",
		"Explicit bounded Pull records current managed files and scrubbed tombstones in the shared inbox; it neither imports native Notes nor grants a write baseline.",
		"Portable attachment references are retained, not attachment files. Immutable history, Note ancestry, automatic watchers and intermediate remote revisions are unavailable.",
	}}
	plan.Digest = digestBytes(mustJSON(plan))
	return plan, nil
}

func webDAVDeliveryUTF8(value reflect.Value) bool {
	switch value.Kind() {
	case reflect.String:
		return utf8.ValidString(value.String())
	case reflect.Struct:
		for i := 0; i < value.NumField(); i++ {
			if value.Type().Field(i).PkgPath == "" && !webDAVDeliveryUTF8(value.Field(i)) {
				return false
			}
		}
	case reflect.Slice, reflect.Array:
		for i := 0; i < value.Len(); i++ {
			if !webDAVDeliveryUTF8(value.Index(i)) {
				return false
			}
		}
	}
	return true
}

func webDAVImmutableBinding(binding CapabilityBinding) CapabilityBinding {
	binding = cloneCapabilityBinding(binding)
	binding.CreatedAt, binding.UpdatedAt = time.Time{}, time.Time{}
	return binding
}

func webDAVBindingDigest(binding CapabilityBinding) string {
	binding = webDAVImmutableBinding(binding)
	var contract Binding
	if decodeBindingRemovalJSON(binding.Contract, &contract) != nil {
		return ""
	}
	binding.Contract = nil
	// The shared store indents embedded JSON. Hash the strict typed contract
	// so persistence formatting cannot change the reviewed destination proof.
	// Typed hashing avoids float64 conversion of integer metadata.
	return digestBytes(mustJSON(struct {
		Binding  CapabilityBinding `json:"binding"`
		Contract Binding           `json:"contract"`
	}{binding, contract}))
}

func decodeWebDAVDeliveryBinding(binding CapabilityBinding) (Binding, error) {
	var contract Binding
	if !webDAVDeliveryUTF8(reflect.ValueOf(binding)) || validateCapabilityBinding(binding) != nil || !validProofDigest(binding.ContractDigest) || binding.ContractDigest != rawDigest(binding.Contract) || decodeBindingRemovalJSON(binding.Contract, &contract) != nil || ValidateBinding(contract) != nil {
		return Binding{}, errors.New("saved WebDAV binding requires its exact strict provider contract")
	}
	for _, value := range []string{binding.ID, binding.Account, binding.Profile, binding.LocalProject, binding.Credential.Reference} {
		if !validLocalMarkdownSetupIdentity(value) {
			return Binding{}, errors.New("saved WebDAV binding identity is invalid")
		}
	}
	collection, err := url.Parse(binding.RemoteContainer)
	runtime, runtimeErr := runtimeBindingFromCapability(binding)
	if err != nil || !webDAVHTTPCanonicalCollection(binding.RemoteContainer, collection) || runtimeErr != nil || !reflect.DeepEqual(runtime.Binding, contract) || binding.Capability != CollaborationCapability || binding.Provider != WebDAVManagedFilesProvider || contract.Connection.Endpoint != binding.RemoteContainer || binding.Direction != string(DirectionBoth) || binding.Authority != string(AuthorityLocalPrimary) || !binding.PushEnabled || !binding.PullEnabled || binding.CapabilityRevision != WebDAVManagedFilesEvidenceRevision || binding.MappingVersion != WebDAVManagedFilesEvidenceRevision || !reflect.DeepEqual(contract.Mapping, WebDAVManagedFilesMapping()) || validateCredentialReference(contract, binding.Credential) != nil {
		return Binding{}, errors.New("saved WebDAV binding disagrees with its supported scope or evidence")
	}
	return contract, nil
}

func decodeWebDAVDeliveryPayload(raw json.RawMessage) (webDAVDeliveryPayload, error) {
	var fields map[string]json.RawMessage
	if len(raw) > webDAVMaxFileBytes || !utf8.Valid(raw) || !validBindingRemovalJSONUnicode(raw) || decodeOwnedMarkdownJSON(raw, &fields) != nil || fields == nil {
		return webDAVDeliveryPayload{}, errors.New("WebDAV delivery payload is not strict bounded JSON")
	}
	var proof string
	if json.Unmarshal(fields["webdav_binding_digest"], &proof) != nil || !validProofDigest(proof) {
		return webDAVDeliveryPayload{}, errors.New("WebDAV delivery payload lacks its original destination proof")
	}
	delete(fields, "webdav_binding_digest")
	var preview Preview
	if decodeBindingRemovalJSON(mustJSON(fields), &preview) != nil || ValidatePreviewForPush(preview) != nil || validateWebDAVWrites(preview) != nil {
		return webDAVDeliveryPayload{}, errors.New("WebDAV delivery payload has an invalid exact preview")
	}
	return webDAVDeliveryPayload{Preview: preview, WebDAVBindingDigest: proof}, nil
}

func validateWebDAVDeliveryOperation(state OperationsState, operationID string) (CapabilityOperation, CapabilityBinding, error) {
	var op CapabilityOperation
	for _, current := range state.CapabilityOutbox {
		if current.Capability == CollaborationCapability && current.ID == operationID {
			op = current
			break
		}
	}
	binding, found := capabilityBinding(state, CollaborationCapability, op.BindingID)
	contract, err := decodeWebDAVDeliveryBinding(binding)
	if op.ID == "" || !found || err != nil || op.BindingDigest != binding.ContractDigest || op.CapabilityRevision != binding.CapabilityRevision || !validProofDigest(op.ReviewDigest) || op.PayloadDigest != rawDigest(op.Payload) {
		return op, binding, errors.New("retained WebDAV delivery or destination proof is invalid")
	}
	payload, err := decodeWebDAVDeliveryPayload(op.Payload)
	p := payload.Preview
	if err != nil || payload.WebDAVBindingDigest != webDAVBindingDigest(binding) || p.Digest != op.PreviewDigest || p.BindingID != binding.ID || p.Connection != contract.Connection || p.RemoteContainer != binding.RemoteContainer || p.Target.ProjectID != binding.LocalProject || p.Direction != contract.Direction || p.Authority != contract.Authority || p.MappingVersion != binding.MappingVersion || p.Egress.Visibility == VisibilityPrivate {
		return op, binding, errors.New("retained WebDAV delivery no longer matches its original destination")
	}
	audience, audienceErr := digestJSON(OutboundAudience{Provider: binding.Provider, Account: binding.Account, Profile: binding.Profile, RemoteContainer: binding.RemoteContainer, Visibility: p.Egress.Visibility})
	if op.Audit == nil || validateCapabilityAudit(op.Audit) != nil || audienceErr != nil || op.Audit.AudienceDigest != audience || (op.Audit.PrivacyMode != privacy.ModeStandard && op.Audit.PrivacyMode != privacy.ModeStrict) || (op.Audit.Decision != privacy.DecisionAllow && op.Audit.Decision != privacy.DecisionRequireAck) || op.Audit.Retention.Provider != RetentionUnknown || op.Audit.Retention.LocalPayload != "mode_0600_until_explicit_deletion" || op.Audit.Retention.AuditReceipt != "content_free_durable" {
		return op, binding, errors.New("retained WebDAV delivery lacks compatible original privacy evidence")
	}
	return op, binding, nil
}

func ApplyWebDAVDelivery(ctx context.Context, store *OperationsStore, plan WebDAVDeliveryPlan, approvedDigest string, options WebDAVDeliveryOptions) (WebDAVDeliveryResult, error) {
	if ctx == nil || ctx.Err() != nil || store == nil || plan.SchemaVersion != WebDAVDeliverySchemaVersion || !validProofDigest(plan.Digest) || subtle.ConstantTimeCompare([]byte(plan.Digest), []byte(approvedDigest)) != 1 {
		return WebDAVDeliveryResult{}, errors.New("WebDAV delivery requires its exact reviewed plan approval")
	}
	recomputed, err := PrepareWebDAVDelivery(ctx, plan.Request)
	contract, bindingErr := decodeWebDAVDeliveryBinding(plan.Binding)
	normalized := plan
	normalized.Binding = cloneCapabilityBinding(plan.Binding)
	normalized.Binding.Contract = mustJSON(contract)
	if err != nil || bindingErr != nil || !reflect.DeepEqual(recomputed, normalized) || !plan.Review.Allowed || VerifyOutboundApproval(plan.Review, plan.Preview, plan.Review.Digest) != nil {
		return WebDAVDeliveryResult{}, errors.New("WebDAV delivery plan no longer matches its allowed reviewed request")
	}
	store, state, err := webDAVDeliveryStore(store)
	if err != nil {
		return WebDAVDeliveryResult{}, err
	}
	payload := mustJSON(webDAVDeliveryPayload{Preview: plan.Preview, WebDAVBindingDigest: webDAVBindingDigest(plan.Binding)})
	if len(payload) > webDAVMaxFileBytes {
		return WebDAVDeliveryResult{}, errors.New("WebDAV reviewed payload exceeds its bounded size")
	}
	reviewID := stableID("capability-review", CollaborationCapability+"\x00"+plan.Binding.ID+"\x00"+plan.Digest)
	operationID := stableID("capability-outbox", CollaborationCapability+"\x00"+plan.Binding.ID+"\x00"+plan.Digest)
	for _, current := range state.CapabilityOutbox {
		if current.ID == operationID {
			op, binding, validateErr := validateWebDAVDeliveryOperation(state, operationID)
			storedPayload, payloadErr := decodeWebDAVDeliveryPayload(op.Payload)
			if validateErr != nil || payloadErr != nil || webDAVBindingDigest(binding) != webDAVBindingDigest(plan.Binding) || op.ReviewID != reviewID || !reflect.DeepEqual(storedPayload, webDAVDeliveryPayload{Preview: plan.Preview, WebDAVBindingDigest: webDAVBindingDigest(plan.Binding)}) {
				return WebDAVDeliveryResult{}, errors.New("saved WebDAV delivery differs from this exact reviewed plan")
			}
			if op.State == DeliveryDone {
				return webDAVDeliveryResult(op, false), nil
			}
			return runWebDAVDelivery(ctx, store, state, op.ID, false, options)
		}
	}
	if options.ResolveCredential == nil {
		return WebDAVDeliveryResult{}, errors.New("WebDAV delivery requires an explicit credential resolver")
	}
	if _, err := webDAVDeliveryStateDirectory(store, plan.Binding, false); err != nil {
		return WebDAVDeliveryResult{}, err
	}
	if _, err := store.CreateCapabilityBinding(plan.Binding); err != nil {
		return WebDAVDeliveryResult{}, errors.New("WebDAV binding could not be created without replacing saved configuration")
	}
	review, _, err := store.SaveCapabilityReview(CapabilityReview{Capability: CollaborationCapability, BindingID: plan.Binding.ID, BindingDigest: plan.Binding.ContractDigest, CapabilityRevision: WebDAVManagedFilesEvidenceRevision, PreviewDigest: plan.Preview.Digest, ApprovalDigest: plan.Digest, Payload: payload, Audit: cloneCapabilityAudit(&plan.Review.Audit), Deletion: collaborationDeletion(plan.Preview)})
	if err != nil {
		return WebDAVDeliveryResult{}, errors.New("WebDAV review could not be retained for its exact binding")
	}
	op, created, err := store.ConsumeCapabilityReview(CollaborationCapability, review.ID, plan.Digest)
	if err != nil {
		return WebDAVDeliveryResult{}, errors.New("WebDAV review could not be consumed by the shared outbox")
	}
	state, _, err = InspectOperationsState(store)
	if err != nil {
		return webDAVDeliveryResult(op, created), errors.New("retained WebDAV delivery state could not be inspected")
	}
	return runWebDAVDelivery(ctx, store, state, op.ID, created, options)
}

func RetryWebDAVDelivery(ctx context.Context, store *OperationsStore, operationID string, options WebDAVDeliveryOptions) (WebDAVDeliveryResult, error) {
	if ctx == nil || ctx.Err() != nil || !validLocalMarkdownSetupIdentity(operationID) {
		return WebDAVDeliveryResult{}, errors.New("WebDAV retry requires an exact operation and context")
	}
	store, state, err := webDAVDeliveryStore(store)
	if err != nil {
		return WebDAVDeliveryResult{}, err
	}
	return runWebDAVDelivery(ctx, store, state, operationID, false, options)
}

func runWebDAVDelivery(ctx context.Context, store *OperationsStore, state OperationsState, operationID string, created bool, options WebDAVDeliveryOptions) (WebDAVDeliveryResult, error) {
	op, binding, err := validateWebDAVDeliveryOperation(state, operationID)
	if err != nil {
		return WebDAVDeliveryResult{}, err
	}
	if op.State == DeliveryDone {
		return webDAVDeliveryResult(op, created), nil
	}
	if err := webDAVDeliveryDue(state, op, store.clock.Now()); err != nil {
		return webDAVDeliveryResult(op, created), err
	}
	if options.ResolveCredential == nil {
		return webDAVDeliveryResult(op, created), errors.New("WebDAV delivery requires an explicit credential resolver")
	}
	adapter, err := newWebDAVDeliveryAdapter(store, binding, options)
	if err != nil {
		return webDAVDeliveryResult(op, created), err
	}
	// Revalidate the complete retained proof under the same lock as its exact
	// lease claim. A subsequent binding reload is checked again by the wrapper.
	claimed, found, err := store.claimCapabilityDueChecked(CollaborationCapability, operationID, RetryPolicy{}, func(current OperationsState, now time.Time) error {
		currentOp, currentBinding, err := validateWebDAVDeliveryOperation(current, operationID)
		if err != nil || !reflect.DeepEqual(currentOp, op) || webDAVBindingDigest(currentBinding) != webDAVBindingDigest(binding) {
			return errors.New("WebDAV delivery changed before its exact lease claim")
		}
		return webDAVDeliveryDue(current, currentOp, now)
	})
	if err != nil || !found {
		return webDAVDeliveryResult(op, created), errors.New("WebDAV delivery was not claimable; no other operation was attempted")
	}
	_, _, deliveryErr := store.runClaimedCapabilityPush(ctx, CollaborationCapability, claimed, found, nil, adapter, RetryPolicy{})
	latest, _, readErr := InspectOperationsState(store)
	if readErr == nil {
		for _, current := range latest.CapabilityOutbox {
			if current.ID == operationID {
				op = current
				break
			}
		}
	}
	if deliveryErr != nil {
		return webDAVDeliveryResult(op, created), errors.New("WebDAV delivery failed; its original operation remains in the shared outbox")
	}
	if readErr != nil || op.State != DeliveryDone || op.Result == nil {
		return webDAVDeliveryResult(op, created), errors.New("WebDAV delivery was not confirmed by the shared runtime")
	}
	return webDAVDeliveryResult(op, created), nil
}

func webDAVDeliveryDue(state OperationsState, op CapabilityOperation, now time.Time) error {
	if op.State != DeliveryQueued && op.State != DeliveryRetry && op.State != DeliveryExecuting || op.Attempts >= (RetryPolicy{}).normalized().MaxAttempts {
		return errors.New("terminal or exhausted WebDAV delivery cannot be retried")
	}
	checkpoint := checkpointFor(state, capabilityCheckpointID(CollaborationCapability, op.BindingID))
	if op.NextAttemptAt.After(now) || op.LeaseExpiresAt.After(now) || checkpoint.RateLimitedUntil.After(now) {
		return errors.New("WebDAV delivery is not due; retry deadlines and active leases are preserved")
	}
	return nil
}

func webDAVDeliveryResult(op CapabilityOperation, created bool) WebDAVDeliveryResult {
	result := WebDAVDeliveryResult{SchemaVersion: WebDAVDeliverySchemaVersion, OperationID: op.ID, BindingID: op.BindingID, State: op.State, ReviewDigest: op.ReviewDigest, Created: created}
	if op.Result != nil {
		result.RemoteID, result.RemoteRevision = op.Result.RemoteID, op.Result.RemoteRevision
	}
	return result
}

func PullWebDAVDelivery(ctx context.Context, store *OperationsStore, bindingID string, limit int, options WebDAVDeliveryOptions) ([]InboxEvent, error) {
	if ctx == nil || ctx.Err() != nil || !validLocalMarkdownSetupIdentity(bindingID) || limit < 1 || limit > 500 {
		return nil, errors.New("WebDAV pull requires an exact binding and bounded page limit")
	}
	store, state, err := webDAVDeliveryStore(store)
	if err != nil {
		return nil, err
	}
	binding, found := capabilityBinding(state, CollaborationCapability, bindingID)
	if !found {
		return nil, errors.New("saved WebDAV binding was not found")
	}
	if _, err := decodeWebDAVDeliveryBinding(binding); err != nil {
		return nil, err
	}
	adapter, err := newWebDAVDeliveryAdapter(store, binding, options)
	if err != nil {
		return nil, err
	}
	events, err := store.RunCollaborationPullPage(ctx, bindingID, limit, adapter)
	if err != nil {
		return nil, errors.New("saved WebDAV observation failed; no native content import was attempted")
	}
	return events, nil
}

type webDAVDeliveryAdapter struct {
	core          *WebDAVManagedFilesAdapter
	bindingDigest string
}

func newWebDAVDeliveryAdapter(store *OperationsStore, binding CapabilityBinding, options WebDAVDeliveryOptions) (*webDAVDeliveryAdapter, error) {
	contract, err := decodeWebDAVDeliveryBinding(binding)
	if err != nil || options.ResolveCredential == nil {
		return nil, errors.New("WebDAV transport requires exact saved configuration and credential resolver")
	}
	directory, err := webDAVDeliveryStateDirectory(store, binding, true)
	if err != nil {
		return nil, err
	}
	core, err := NewWebDAVManagedFilesAdapter(WebDAVManagedFilesConfig{Connection: contract.Connection, Collection: binding.RemoteContainer, StateDirectory: directory, Credential: binding.Credential, Client: options.Client, ResolveCredential: options.ResolveCredential})
	if err != nil || validateWebDAVDeliverySidecar(core) != nil {
		return nil, errors.New("WebDAV revision sidecar is invalid; existing state was preserved")
	}
	return &webDAVDeliveryAdapter{core: core, bindingDigest: webDAVBindingDigest(binding)}, nil
}

func (a *webDAVDeliveryAdapter) Describe(ctx context.Context, connection ConnectionRef) (Capabilities, error) {
	return a.core.Describe(ctx, connection)
}

func (a *webDAVDeliveryAdapter) PushCapability(ctx context.Context, request CapabilityPushRequest) (CapabilityPushResult, error) {
	payload, err := decodeWebDAVDeliveryPayload(request.Payload)
	if err != nil || payload.WebDAVBindingDigest != a.bindingDigest || webDAVBindingDigest(request.Binding) != a.bindingDigest {
		return CapabilityPushResult{}, webDAVFailure(FailurePermanent, "webdav_delivery_scope_changed")
	}
	if _, err := decodeWebDAVDeliveryBinding(request.Binding); err != nil {
		return CapabilityPushResult{}, webDAVFailure(FailurePermanent, "webdav_delivery_scope_changed")
	}
	request.Payload = mustJSON(payload.Preview)
	// Store timestamps are bookkeeping, not reviewed request bytes. Normalize
	// them before the core hashes acceptance so a timestamp-only refresh cannot
	// invalidate recovery after an accepted PUT whose response was lost.
	request.Binding = webDAVImmutableBinding(request.Binding)
	return a.core.PushCapability(ctx, request)
}

func (a *webDAVDeliveryAdapter) PullCapability(ctx context.Context, request CapabilityPullRequest) (CapabilityPullPage, error) {
	if webDAVBindingDigest(request.Binding) != a.bindingDigest {
		return CapabilityPullPage{}, webDAVFailure(FailurePermanent, "webdav_delivery_scope_changed")
	}
	request.Binding = webDAVImmutableBinding(request.Binding)
	return a.core.PullCapability(ctx, request)
}

// Resolve the store through existing ancestors once and pin all writes to that
// physical path. Store/auxiliary symlinks are refused; no state is migrated,
// quarantined or rewritten by this preflight.
func webDAVDeliveryStore(store *OperationsStore) (*OperationsStore, OperationsState, error) {
	if store == nil || strings.TrimSpace(store.path) == "" {
		return nil, OperationsState{}, errors.New("WebDAV delivery requires an operations store")
	}
	abs, err := filepath.Abs(store.path)
	if err != nil {
		return nil, OperationsState{}, errors.New("WebDAV delivery state path is invalid")
	}
	for _, suffix := range []string{"", ".lck", ".tmp"} {
		info, err := os.Lstat(abs + suffix)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil || !info.Mode().IsRegular() || suffix != ".lck" && info.Mode().Perm()&0o077 != 0 {
			return nil, OperationsState{}, errors.New("WebDAV operations state or auxiliary entry is unsafe")
		}
	}
	parent := filepath.Dir(abs)
	ancestor, tail := parent, []string{}
	for {
		info, statErr := os.Stat(ancestor)
		if statErr == nil {
			if !info.IsDir() {
				return nil, OperationsState{}, errors.New("WebDAV operations state parent is not a directory")
			}
			physical, resolveErr := filepath.EvalSymlinks(ancestor)
			if resolveErr != nil {
				return nil, OperationsState{}, errors.New("WebDAV operations state parent cannot be resolved")
			}
			for i := len(tail) - 1; i >= 0; i-- {
				physical = filepath.Join(physical, tail[i])
			}
			store = NewOperationsStore(filepath.Join(physical, filepath.Base(abs)), store.clock)
			break
		}
		if !os.IsNotExist(statErr) || filepath.Dir(ancestor) == ancestor {
			return nil, OperationsState{}, errors.New("WebDAV operations state parent cannot be inspected")
		}
		tail = append(tail, filepath.Base(ancestor))
		ancestor = filepath.Dir(ancestor)
	}
	state, err := store.readCapabilityBindingCreateState()
	if err != nil {
		return nil, OperationsState{}, errors.New("WebDAV saved operations state is invalid or requires an explicit upgrade")
	}
	return store, state, nil
}

type webDAVDeliveryScope struct {
	SchemaVersion int    `json:"schema_version"`
	Scope         string `json:"scope"`
}

func webDAVDeliveryStateDirectory(store *OperationsStore, binding CapabilityBinding, create bool) (string, error) {
	scope := digestBytes(mustJSON(struct {
		Store   string `json:"store"`
		Binding string `json:"binding"`
	}{store.path, webDAVBindingDigest(binding)}))
	root := filepath.Join(filepath.Dir(store.path), "webdav-delivery")
	directory := filepath.Join(root, strings.TrimPrefix(scope, "sha256:"))
	for _, path := range []string{root, directory} {
		info, err := os.Lstat(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0o077 != 0 {
			return "", errors.New("WebDAV revision directory must be real and private; existing state was preserved")
		}
	}
	marker := filepath.Join(directory, "scope.json")
	if _, err := os.Lstat(directory); err == nil {
		entries, readErr := os.ReadDir(directory)
		if readErr != nil {
			return "", errors.New("WebDAV revision directory cannot be inspected")
		}
		for _, entry := range entries {
			switch entry.Name() {
			case "scope.json", "webdav-revisions.json", "webdav-revisions.json.tmp", "webdav-revisions.json.lck":
			default:
				return "", errors.New("WebDAV revision directory contains foreign state")
			}
			info, err := os.Lstat(filepath.Join(directory, entry.Name()))
			if err != nil || !info.Mode().IsRegular() || entry.Name() != "webdav-revisions.json.lck" && info.Mode().Perm()&0o077 != 0 {
				return "", errors.New("WebDAV revision entry is not a private regular file")
			}
		}
		raw, err := webDAVDeliveryReadPrivate(marker, 4096)
		var saved webDAVDeliveryScope
		if err != nil || decodeBindingRemovalJSON(raw, &saved) != nil || saved.SchemaVersion != 1 || saved.Scope != scope {
			return "", errors.New("WebDAV revision directory lacks its exact private scope marker")
		}
		return directory, nil
	}
	if !create {
		return directory, nil
	}
	if err := os.Mkdir(root, 0o700); err != nil && !os.IsExist(err) {
		return "", errors.New("WebDAV private revision root could not be created")
	}
	// Recheck a concurrently created root; Mkdir never repairs its permissions.
	info, err := os.Lstat(root)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0o077 != 0 {
		return "", errors.New("WebDAV private revision root is unsafe")
	}
	if err := os.Mkdir(directory, 0o700); err != nil {
		if os.IsExist(err) {
			return webDAVDeliveryStateDirectory(store, binding, false)
		}
		return "", errors.New("WebDAV private revision directory could not be created")
	}
	file, err := os.OpenFile(marker, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", errors.New("WebDAV private scope marker could not be created")
	}
	_, writeErr := file.Write(append(mustJSON(webDAVDeliveryScope{SchemaVersion: 1, Scope: scope}), '\n'))
	closeErr := file.Close()
	if writeErr != nil || closeErr != nil {
		return "", errors.New("WebDAV private scope marker could not be persisted")
	}
	return directory, nil
}

func webDAVDeliveryReadPrivate(path string, limit int64) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 || info.Size() > limit {
		return nil, errors.New("WebDAV private state is unsafe or exceeds its bound")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, errors.New("WebDAV private state cannot be read")
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil || int64(len(raw)) > limit {
		return nil, errors.New("WebDAV private state cannot be read within its bound")
	}
	return raw, nil
}

func validateWebDAVDeliverySidecar(adapter *WebDAVManagedFilesAdapter) error {
	if _, err := os.Lstat(adapter.statePath); os.IsNotExist(err) {
		return nil
	}
	raw, err := webDAVDeliveryReadPrivate(adapter.statePath, webDAVMaxFileBytes)
	var state webDAVRevisionState
	if err != nil || decodeBindingRemovalJSON(raw, &state) != nil || state.SchemaVersion != 1 || state.Scope != adapter.scope || state.Acknowledged == nil || state.Accepted == nil || state.Reserved == nil || len(state.Acknowledged) > webDAVMaxResources || len(state.Accepted)+len(state.Reserved) > webDAVMaxAccepted {
		return errors.New("WebDAV revision sidecar is invalid")
	}
	for key, value := range state.Acknowledged {
		if !validProofDigest(key) || !validWebDAVETag(value.ETag) || !webDAVValidSemanticRevision(value.Revision) {
			return errors.New("WebDAV acknowledged revision is invalid")
		}
	}
	for key, value := range state.Accepted {
		if !validProofDigest(key) || !validProofDigest(value.RequestDigest) || !validWebDAVName(value.Result.RemoteID+".md") || !webDAVValidSemanticRevision(value.Result.RemoteRevision) || value.Result.NextCursor != "" {
			return errors.New("WebDAV accepted delivery evidence is invalid")
		}
	}
	for key, value := range state.Reserved {
		if !validProofDigest(key) || !validProofDigest(value) {
			return errors.New("WebDAV reserved delivery evidence is invalid")
		}
		if _, accepted := state.Accepted[key]; accepted {
			return errors.New("WebDAV reserved delivery evidence is ambiguous")
		}
	}
	return nil
}
