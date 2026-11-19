package collabsync

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/CommandemAI/commandem/internal/privacy"
)

// ConformanceAdapter is the provider boundary exercised by the reusable
// Notes/Comments suite. Fixtures disclose capabilities through the same pure
// contract and move bytes through the same shared runtime as production.
type ConformanceAdapter interface {
	CapabilityOperationsAdapter
	Describe(context.Context, ConnectionRef) (Capabilities, error)
}

// ConformanceDriver supplies deterministic remote pages and observations to
// the suite. A real adapter can provide a test-only driver around an isolated
// provider fixture; the built-in fake has no network effects.
type ConformanceDriver interface {
	ConformanceAdapter
	QueuePull(expectedCursor string, page CapabilityPullPage, failure error)
	PullRequests() []CapabilityPullRequest
	PushCount() int
	PushMutationCount() int
}

type ConformanceClock interface {
	Clock
	Advance(time.Duration)
}

type ConformanceFixture struct {
	Name         string
	Store        *OperationsStore
	Native       *NativeStore
	Clock        ConformanceClock
	Adapter      ConformanceDriver
	Binding      Binding
	Capabilities Capabilities
	Credential   CredentialReference
	Comment      CanonicalChange
	NoteBase     CanonicalChange
	NoteLocal    CanonicalChange
	NoteRemote   CanonicalChange
}

type ConformanceCheck struct {
	Name   string `json:"name"`
	Passed bool   `json:"passed"`
	Detail string `json:"detail,omitempty"`
}

type ConformanceGap struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

type ConformanceReport struct {
	Fixture  string             `json:"fixture"`
	Provider string             `json:"provider"`
	Checks   []ConformanceCheck `json:"checks"`
	Open     []ConformanceGap   `json:"open"`
}

func (r ConformanceReport) Passed() bool {
	if len(r.Checks) == 0 {
		return false
	}
	for _, check := range r.Checks {
		if !check.Passed {
			return false
		}
	}
	return true
}

func (r *ConformanceReport) add(name string, passed bool, detail string) {
	if passed {
		detail = ""
	}
	r.Checks = append(r.Checks, ConformanceCheck{Name: name, Passed: passed, Detail: detail})
}

type fakePullStep struct {
	expectedCursor string
	page           CapabilityPullPage
	failure        error
}

// AdversarialFakeAdapter is a deterministic contract fake. It rejects drifted
// binding identity, malformed or tampered previews, unsupported private
// resources, and idempotency-key reuse with different bytes.
type AdversarialFakeAdapter struct {
	mu            sync.Mutex
	Capabilities  Capabilities
	pushes        map[string]fakePush
	pushCount     int
	pushMutations int
	pullSteps     []fakePullStep
	pullRequests  []CapabilityPullRequest
}

type fakePush struct {
	payloadDigest string
	result        CapabilityPushResult
}

func NewAdversarialFakeAdapter(capabilities Capabilities) *AdversarialFakeAdapter {
	return &AdversarialFakeAdapter{Capabilities: capabilities, pushes: map[string]fakePush{}}
}

// AdversarialFakeCapabilities is the fixed descriptor used by the built-in
// network-free reference fixture and provider-neutral catalog. Individual
// negative tests may deliberately construct narrower or dishonest variants.
func AdversarialFakeCapabilities() Capabilities {
	supported := Capability{Support: SupportSupported}
	fields := func(names ...string) map[string]FieldCapability {
		out := make(map[string]FieldCapability, len(names))
		for _, name := range names {
			out[name] = FieldCapability{Capability: supported}
		}
		return out
	}
	operations := func(values ...Operation) map[Operation]Capability {
		out := make(map[Operation]Capability, len(values))
		for _, operation := range values {
			out[operation] = supported
		}
		return out
	}
	features := func(values ...Feature) map[Feature]Capability {
		out := make(map[Feature]Capability, len(values))
		for _, feature := range values {
			out[feature] = supported
		}
		return out
	}
	return Capabilities{
		SchemaVersion: SchemaVersion, Provider: "adversarial_fake", EvidenceRevision: "adversarial-fake/v1",
		Resources: map[ArtifactKind]ResourceCapability{
			ArtifactNote: {
				RemoteKinds: []string{"fake_note"},
				Operations:  operations(OperationRead, OperationCreate, OperationEdit, OperationDelete),
				Fields:      fields("title", "body", "visibility", "mentions", "attachments"),
				Features:    features(FeatureRevisionHistory, FeaturePreconditions, FeatureMentions, FeatureAttachments, FeaturePermissions, FeatureCursors, FeatureOfflineWrites, FeaturePrivateResources, FeatureIdempotency, FeatureTombstones),
			},
			ArtifactComment: {
				RemoteKinds: []string{"fake_comment"},
				Operations:  operations(OperationRead, OperationCreate, OperationEdit, OperationDelete, OperationReply, OperationReact, OperationResolve),
				Fields:      fields("body", "visibility", "parent", "mentions", "attachments", "reactions", "resolved"),
				Features:    features(FeatureReactions, FeatureMentions, FeatureAttachments, FeaturePermissions, FeatureCursors, FeatureOfflineWrites, FeaturePrivateResources, FeatureIdempotency, FeatureTombstones),
			},
		},
	}
}

