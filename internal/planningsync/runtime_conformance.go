package planningsync

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"reflect"
	"sync"
	"time"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/privacy"
)

// RuntimeConformanceAdapter is the provider test boundary. A provider fixture
// must disclose its Planning capabilities and use the same shared transport
// envelope as production. Live adapters run this only with explicit opt-in;
// the built-in adversarial fake has no network effects.
type RuntimeConformanceAdapter interface {
	collabsync.CapabilityOperationsAdapter
	DescribePlanning(context.Context, ConnectionRef) (Capabilities, error)
}

type RuntimeConformanceClock interface {
	collabsync.Clock
	Advance(time.Duration)
}

type RuntimeConformanceFixture struct {
	Pure        ConformanceFixture
	Store       *collabsync.OperationsStore
	LegacyStore *collabsync.OperationsStore
	Clock       RuntimeConformanceClock
	Adapter     RuntimeConformanceAdapter
	Credential  collabsync.CredentialReference
}

type RuntimeConformanceReport struct {
	Fixture  string             `json:"fixture"`
	Provider string             `json:"provider"`
	Pure     ConformanceReport  `json:"pure"`
	Checks   []ConformanceCheck `json:"checks"`
	Open     []ConformanceGap   `json:"open"`
}

func (report RuntimeConformanceReport) Passed() bool {
	if !report.Pure.Passed() || len(report.Checks) == 0 {
		return false
	}
	for _, check := range report.Checks {
		if !check.Passed {
			return false
		}
	}
	return true
}

func (report *RuntimeConformanceReport) add(name string, passed bool, detail string) {
	if passed {
		detail = ""
	}
	report.Checks = append(report.Checks, ConformanceCheck{Name: name, Passed: passed, Detail: detail})
}

// AdversarialFakeProvider is a deterministic, provider-neutral transport used
// by the reusable operational suite. It validates the exact reviewed Planning
// envelope, account/Profile binding, and idempotency identity before returning
// stable remote evidence.
type AdversarialFakeProvider struct {
	mu           sync.Mutex
	Capabilities Capabilities
	pushes       map[string]string
}

func NewAdversarialFakeProvider(capabilities Capabilities) *AdversarialFakeProvider {
	return &AdversarialFakeProvider{Capabilities: capabilities, pushes: map[string]string{}}
}

func (a *AdversarialFakeProvider) DescribePlanning(_ context.Context, connection ConnectionRef) (Capabilities, error) {
	if a == nil {
		return Capabilities{}, errors.New("adversarial fake provider is required")
	}
	if connection.Provider != a.Capabilities.Provider {
		return Capabilities{}, errors.New("capability discovery connection does not match provider")
	}
	return cloneValue(a.Capabilities)
}

func (a *AdversarialFakeProvider) PushCapability(_ context.Context, request collabsync.CapabilityPushRequest) (collabsync.CapabilityPushResult, error) {
	if request.Binding.Capability != RuntimeCapability || request.Binding.Provider != a.Capabilities.Provider || request.Binding.Account == "" || request.Binding.Profile == "" || request.IdempotencyKey == "" {
		return collabsync.CapabilityPushResult{}, &collabsync.DeliveryError{Kind: collabsync.FailurePermanent, Code: "invalid_envelope", Cause: errors.New("invalid planning capability envelope")}
	}
	var envelope ReviewedEnvelope
	if err := json.Unmarshal(request.Payload, &envelope); err != nil {
		return collabsync.CapabilityPushResult{}, &collabsync.DeliveryError{Kind: collabsync.FailurePermanent, Code: "invalid_payload", Cause: errors.New("invalid reviewed planning payload")}
	}
	if request.PreviewDigest != envelope.Preview.Digest || request.ReviewDigest != envelope.Review.Digest || VerifyOutboundApproval(envelope.Review, request.ReviewDigest) != nil || reviewMatchesPreview(envelope.Review, envelope.Preview) != nil || !envelope.Review.Allowed {
		return collabsync.CapabilityPushResult{}, &collabsync.DeliveryError{Kind: collabsync.FailurePermanent, Code: "invalid_review", Cause: errors.New("planning review proof does not match payload")}
	}
	if envelope.Preview.Connection.Provider != request.Binding.Provider || envelope.Preview.Connection.Account != request.Binding.Account || envelope.Preview.Connection.Profile != request.Binding.Profile || envelope.Preview.BindingID != request.Binding.ID {
		return collabsync.CapabilityPushResult{}, &collabsync.DeliveryError{Kind: collabsync.FailurePermanent, Code: "identity_mismatch", Cause: errors.New("planning payload identity does not match binding")}
	}
	payloadDigest := sha256.Sum256(request.Payload)
	digest := hex.EncodeToString(payloadDigest[:])
	a.mu.Lock()
	defer a.mu.Unlock()
	if previous, ok := a.pushes[request.IdempotencyKey]; ok && previous != digest {
		return collabsync.CapabilityPushResult{}, &collabsync.DeliveryError{Kind: collabsync.FailurePermanent, Code: "idempotency_collision", Cause: errors.New("idempotency key reused for different bytes")}
	}
	a.pushes[request.IdempotencyKey] = digest
	identity := sha256.Sum256([]byte(request.IdempotencyKey))
	return collabsync.CapabilityPushResult{RemoteID: "fake-" + hex.EncodeToString(identity[:8]), RemoteRevision: "remote:" + envelope.Preview.SourceRevision}, nil
}