func (a *AdversarialFakeAdapter) Describe(_ context.Context, connection ConnectionRef) (Capabilities, error) {
	if a == nil {
		return Capabilities{}, errors.New("adversarial collaboration adapter is required")
	}
	if connection.Provider != a.Capabilities.Provider {
		return Capabilities{}, errors.New("capability discovery connection does not match provider")
	}
	return cloneConformanceValue(a.Capabilities)
}

// validatedConformancePush decodes and checks a reviewed push request against
// the envelope/payload/identity/capability rules the honest fake enforces,
// without recording any mutation. It is factored out so a deliberately BROKEN
// adapter variant (conformance_broken_adapter_test.go) can reuse the same
// honest validation while still injecting exactly one specific defect (a
// malformed result, a duplicate mutation, or a capability lie) downstream of
// it -- proving RunConformance actually rejects a bad adapter rather than
// only ever passing a correctly-behaving one.
func validatedConformancePush(capabilities Capabilities, request CapabilityPushRequest) (Preview, error) {
	if request.Binding.Capability != CollaborationCapability || request.Binding.Provider != capabilities.Provider || request.Binding.Account == "" || request.Binding.Profile == "" || request.Binding.Credential.Profile != request.Binding.Profile || request.IdempotencyKey == "" {
		return Preview{}, conformanceDeliveryError("invalid_envelope", "invalid collaboration capability envelope")
	}
	var preview Preview
	if err := json.Unmarshal(request.Payload, &preview); err != nil || ValidatePreviewForPush(preview) != nil {
		return Preview{}, conformanceDeliveryError("invalid_payload", "invalid reviewed collaboration preview")
	}
	if request.PreviewDigest != preview.Digest || !validProofDigest(request.ReviewDigest) || preview.BindingID != request.Binding.ID || preview.Connection.Provider != request.Binding.Provider || preview.Connection.Account != request.Binding.Account || preview.Connection.Profile != request.Binding.Profile || preview.RemoteContainer != request.Binding.RemoteContainer {
		return Preview{}, conformanceDeliveryError("identity_mismatch", "collaboration payload identity does not match binding")
	}
	resource, ok := capabilities.Resources[preview.SourceKind]
	if !ok {
		return Preview{}, conformanceDeliveryError("capability_mismatch", "resource was not advertised")
	}
	operation, ok := resource.Operations[preview.Operation]
	if !ok || !writable(operation.Support) {
		return Preview{}, conformanceDeliveryError("capability_mismatch", "operation was not advertised as writable")
	}
	if preview.Egress.Visibility == VisibilityPrivate {
		privateCapability := resource.Features[FeaturePrivateResources]
		if privateCapability.Support != SupportSupported {
			return Preview{}, conformanceDeliveryError("private_resource_unsupported", "private resource preservation was not advertised")
		}
	}
	return preview, nil
}

func (a *AdversarialFakeAdapter) PushCapability(_ context.Context, request CapabilityPushRequest) (CapabilityPushResult, error) {
	preview, err := validatedConformancePush(a.Capabilities, request)
	if err != nil {
		return CapabilityPushResult{}, err
	}
	payloadDigest := sha256.Sum256(request.Payload)
	digest := hex.EncodeToString(payloadDigest[:])
	a.mu.Lock()
	defer a.mu.Unlock()
	a.pushCount++
	if previous, exists := a.pushes[request.IdempotencyKey]; exists {
		if previous.payloadDigest != digest {
			return CapabilityPushResult{}, conformanceDeliveryError("idempotency_collision", "idempotency key was reused for different bytes")
		}
		return previous.result, nil
	}
	identity := sha256.Sum256([]byte(request.IdempotencyKey))
	result := CapabilityPushResult{RemoteID: "fake-" + hex.EncodeToString(identity[:8]), RemoteRevision: "remote:" + preview.SourceRevision}
	a.pushes[request.IdempotencyKey] = fakePush{payloadDigest: digest, result: result}
	a.pushMutations++
	return result, nil
}

func (a *AdversarialFakeAdapter) PullCapability(_ context.Context, request CapabilityPullRequest) (CapabilityPullPage, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.pullRequests = append(a.pullRequests, request)
	if len(a.pullSteps) == 0 {
		return CapabilityPullPage{}, conformanceDeliveryError("unexpected_pull", "no deterministic pull page was queued")
	}
	step := a.pullSteps[0]
	a.pullSteps = a.pullSteps[1:]
	if request.Cursor != step.expectedCursor {
		return CapabilityPullPage{}, conformanceDeliveryError("cursor_mismatch", "pull cursor did not match fixture sequence")
	}
	return step.page, step.failure
}

func (a *AdversarialFakeAdapter) QueuePull(expectedCursor string, page CapabilityPullPage, failure error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	cloned, _ := cloneConformanceValue(page)
	a.pullSteps = append(a.pullSteps, fakePullStep{expectedCursor: expectedCursor, page: cloned, failure: failure})
}

func (a *AdversarialFakeAdapter) PullRequests() []CapabilityPullRequest {
	a.mu.Lock()
	defer a.mu.Unlock()
	cloned, _ := cloneConformanceValue(a.pullRequests)
	return cloned
}

func (a *AdversarialFakeAdapter) PushCount() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.pushCount
}

// PushMutationCount reports logical remote mutations, distinct from transport
// attempts. Replaying the same idempotency key and exact bytes increments the
// request count but returns the original result without another mutation.
func (a *AdversarialFakeAdapter) PushMutationCount() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.pushMutations
}

type rateLimitOnceAdapter struct {
	delegate CapabilityOperationsAdapter
	failed   bool
}

func (a *rateLimitOnceAdapter) PushCapability(ctx context.Context, request CapabilityPushRequest) (CapabilityPushResult, error) {
	if !a.failed {
		a.failed = true
		return CapabilityPushResult{}, &DeliveryError{Kind: FailureRateLimit, Code: "fixture_throttle", RetryAfter: time.Second, Cause: errors.New("injected conformance throttle")}
	}
	return a.delegate.PushCapability(ctx, request)
}

func (a *rateLimitOnceAdapter) PullCapability(ctx context.Context, request CapabilityPullRequest) (CapabilityPullPage, error) {
	return a.delegate.PullCapability(ctx, request)
}