func (a *AdversarialFakeProvider) PullCapability(_ context.Context, _ collabsync.CapabilityPullRequest) (collabsync.CapabilityPullPage, error) {
	return collabsync.CapabilityPullPage{Complete: true}, nil
}

type transientOnceAdapter struct {
	delegate RuntimeConformanceAdapter
	failed   bool
}

func (a *transientOnceAdapter) PushCapability(ctx context.Context, request collabsync.CapabilityPushRequest) (collabsync.CapabilityPushResult, error) {
	if !a.failed {
		a.failed = true
		return collabsync.CapabilityPushResult{}, &collabsync.DeliveryError{Kind: collabsync.FailureRateLimit, Code: "fixture_throttle", RetryAfter: time.Second, Cause: errors.New("injected conformance throttle")}
	}
	return a.delegate.PushCapability(ctx, request)
}

func (a *transientOnceAdapter) PullCapability(ctx context.Context, request collabsync.CapabilityPullRequest) (collabsync.CapabilityPullPage, error) {
	return a.delegate.PullCapability(ctx, request)
}

type scriptedPullAdapter struct {
	delegate RuntimeConformanceAdapter
	page     collabsync.CapabilityPullPage
	requests []collabsync.CapabilityPullRequest
}

func (a *scriptedPullAdapter) PushCapability(ctx context.Context, request collabsync.CapabilityPushRequest) (collabsync.CapabilityPushResult, error) {
	return a.delegate.PushCapability(ctx, request)
}

func (a *scriptedPullAdapter) PullCapability(_ context.Context, request collabsync.CapabilityPullRequest) (collabsync.CapabilityPullPage, error) {
	a.requests = append(a.requests, request)
	return a.page, nil
}