// RunConformance exercises the pure projection, privacy review, shared
// operations runtime, typed collaboration pull validation, and authority
// engine against isolated caller-supplied stores.
func RunConformance(ctx context.Context, fixture ConformanceFixture) ConformanceReport {
	report := ConformanceReport{Fixture: fixture.Name, Provider: fixture.Capabilities.Provider, Checks: []ConformanceCheck{}, Open: []ConformanceGap{{Name: "live_provider_round_trip", Reason: "each real adapter still requires opt-in private-resource, credential revocation, and API behavior evidence"}}}
	if fixture.Store == nil || fixture.Native == nil || fixture.Clock == nil || fixture.Adapter == nil {
		report.add("runtime_fixture", false, "isolated operations/native stores, mutable clock, and deterministic adapter driver are required")
		return report
	}
	if err := validateConformanceFixture(fixture); err != nil {
		report.add("runtime_fixture", false, err.Error())
		return report
	}

	discovered, err := fixture.Adapter.Describe(ctx, fixture.Binding.Connection)
	discoveryOK := err == nil && ValidateCapabilities(discovered) == nil && reflect.DeepEqual(discovered, fixture.Capabilities)
	report.add("capability_discovery_matches_behavioral_fixture", discoveryOK, conformanceErrorDetail(err, "discovered capabilities differ from the behavioral fixture"))
	if !discoveryOK {
		return report
	}

	wrongCredential := fixture.Credential
	wrongCredential.Profile += "-other"
	wrongProfileErr := fixture.Store.SaveBinding(fixture.Binding, wrongCredential, discovered.EvidenceRevision)
	negativeState, negativeReport, negativeLoadErr := fixture.Store.Load()
	negativeOK := wrongProfileErr != nil && negativeLoadErr == nil && negativeReport.Missing && len(negativeState.CapabilityBindings) == 0
	report.add("cross_profile_credentials_write_nothing", negativeOK, conformanceFirstError(wrongProfileErr, negativeLoadErr, "cross-Profile setup mutated state"))

	if err := fixture.Store.SaveBinding(fixture.Binding, fixture.Credential, discovered.EvidenceRevision); err != nil {
		report.add("durable_binding_preserves_account_and_profile", false, err.Error())
		return report
	}
	state, _, err := fixture.Store.Load()
	runtime, bindingFound := runtimeBinding(state, fixture.Binding.ID)
	bindingOK := err == nil && bindingFound && runtime.Binding.Connection.Account == fixture.Binding.Connection.Account && runtime.Binding.Connection.Profile == fixture.Binding.Connection.Profile && runtime.Credential.Profile == fixture.Binding.Connection.Profile
	report.add("durable_binding_preserves_account_and_profile", bindingOK, conformanceErrorDetail(err, "durable binding lost account/Profile identity"))
	if !bindingOK {
		return report
	}

	commentSource, _ := fixture.Comment.Source()
	firstSource := commentSource
	privateCapability := conformancePrivateCapability(discovered, commentSource.Kind)
	firstSource.Visibility = VisibilityPrivate
	privateInput := conformancePrivacyInput(VisibilityPrivate, privateCapability)
	privatePreview, privatePreviewErr := fixture.Store.Preview(firstSource, fixture.Binding.ID, discovered, OperationCreate)
	var privateReview OutboundReview
	if privatePreviewErr == nil {
		privateReview, privatePreviewErr = ReviewOutbound(privatePreview, discovered.EvidenceRevision, privateInput)
	}
	privateClaimSupported := privateCapability.Support == SupportSupported
	privateOK := privatePreviewErr == nil && privateReview.Allowed == privateClaimSupported
	if !privateClaimSupported {
		privateOK = privateOK && strings.Contains(strings.Join(privateReview.Denials, " "), "private-resource")
		firstSource = commentSource
	}
	report.add("private_resource_auth_matches_capability", privateOK, conformanceErrorDetail(privatePreviewErr, "private-resource review disagreed with advertised capability"))

	firstOperation, _, firstErr := enqueueConformanceSource(fixture.Store, firstSource, fixture.Binding.ID, discovered, OperationCreate, conformancePrivacyInput(firstSource.Visibility, privateCapability))
	if firstErr == nil {
		_, _, firstErr = fixture.Store.RunNextCapabilityPush(ctx, CollaborationCapability, fixture.Adapter, RetryPolicy{MaxAttempts: 3, BaseDelay: time.Second, Lease: time.Minute})
	}
	state, _, loadErr := fixture.Store.Load()
	receipt := conformanceReceiptFor(state, firstOperation.ID)
	durableFirst := conformanceOperationFor(state, firstOperation.ID)
	// The receipt must carry the exact content-free audit; ReviewDigest binds
	// the larger approval while Audit.Digest binds the receipt-safe subset.
	pushOK := firstErr == nil && loadErr == nil && receipt != nil && durableFirst != nil && receipt.Status == string(DeliveryDone) && receipt.PreviewDigest == firstOperation.Preview.Digest && receipt.ReviewDigest == durableFirst.ReviewDigest && receipt.Audit != nil && canonicalJSON(receipt.Audit) == canonicalJSON(durableFirst.Audit)
	report.add("reviewed_push_records_exact_content_free_receipt", pushOK, conformanceFirstError(firstErr, loadErr, "reviewed push did not retain exact receipt evidence"))

	pushesBeforeReplay := fixture.Adapter.PushCount()
	replayed, replayCreated, replayErr := enqueueConformanceSource(fixture.Store, firstSource, fixture.Binding.ID, discovered, OperationCreate, conformancePrivacyInput(firstSource.Visibility, privateCapability))
	state, _, _ = fixture.Store.Load()
	replayOK := replayErr == nil && !replayCreated && replayed.ID == firstOperation.ID && fixture.Adapter.PushCount() == pushesBeforeReplay && conformanceOperationCount(state, firstOperation.ID) == 1
	report.add("duplicate_delivery_reuses_operation_without_provider_replay", replayOK, conformanceErrorDetail(replayErr, "duplicate enqueue changed operation identity or replayed provider delivery"))

	// Exercise the harder duplicate-delivery boundary: the provider accepts a
	// request, then the process dies before CompleteCapabilityPush persists the
	// result. Lease recovery must resend the exact idempotency key and bytes,
	// while the adapter produces one logical remote mutation and the runtime
	// records the original provider identity on the second attempt.
	crashSource := commentSource
	crashSource.ID += "-crash-replay"
	crashSource.Revision += ":crash-replay"
	crashOperation, _, crashErr := enqueueConformanceSource(fixture.Store, crashSource, fixture.Binding.ID, discovered, OperationCreate, conformancePrivacyInput(crashSource.Visibility, privateCapability))
	crashPolicy := RetryPolicy{MaxAttempts: 3, BaseDelay: time.Second, MaxDelay: time.Second, Lease: time.Second}
	requestsBeforeCrash := fixture.Adapter.PushCount()
	mutationsBeforeCrash := fixture.Adapter.PushMutationCount()
	var acceptedResult CapabilityPushResult
	if crashErr == nil {
		var claimed CapabilityOperation
		var found bool
		claimed, found, crashErr = fixture.Store.ClaimCapabilityDue(CollaborationCapability, crashPolicy)
		if crashErr == nil && (!found || claimed.ID != crashOperation.ID) {
			crashErr = errors.New("crash-replay operation was not claimed")
		}
		if crashErr == nil {
			var crashState OperationsState
			crashState, _, crashErr = fixture.Store.Load()
			binding, ok := capabilityBinding(crashState, CollaborationCapability, claimed.BindingID)
			if crashErr == nil && !ok {
				crashErr = errors.New("crash-replay binding was not found")
			}
			if crashErr == nil {
				acceptedResult, crashErr = fixture.Adapter.PushCapability(ctx, CapabilityPushRequest{Binding: binding, Payload: append(json.RawMessage(nil), claimed.Payload...), PreviewDigest: claimed.PreviewDigest, ReviewDigest: claimed.ReviewDigest, IdempotencyKey: claimed.IdempotencyKey})
			}
		}
	}
	if crashErr == nil {
		fixture.Clock.Advance(crashPolicy.Lease + time.Nanosecond)
		var found bool
		_, found, crashErr = fixture.Store.RunNextCapabilityPush(ctx, CollaborationCapability, fixture.Adapter, crashPolicy)
		if crashErr == nil && !found {
			crashErr = errors.New("expired crash-replay lease was not recovered")
		}
	}
	crashState, _, crashLoadErr := fixture.Store.Load()
	durableCrash := conformanceOperationFor(crashState, crashOperation.ID)
	crashReplayOK := crashErr == nil && crashLoadErr == nil && durableCrash != nil && durableCrash.State == DeliveryDone && durableCrash.Attempts == 2 && durableCrash.IdempotencyKey == crashOperation.IdempotencyKey && durableCrash.Result != nil && *durableCrash.Result == acceptedResult && fixture.Adapter.PushCount() == requestsBeforeCrash+2 && fixture.Adapter.PushMutationCount() == mutationsBeforeCrash+1
	report.add("accepted_write_crash_replay_is_exactly_once_logical_mutation", crashReplayOK, conformanceFirstError(crashErr, crashLoadErr, "accepted write replay changed provider identity or produced another logical mutation"))

	retrySource := commentSource
	retrySource.ID += "-retry"
	retrySource.Revision += ":retry"
	retryOperation, _, retryErr := enqueueConformanceSource(fixture.Store, retrySource, fixture.Binding.ID, discovered, OperationCreate, conformancePrivacyInput(retrySource.Visibility, privateCapability))
	fault := &rateLimitOnceAdapter{delegate: fixture.Adapter}
	if retryErr == nil {
		_, _, retryErr = fixture.Store.RunNextCapabilityPush(ctx, CollaborationCapability, fault, RetryPolicy{MaxAttempts: 3, BaseDelay: time.Second, MaxDelay: time.Second, Lease: time.Minute})
	}
	retryState, _, _ := fixture.Store.Load()
	retrying := conformanceOperationFor(retryState, retryOperation.ID)
	partialOK := retryErr != nil && retrying != nil && retrying.State == DeliveryRetry && conformanceReceiptFor(retryState, firstOperation.ID) != nil && conformanceReceiptFor(retryState, retryOperation.ID) == nil
	if partialOK {
		fixture.Clock.Advance(time.Second)
		_, found, secondErr := fixture.Store.RunNextCapabilityPush(ctx, CollaborationCapability, fault, RetryPolicy{MaxAttempts: 3, BaseDelay: time.Second, MaxDelay: time.Second, Lease: time.Minute})
		retryState, _, _ = fixture.Store.Load()
		retried := conformanceOperationFor(retryState, retryOperation.ID)
		partialOK = secondErr == nil && found && retried != nil && retried.State == DeliveryDone && retried.Attempts == 2 && retried.IdempotencyKey == retryOperation.IdempotencyKey && conformanceReceiptFor(retryState, retryOperation.ID) != nil
	}
	report.add("throttled_partial_outage_retries_only_failed_operation", partialOK, "successful work was not retained or retry changed identity/evidence")

	deleteSource := commentSource
	deleteSource.ID += "-deleted"
	deleteSource.Revision += ":delete"
	deleteSource.Tombstone = true
	deleteOperation, _, deleteErr := enqueueConformanceSource(fixture.Store, deleteSource, fixture.Binding.ID, discovered, OperationDelete, conformancePrivacyInput(deleteSource.Visibility, privateCapability))
	if deleteErr == nil {
		_, _, deleteErr = fixture.Store.RunNextCapabilityPush(ctx, CollaborationCapability, fixture.Adapter, RetryPolicy{})
	}
	deleteState, _, _ := fixture.Store.Load()
	deleteOK := deleteErr == nil && conformanceAcknowledgedTombstone(deleteState, deleteOperation.ID, deleteSource)
	report.add("outbound_deletion_retains_acknowledged_tombstone", deleteOK, conformanceErrorDetail(deleteErr, "delete did not retain an acknowledged tombstone"))

	remoteComment := conformanceRemoteComment(fixture.Comment, fixture.Binding, "event-comment", "remote-comment", "remote:r1", false)
	remoteDelete := conformanceRemoteComment(fixture.Comment, fixture.Binding, "event-delete", "remote-deleted", "remote:delete", true)
	firstPage := CapabilityPullPage{Events: []CapabilityRemoteEvent{conformanceRemoteEvent(remoteComment), conformanceRemoteEvent(remoteDelete)}, NextCursor: "cursor-1"}
	fixture.Adapter.QueuePull("", firstPage, nil)
	added, pullErr := fixture.Store.RunCollaborationPullPage(ctx, fixture.Binding.ID, 2, fixture.Adapter)
	fixture.Adapter.QueuePull("cursor-1", CapabilityPullPage{Events: firstPage.Events, NextCursor: "cursor-2", Complete: true}, nil)
	replayedEvents, pullReplayErr := fixture.Store.RunCollaborationPullPage(ctx, fixture.Binding.ID, 2, fixture.Adapter)
	conflictingRemote := remoteComment
	conflictingRemote.Source.Body += " conflicting replay"
	conflicting := conformanceRemoteEvent(conflictingRemote)
	fixture.Adapter.QueuePull("cursor-2", CapabilityPullPage{Events: []CapabilityRemoteEvent{conflicting}, NextCursor: "must-not-advance", Complete: true}, nil)
	_, conflictErr := fixture.Store.RunCollaborationPullPage(ctx, fixture.Binding.ID, 2, fixture.Adapter)
	pullState, _, _ := fixture.Store.Load()
	pullCursor := conformanceCheckpoint(pullState, fixture.Binding.ID).PullCursor
	pulls := fixture.Adapter.PullRequests()
	paginationOK := pullErr == nil && pullReplayErr == nil && conflictErr != nil && len(added) == 2 && len(replayedEvents) == 0 && pullCursor == "cursor-2" && len(pulls) == 3 && pulls[0].Cursor == "" && pulls[1].Cursor == "cursor-1" && pulls[2].Cursor == "cursor-2" && conformanceObservedTombstone(pullState, remoteDelete.Source)
	report.add("pagination_duplicate_replay_and_conflict_are_cursor_atomic", paginationOK, conformanceFirstError(pullErr, pullReplayErr, "pagination, replay, conflict, or deletion evidence failed"))

	hostileBefore := pullCursor
	fixture.Adapter.QueuePull(hostileBefore, CapabilityPullPage{Events: []CapabilityRemoteEvent{{EventID: "hostile-json", RemoteID: "remote-hostile", RemoteRevision: "r1", Payload: json.RawMessage(`{"broken"`)}}, NextCursor: "hostile-cursor", Complete: true}, nil)
	_, invalidJSONErr := fixture.Store.RunCollaborationPullPage(ctx, fixture.Binding.ID, 1, fixture.Adapter)
	wrongProvenance := conformanceRemoteComment(fixture.Comment, fixture.Binding, "hostile-provenance", "remote-hostile-2", "r2", false)
	wrongProvenance.Source.Provenance.Account = "other-account"
	fixture.Adapter.QueuePull(hostileBefore, CapabilityPullPage{Events: []CapabilityRemoteEvent{conformanceRemoteEvent(wrongProvenance)}, NextCursor: "hostile-cursor-2", Complete: true}, nil)
	_, provenanceErr := fixture.Store.RunCollaborationPullPage(ctx, fixture.Binding.ID, 1, fixture.Adapter)
	hostileState, _, _ := fixture.Store.Load()
	hostileOK := invalidJSONErr != nil && provenanceErr != nil && conformanceCheckpoint(hostileState, fixture.Binding.ID).PullCursor == hostileBefore && len(hostileState.CapabilityInbox) == len(pullState.CapabilityInbox)
	report.add("hostile_payload_and_cross_account_provenance_write_nothing", hostileOK, conformanceFirstError(invalidJSONErr, provenanceErr, "hostile payload changed inbox or cursor"))

	commentEvent := conformanceInboxByEvent(added, remoteComment.EventID)
	engine := NewAuthorityEngine(fixture.Native, fixture.Store)
	merged, mergeErr := engine.ApplyInbound(commentEvent.ID, remoteComment.Change)
	mergedReplay, mergeReplayErr := engine.ApplyInbound(commentEvent.ID, remoteComment.Change)
	mergeState, _, _ := fixture.Store.Load()
	mergeOK := mergeErr == nil && mergeReplayErr == nil && merged.Applied && merged.Merged != nil && mergedReplay.Merged != nil && mergedReplay.Merged.ID == merged.Merged.ID && len(mergeState.Merges) == 1
	report.add("comment_apply_replay_preserves_exact_provenance_identity", mergeOK, conformanceFirstError(mergeErr, mergeReplayErr, "comment replay duplicated merge evidence"))

	conflictOK := conformanceNoteConflict(ctx, fixture, engine, hostileBefore)
	report.add("concurrent_note_edits_create_durable_non_lww_conflict", conflictOK, "concurrent Note descendants did not retain both revision identities")

	return report
}

func validateConformanceFixture(fixture ConformanceFixture) error {
	if strings.TrimSpace(fixture.Name) == "" {
		return errors.New("conformance fixture name is required")
	}
	if err := ValidateBinding(fixture.Binding); err != nil {
		return err
	}
	if err := ValidateCapabilities(fixture.Capabilities); err != nil {
		return err
	}
	if fixture.Capabilities.Provider != fixture.Binding.Connection.Provider {
		return errors.New("fixture capability provider does not match binding")
	}
	for name, change := range map[string]CanonicalChange{"comment": fixture.Comment, "note base": fixture.NoteBase, "note local": fixture.NoteLocal, "note remote": fixture.NoteRemote} {
		source, err := change.Source()
		if err != nil {
			return fmt.Errorf("%s fixture: %w", name, err)
		}
		if source.Target.ProjectID != fixture.Binding.LocalProjectID {
			return fmt.Errorf("%s fixture project does not match binding", name)
		}
	}
	return nil
}

func enqueueConformanceSource(store *OperationsStore, source Source, bindingID string, capabilities Capabilities, operation Operation, input PrivacyReviewInput) (OutboxOperation, bool, error) {
	preview, err := store.Preview(source, bindingID, capabilities, operation)
	if err != nil {
		return OutboxOperation{}, false, err
	}
	review, err := ReviewOutbound(preview, capabilities.EvidenceRevision, input)
	if err != nil {
		return OutboxOperation{}, false, err
	}
	if !review.Allowed {
		return OutboxOperation{}, false, fmt.Errorf("conformance review denied: %s", strings.Join(review.Denials, "; "))
	}
	return store.EnqueueReviewed(preview, capabilities.EvidenceRevision, review, review.Digest)
}