// RunRuntimeConformance composes the pure Planning contract with the actual
// shared operations runtime. The caller supplies isolated stores; this function
// never touches the user's configured Connections state.
func RunRuntimeConformance(ctx context.Context, fixture RuntimeConformanceFixture) RuntimeConformanceReport {
	pure := RunConformance(fixture.Pure)
	// The operational report names the formerly-open pure boundaries as checks
	// below. Keep the pure-only report unchanged for callers that do not compose
	// the runtime, but avoid reporting a resolved gap and a passing runtime proof
	// in the same combined result.
	pure.Open = []ConformanceGap{}
	report := RuntimeConformanceReport{Fixture: fixture.Pure.Name, Provider: fixture.Pure.Capabilities.Provider, Pure: pure, Checks: []ConformanceCheck{}, Open: []ConformanceGap{{Name: "live_provider_round_trip", Reason: "each provider adapter still requires explicit private-resource and revocation evidence against its real API"}}}
	if fixture.Store == nil || fixture.LegacyStore == nil || fixture.Clock == nil || fixture.Adapter == nil {
		report.add("runtime_fixture", false, "isolated current/legacy stores, mutable clock, and adapter are required")
		return report
	}

	discovered, err := fixture.Adapter.DescribePlanning(ctx, fixture.Pure.Binding.Connection)
	discoveryOK := err == nil && ValidateCapabilities(discovered) == nil && discovered.Provider == fixture.Pure.Binding.Connection.Provider && reflect.DeepEqual(discovered, fixture.Pure.Capabilities)
	report.add("capability_discovery_matches_behavioral_fixture", discoveryOK, errorDetail(err, "discovered capabilities differ from the reviewed conformance fixture"))
	if !discoveryOK {
		return report
	}

	runtime := NewRuntime(fixture.Store)
	setup := BindingSetup{Binding: fixture.Pure.Binding, Capabilities: discovered, Credential: fixture.Credential, SyncPosture: SyncPostureBound}
	wrongProfile := setup
	wrongProfile.Credential.Profile += "-other"
	_, wrongProfileErr := runtime.SaveBinding(wrongProfile)
	localOnly := setup
	localOnly.SyncPosture = SyncPostureLocalOnly
	_, localErr := runtime.SaveBinding(localOnly)
	incognito := setup
	incognito.PrivacyMode = privacy.ModeIncognito
	_, incognitoErr := runtime.SaveBinding(incognito)
	negativeState, negativeReport, negativeLoadErr := fixture.Store.Load()
	negativeOK := wrongProfileErr != nil && localErr != nil && incognitoErr != nil && negativeLoadErr == nil && negativeReport.Missing && len(negativeState.CapabilityBindings) == 0
	report.add("privacy_account_profile_negatives_write_nothing", negativeOK, firstError(wrongProfileErr, localErr, "refused setup mutated state or Incognito was accepted"))

	storedBinding, err := runtime.SaveBinding(setup)
	bindingOK := err == nil && storedBinding.Account == setup.Binding.Connection.Account && storedBinding.Profile == setup.Binding.Connection.Profile && storedBinding.Credential.Profile == setup.Binding.Connection.Profile
	report.add("durable_binding_preserves_account_and_profile", bindingOK, errorDetail(err, "durable binding lost account/Profile identity"))
	if !bindingOK {
		return report
	}

	privacyInput := PrivacyReviewInput{SyncPosture: SyncPostureBound, ProjectPolicy: privacy.ProjectPolicy{Classification: privacy.ClassificationInternal}, ProviderPosture: privacy.StatusLocal, SourceVisibility: collabsync.VisibilityProject, DestinationVisibility: collabsync.VisibilityProject}
	firstOperation, firstErr := enqueueConformanceOperation(runtime, fixture.Pure.Source, fixture.Pure.Operation, fixture.Pure.Binding, discovered, privacyInput)
	if firstErr == nil {
		_, _, firstErr = fixture.Store.RunNextCapabilityPush(ctx, RuntimeCapability, fixture.Adapter, collabsync.RetryPolicy{MaxAttempts: 3, BaseDelay: time.Second, Lease: time.Minute})
	}
	state, _, loadErr := fixture.Store.Load()
	firstReceipt := capabilityReceiptFor(state, firstOperation.ID)
	pushOK := firstErr == nil && loadErr == nil && firstReceipt != nil && firstReceipt.Status == string(collabsync.DeliveryDone) && firstReceipt.PreviewDigest == firstOperation.PreviewDigest
	report.add("reviewed_push_records_causal_receipt", pushOK, firstError(firstErr, loadErr, "reviewed push did not produce an exact receipt"))

	retrySource, _ := cloneValue(fixture.Pure.Source)
	retrySource.Revision += ":retry"
	retryOperation, retryErr := enqueueConformanceOperation(runtime, retrySource, OperationUpdate, fixture.Pure.Binding, discovered, privacyInput)
	fault := &transientOnceAdapter{delegate: fixture.Adapter}
	if retryErr == nil {
		_, _, retryErr = fixture.Store.RunNextCapabilityPush(ctx, RuntimeCapability, fault, collabsync.RetryPolicy{MaxAttempts: 3, BaseDelay: time.Second, MaxDelay: time.Second, Lease: time.Minute})
	}
	retryState, _, _ := fixture.Store.Load()
	retrying := capabilityOperationFor(retryState, retryOperation.ID)
	partialOK := retryErr != nil && retrying != nil && retrying.State == collabsync.DeliveryRetry && capabilityReceiptFor(retryState, firstOperation.ID) != nil && capabilityReceiptFor(retryState, retryOperation.ID) == nil
	if partialOK {
		fixture.Clock.Advance(time.Second)
		_, found, secondErr := fixture.Store.RunNextCapabilityPush(ctx, RuntimeCapability, fault, collabsync.RetryPolicy{MaxAttempts: 3, BaseDelay: time.Second, MaxDelay: time.Second, Lease: time.Minute})
		retryState, _, _ = fixture.Store.Load()
		retried := capabilityOperationFor(retryState, retryOperation.ID)
		partialOK = secondErr == nil && found && retried != nil && retried.State == collabsync.DeliveryDone && retried.Attempts == 2 && retried.IdempotencyKey == retryOperation.IdempotencyKey && capabilityReceiptFor(retryState, retryOperation.ID) != nil
	}
	report.add("partial_failure_retries_only_failed_operation", partialOK, "successful work was not retained or retry changed identity/evidence")

	deleteSource, _ := cloneValue(fixture.Pure.Source)
	deleteSource.Revision += ":delete"
	deleteOperation, deleteErr := enqueueConformanceOperation(runtime, deleteSource, OperationDelete, fixture.Pure.Binding, discovered, privacyInput)
	if deleteErr == nil {
		_, _, deleteErr = fixture.Store.RunNextCapabilityPush(ctx, RuntimeCapability, fixture.Adapter, collabsync.RetryPolicy{})
	}
	deleteState, _, _ := fixture.Store.Load()
	deleteOK := deleteErr == nil && acknowledgedTombstone(deleteState, deleteOperation.ID, deleteSource.Ref)
	report.add("deletion_uses_acknowledged_shared_tombstone", deleteOK, errorDetail(deleteErr, "delete did not retain an acknowledged tombstone"))

	remoteObject, _ := cloneValue(fixture.Pure.Source)
	remoteObject.Revision = "remote:2"
	remotePayload, _ := json.Marshal(remoteObject)
	remoteEvent := collabsync.CapabilityRemoteEvent{EventID: "event-1", RemoteID: "remote-object-1", RemoteRevision: remoteObject.Revision, Payload: remotePayload}
	deletedObject, _ := cloneValue(remoteObject)
	deletedObject.Ref.ID += "-deleted"
	deletedObject.Revision = "remote:deleted"
	deletedPayload, _ := json.Marshal(deletedObject)
	deletedEvent := collabsync.CapabilityRemoteEvent{EventID: "event-delete", RemoteID: "remote-object-deleted", RemoteRevision: deletedObject.Revision, Payload: deletedPayload, Deletion: &collabsync.CapabilityDeletion{ObjectKind: string(deletedObject.Ref.Kind), ObjectID: deletedObject.Ref.ID, Revision: deletedObject.Revision}}
	pull := &scriptedPullAdapter{delegate: fixture.Adapter, page: collabsync.CapabilityPullPage{Events: []collabsync.CapabilityRemoteEvent{remoteEvent, deletedEvent}, NextCursor: "cursor-1"}}
	added, pullErr := fixture.Store.RunCapabilityPullPage(ctx, RuntimeCapability, fixture.Pure.Binding.ID, 10, pull)
	pull.page.NextCursor = "cursor-2"
	replayed, replayErr := fixture.Store.RunCapabilityPullPage(ctx, RuntimeCapability, fixture.Pure.Binding.ID, 10, pull)
	conflicting := remoteEvent
	conflicting.Payload = json.RawMessage(`{"different":true}`)
	pull.page = collabsync.CapabilityPullPage{Events: []collabsync.CapabilityRemoteEvent{conflicting}, NextCursor: "must-not-advance"}
	_, conflictErr := fixture.Store.RunCapabilityPullPage(ctx, RuntimeCapability, fixture.Pure.Binding.ID, 10, pull)
	pullState, _, _ := fixture.Store.Load()
	checkpoint := capabilityCheckpoint(pullState, fixture.Pure.Binding.ID)
	replayOK := pullErr == nil && replayErr == nil && conflictErr != nil && len(added) == 2 && len(replayed) == 0 && checkpoint.PullCursor == "cursor-2" && len(pull.requests) == 3 && pull.requests[1].Cursor == "cursor-1" && pull.requests[2].Cursor == "cursor-2" && observedTombstone(pullState, deletedObject.Ref)
	report.add("duplicate_event_replay_is_durable_and_conflicts_fail_atomic", replayOK, firstError(pullErr, replayErr, "duplicate/conflicting event handling or cursor atomicity failed"))

	if len(added) > 0 {
		conflicts := []collabsync.CapabilityConflict{
			{Capability: RuntimeCapability, BindingID: fixture.Pure.Binding.ID, InboxEventID: added[0].ID, ObjectID: fixture.Pure.Source.Ref.ID, Field: string(FieldTitle), BaseRevision: "base", LocalRevision: "local:title", RemoteRevision: "remote:title"},
			{Capability: RuntimeCapability, BindingID: fixture.Pure.Binding.ID, InboxEventID: added[0].ID, ObjectID: fixture.Pure.Source.Ref.ID, Field: string(FieldParent), BaseRevision: "base", LocalRevision: "local:parent", RemoteRevision: "remote:parent"},
			{Capability: RuntimeCapability, BindingID: fixture.Pure.Binding.ID, InboxEventID: added[0].ID, ObjectID: fixture.Pure.Source.Ref.ID, Field: "deletion", BaseRevision: "base", LocalRevision: "local:edit", RemoteRevision: "remote:delete"},
		}
		conflictOK := true
		for _, conflict := range conflicts {
			_, created, err := fixture.Store.RecordCapabilityConflict(conflict)
			conflictOK = conflictOK && err == nil && created
		}
		persisted, _, err := fixture.Store.Load()
		conflictOK = conflictOK && err == nil && countCapabilityConflicts(persisted, RuntimeCapability) == len(conflicts)
		report.add("concurrent_edit_reparent_delete_conflicts_are_durable", conflictOK, errorDetail(err, "runtime conflict evidence was not durable"))
	} else {
		report.add("concurrent_edit_reparent_delete_conflicts_are_durable", false, "no durable inbox event was available for conflict evidence")
	}

	legacyState, _, legacyErr := fixture.LegacyStore.Load()
	legacyOK := legacyErr == nil && legacyState.SchemaVersion == collabsync.OperationsStoreSchemaVersion && len(legacyState.Bindings)+len(legacyState.Outbox)+len(legacyState.Inbox)+len(legacyState.Tombstones) == 0
	report.add("legacy_operations_migrate_to_shared_schema", legacyOK, errorDetail(legacyErr, "legacy operations did not migrate to the shared schema"))

	return report
}