func conformancePrivateCapability(capabilities Capabilities, kind ArtifactKind) Capability {
	if resource, ok := capabilities.Resources[kind]; ok {
		if capability, ok := resource.Features[FeaturePrivateResources]; ok {
			return capability
		}
	}
	return Capability{Support: SupportUnsupported, Reason: "private resources are not advertised"}
}

func conformancePrivacyInput(visibility Visibility, private Capability) PrivacyReviewInput {
	return PrivacyReviewInput{SyncPosture: SyncPostureBound, PrivacyMode: privacy.ModeStandard, ProjectPolicy: privacy.ProjectPolicy{Classification: privacy.ClassificationInternal}, ProviderPosture: privacy.StatusLocal, DestinationVisibility: visibility, ProviderRetention: RetentionProviderManaged, PrivateResources: private, Acknowledged: true, PrivateSyncEnabled: true}
}

type conformanceRemote struct {
	Change         CanonicalChange
	EventID        string
	RemoteID       string
	RemoteRevision string
	Source         Source
}

func conformanceRemoteComment(template CanonicalChange, binding Binding, eventID, remoteID, revision string, tombstone bool) conformanceRemote {
	thread := *template.Thread
	comment := *template.Comment
	thread.ID = "thread-" + eventID
	comment.ID, comment.ThreadID, comment.Revision = "comment-"+eventID, thread.ID, revision
	comment.Body = "remote body " + eventID
	comment.Tombstone = tombstone
	comment.Provenance = Provenance{Origin: OriginProvider, Provider: binding.Connection.Provider, Account: binding.Connection.Account, RemoteID: remoteID}
	change := CanonicalChange{Thread: &thread, Comment: &comment}
	source, _ := change.Source()
	return conformanceRemote{Change: change, EventID: eventID, RemoteID: remoteID, RemoteRevision: revision, Source: source}
}