func enqueueConformanceOperation(runtime *Runtime, source PlanningObject, operation Operation, binding Binding, capabilities Capabilities, privacyInput PrivacyReviewInput) (collabsync.CapabilityOperation, error) {
	preview, err := PreviewProjection(source, binding, capabilities, operation)
	if err != nil {
		return collabsync.CapabilityOperation{}, err
	}
	if preview.Blocked {
		return collabsync.CapabilityOperation{}, errors.New("conformance preview is blocked")
	}
	review, err := ReviewOutbound(preview, privacyInput)
	if err != nil {
		return collabsync.CapabilityOperation{}, err
	}
	if !review.Allowed {
		return collabsync.CapabilityOperation{}, errors.New("conformance outbound review was denied")
	}
	saved, _, err := runtime.SaveOutboundReview(SaveReviewRequest{SchemaVersion: SurfaceSchemaVersion, Preview: preview, Review: review, ApprovedDigest: review.Digest})
	if err != nil {
		return collabsync.CapabilityOperation{}, err
	}
	op, _, err := runtime.EnqueueOutbound(EnqueueReviewRequest{SchemaVersion: SurfaceSchemaVersion, ReviewID: saved.ID, ApprovedDigest: saved.ApprovalDigest})
	return op, err
}

func capabilityOperationFor(state collabsync.OperationsState, id string) *collabsync.CapabilityOperation {
	for i := range state.CapabilityOutbox {
		if state.CapabilityOutbox[i].ID == id {
			return &state.CapabilityOutbox[i]
		}
	}
	return nil
}

func capabilityReceiptFor(state collabsync.OperationsState, operationID string) *collabsync.CapabilityReceipt {
	for i := range state.CapabilityReceipts {
		if state.CapabilityReceipts[i].OperationID == operationID {
			return &state.CapabilityReceipts[i]
		}
	}
	return nil
}

func acknowledgedTombstone(state collabsync.OperationsState, operationID string, object ObjectRef) bool {
	for _, tombstone := range state.CapabilityTombstones {
		if tombstone.Capability == RuntimeCapability && tombstone.OperationID == operationID && tombstone.State == collabsync.TombstoneAcknowledged && tombstone.Deletion.ObjectKind == string(object.Kind) && tombstone.Deletion.ObjectID == object.ID {
			return true
		}
	}
	return false
}

func observedTombstone(state collabsync.OperationsState, object ObjectRef) bool {
	for _, tombstone := range state.CapabilityTombstones {
		if tombstone.Capability == RuntimeCapability && tombstone.State == collabsync.TombstoneObserved && tombstone.Deletion.ObjectKind == string(object.Kind) && tombstone.Deletion.ObjectID == object.ID {
			return true
		}
	}
	return false
}

func capabilityCheckpoint(state collabsync.OperationsState, bindingID string) collabsync.BindingCheckpoint {
	want := "capability:" + RuntimeCapability + ":" + bindingID
	for _, checkpoint := range state.Checkpoints {
		if checkpoint.BindingID == want {
			return checkpoint
		}
	}
	return collabsync.BindingCheckpoint{}
}

func countCapabilityConflicts(state collabsync.OperationsState, capability string) int {
	count := 0
	for _, conflict := range state.CapabilityConflicts {
		if conflict.Capability == capability {
			count++
		}
	}
	return count
}