func conformanceRemoteEvent(remote conformanceRemote) CapabilityRemoteEvent {
	change := RemoteChange{EventID: remote.EventID, RemoteID: remote.RemoteID, RemoteRevision: remote.RemoteRevision, Source: remote.Source}
	payload, _ := json.Marshal(change)
	var deletion *CapabilityDeletion
	if remote.Source.Tombstone {
		deletion = &CapabilityDeletion{ObjectKind: remote.Source.Kind.String(), ObjectID: remote.Source.ID, Revision: remote.Source.Revision}
	}
	return CapabilityRemoteEvent{EventID: remote.EventID, RemoteID: remote.RemoteID, RemoteRevision: remote.RemoteRevision, Payload: payload, Deletion: deletion}
}

func conformanceNoteConflict(ctx context.Context, fixture ConformanceFixture, engine *AuthorityEngine, cursor string) bool {
	if err := fixture.Native.Update(func(state *NativeState) error { return applyCanonicalChange(state, fixture.NoteBase) }); err != nil {
		return false
	}
	if err := fixture.Native.Update(func(state *NativeState) error { return applyCanonicalChange(state, fixture.NoteLocal) }); err != nil {
		return false
	}
	remoteChange, err := cloneConformanceValue(fixture.NoteRemote)
	if err != nil {
		return false
	}
	remoteChange.NoteRevision.Provenance = Provenance{Origin: OriginProvider, Provider: fixture.Binding.Connection.Provider, Account: fixture.Binding.Connection.Account, RemoteID: "remote-note"}
	source, err := remoteChange.Source()
	if err != nil {
		return false
	}
	remote := conformanceRemote{Change: remoteChange, EventID: "event-note-conflict", RemoteID: "remote-note", RemoteRevision: source.Revision, Source: source}
	fixture.Adapter.QueuePull(cursor, CapabilityPullPage{Events: []CapabilityRemoteEvent{conformanceRemoteEvent(remote)}, NextCursor: "cursor-3", Complete: true}, nil)
	added, err := fixture.Store.RunCollaborationPullPage(ctx, fixture.Binding.ID, 1, fixture.Adapter)
	if err != nil || len(added) != 1 {
		return false
	}
	result, err := engine.ApplyInbound(added[0].ID, remoteChange)
	if err != nil || result.Applied || result.Conflict == nil || result.Conflict.LocalRevision != fixture.NoteLocal.NoteRevision.ID || result.Conflict.RemoteRevision != remoteChange.NoteRevision.ID || result.Conflict.BaseRevision != fixture.NoteBase.NoteRevision.ID {
		return false
	}
	native, _, err := fixture.Native.Load()
	if err != nil {
		return false
	}
	_, current, exists := currentNote(native, fixture.NoteBase.NoteDocument.ID)
	state, _, err := fixture.Store.Load()
	return err == nil && exists && current.ID == fixture.NoteLocal.NoteRevision.ID && len(state.Conflicts) == 1
}

func conformanceDeliveryError(code, message string) error {
	return &DeliveryError{Kind: FailurePermanent, Code: code, Cause: errors.New(message)}
}

func conformanceOperationFor(state OperationsState, id string) *CapabilityOperation {
	for i := range state.CapabilityOutbox {
		if state.CapabilityOutbox[i].ID == id {
			return &state.CapabilityOutbox[i]
		}
	}
	return nil
}

func conformanceReceiptFor(state OperationsState, operationID string) *CapabilityReceipt {
	for i := range state.CapabilityReceipts {
		if state.CapabilityReceipts[i].OperationID == operationID {
			return &state.CapabilityReceipts[i]
		}
	}
	return nil
}

func conformanceOperationCount(state OperationsState, id string) int {
	count := 0
	for _, operation := range state.CapabilityOutbox {
		if operation.ID == id {
			count++
		}
	}
	return count
}

func conformanceAcknowledgedTombstone(state OperationsState, operationID string, source Source) bool {
	for _, tombstone := range state.CapabilityTombstones {
		if tombstone.Capability == CollaborationCapability && tombstone.OperationID == operationID && tombstone.State == TombstoneAcknowledged && tombstone.Deletion.ObjectKind == source.Kind.String() && tombstone.Deletion.ObjectID == source.ID && tombstone.Deletion.Revision == source.Revision {
			return true
		}
	}
	return false
}

func conformanceObservedTombstone(state OperationsState, source Source) bool {
	for _, tombstone := range state.CapabilityTombstones {
		if tombstone.Capability == CollaborationCapability && tombstone.State == TombstoneObserved && tombstone.Deletion.ObjectKind == source.Kind.String() && tombstone.Deletion.ObjectID == source.ID && tombstone.Deletion.Revision == source.Revision {
			return true
		}
	}
	return false
}

func conformanceCheckpoint(state OperationsState, bindingID string) BindingCheckpoint {
	want := capabilityCheckpointID(CollaborationCapability, bindingID)
	for _, checkpoint := range state.Checkpoints {
		if checkpoint.BindingID == want {
			return checkpoint
		}
	}
	return BindingCheckpoint{}
}

func conformanceInboxByEvent(events []InboxEvent, eventID string) InboxEvent {
	for _, event := range events {
		if event.Change.EventID == eventID {
			return event
		}
	}
	return InboxEvent{}
}

func cloneConformanceValue[T any](value T) (T, error) {
	var cloned T
	raw, err := json.Marshal(value)
	if err != nil {
		return cloned, err
	}
	err = json.Unmarshal(raw, &cloned)
	return cloned, err
}

func conformanceErrorDetail(err error, fallback string) string {
	if err != nil {
		return err.Error()
	}
	return fallback
}

func conformanceFirstError(first, second error, fallback string) string {
	if first != nil {
		return first.Error()
	}
	if second != nil {
		return second.Error()
	}
	return fallback
}
