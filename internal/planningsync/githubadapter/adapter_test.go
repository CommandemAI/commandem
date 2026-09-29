package githubadapter

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/planningsync"
	"github.com/CommandemAI/commandem/internal/privacy"
)

type mutationFixtureRunner struct {
	requests []MutationRequest
	result   MutationResult
	err      error
}

func (r *mutationFixtureRunner) RunMutation(_ context.Context, request MutationRequest) (MutationResult, error) {
	r.requests = append(r.requests, request)
	return r.result, r.err
}

type adapterClock struct{ now time.Time }

func (c adapterClock) Now() time.Time { return c.now }

func TestAdapterConsumesExactReviewedMissionThroughInjectedRunner(t *testing.T) {
	runner := &mutationFixtureRunner{result: MutationResult{RemoteID: "42", RemoteRevision: "issue-node:rev-2"}}
	adapter, runtime, preview, review := adapterRuntimeFixture(t, runner, planningsync.KindMission, planningsync.ProjectionObject)

	saved, created, err := runtime.SaveOutboundReview(planningsync.SaveReviewRequest{SchemaVersion: planningsync.SurfaceSchemaVersion, Preview: preview, Review: review, ApprovedDigest: review.Digest})
	if err != nil || !created {
		t.Fatalf("save review: created=%v err=%v", created, err)
	}
	op, created, err := runtime.EnqueueOutbound(planningsync.EnqueueReviewRequest{SchemaVersion: planningsync.SurfaceSchemaVersion, ReviewID: saved.ID, ApprovedDigest: review.Digest})
	if err != nil || !created {
		t.Fatalf("enqueue: created=%v err=%v", created, err)
	}
	delivered, found, err := runtime.Operations.RunNextCapabilityPush(context.Background(), planningsync.RuntimeCapability, adapter, collabsync.RetryPolicy{})
	if err != nil || !found || delivered.ID != op.ID || len(runner.requests) != 1 {
		t.Fatalf("push: delivered=%+v found=%v requests=%d err=%v", delivered, found, len(runner.requests), err)
	}
	request := runner.requests[0]
	if request.Repository != "owner/private" || request.Account != "github-work" || request.Profile != "release" || request.RemoteObject == nil || request.RemoteObject.RemoteID != "42" || request.Source != preview.Source || request.Operation != planningsync.OperationUpdate || request.PreviewDigest != preview.Digest || request.ReviewDigest != review.Digest || request.IdempotencyKey != op.IdempotencyKey {
		t.Fatalf("runner lost exact reviewed identity: %+v", request)
	}
	if len(request.Writes) != len(preview.Writes) || request.Writes[0] != preview.Writes[0] {
		t.Fatalf("runner payload=%+v preview=%+v", request.Writes, preview.Writes)
	}
	requestJSON := string(mustJSON(t, request))
	if strings.Contains(requestJSON, "GH_PROFILE_RELEASE") || strings.Contains(requestJSON, "credential") {
		t.Fatalf("runner received credential metadata: %s", requestJSON)
	}
	state, _, err := runtime.Operations.Load()
	if err != nil || len(state.CapabilityReceipts) != 1 {
		t.Fatalf("receipts=%+v err=%v", state.CapabilityReceipts, err)
	}
	receipt := state.CapabilityReceipts[0]
	if receipt.RemoteID != "42" || receipt.RemoteRevision != "issue-node:rev-2" || receipt.FailureCode != "" || strings.Contains(string(mustJSON(t, receipt)), preview.Writes[0].Value) {
		t.Fatalf("receipt is not content-free: %+v", receipt)
	}
}

func TestAdapterConsumesReviewedTaskAgainstExactParentIssue(t *testing.T) {
	runner := &mutationFixtureRunner{result: MutationResult{RemoteID: "42", RemoteRevision: "issue-node:rev-3"}}
	adapter, runtime, preview, review := adapterRuntimeFixture(t, runner, planningsync.KindTask, planningsync.ProjectionManagedBlock)
	if preview.Container == nil || preview.RemoteObject == nil || preview.RemoteObject.Source != *preview.Container {
		t.Fatalf("task preview did not bind exact parent issue: %+v", preview)
	}
	saved, _, err := runtime.SaveOutboundReview(planningsync.SaveReviewRequest{SchemaVersion: planningsync.SurfaceSchemaVersion, Preview: preview, Review: review, ApprovedDigest: review.Digest})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := runtime.EnqueueOutbound(planningsync.EnqueueReviewRequest{SchemaVersion: planningsync.SurfaceSchemaVersion, ReviewID: saved.ID, ApprovedDigest: review.Digest}); err != nil {
		t.Fatal(err)
	}
	if _, found, err := runtime.Operations.RunNextCapabilityPush(context.Background(), planningsync.RuntimeCapability, adapter, collabsync.RetryPolicy{}); err != nil || !found {
		t.Fatalf("task push found=%v err=%v", found, err)
	}
	if len(runner.requests) != 1 || runner.requests[0].Container == nil || runner.requests[0].Container.ID != "m-1234abcd" || runner.requests[0].RemoteObject == nil || runner.requests[0].RemoteObject.RemoteID != "42" || runner.requests[0].ProjectionMode != planningsync.ProjectionManagedBlock || runner.requests[0].ContainerField != "body" {
		t.Fatalf("task runner target=%+v", runner.requests)
	}
}

func TestAdapterRefusesRetargetCreateAndUnprovenWriteBeforeRunner(t *testing.T) {
	runner := &mutationFixtureRunner{result: MutationResult{RemoteID: "42"}}
	_, _, _, binding, caps := adapterFixtureParts(planningsync.KindMission, planningsync.ProjectionObject)
	source := missionSource()
	source.Ref.ID = "m-other123"
	if _, err := planningsync.PreviewProjection(source, binding, caps, planningsync.OperationUpdate); err == nil || !strings.Contains(err.Error(), "remote object belongs") {
		t.Fatalf("retarget error=%v", err)
	}
	if len(runner.requests) != 0 {
		t.Fatal("retarget reached runner")
	}
	createCaps := caps
	createCaps.Kinds = cloneKindCapabilities(caps.Kinds)
	missionCapability := createCaps.Kinds[planningsync.KindMission]
	missionCapability.Operations = []planningsync.Operation{planningsync.OperationCreate, planningsync.OperationUpdate}
	createCaps.Kinds[planningsync.KindMission] = missionCapability
	if _, err := planningsync.PreviewProjection(missionSource(), binding, createCaps, planningsync.OperationCreate); err == nil || !strings.Contains(err.Error(), "create is refused") {
		t.Fatalf("duplicate create error=%v", err)
	}
	if len(runner.requests) != 0 {
		t.Fatal("duplicate create reached runner")
	}
	task, _, _, taskBinding, taskCaps := adapterFixtureParts(planningsync.KindTask, planningsync.ProjectionManagedBlock)
	task.Parent = &planningsync.ObjectRef{Project: "Commandem", Kind: planningsync.KindMission, ID: "m-other123"}
	if _, err := planningsync.PreviewProjection(task, taskBinding, taskCaps, planningsync.OperationUpdate); err == nil || !strings.Contains(err.Error(), "not target") {
		t.Fatalf("task parent retarget error=%v", err)
	}
	if len(runner.requests) != 0 {
		t.Fatal("task parent retarget reached runner")
	}
	readOnly := caps
	readOnly.EvidenceRevision = "github-read-only"
	readOnly.Kinds = map[planningsync.ObjectKind]planningsync.KindCapability{
		planningsync.KindMission: {RemoteKinds: []string{"issue"}, ProjectionModes: []planningsync.ProjectionMode{planningsync.ProjectionObject}, PrivateResources: collabsync.Capability{Support: collabsync.SupportSupported}},
	}
	if _, err := NewAdapter(runner, readOnly); err == nil || !strings.Contains(err.Error(), "write operation") {
		t.Fatalf("read-only evidence created adapter: %v", err)
	}
}

func TestAdapterRefusesIdempotencyCollisionBeforeRunner(t *testing.T) {
	runner := &mutationFixtureRunner{result: MutationResult{RemoteID: "42", RemoteRevision: "rev-1"}}
	adapter, runtime, preview, review := adapterRuntimeFixture(t, runner, planningsync.KindMission, planningsync.ProjectionObject)
	first := durablePushRequest(t, runtime, preview, review)
	if _, err := adapter.PushCapability(context.Background(), first); err != nil {
		t.Fatal(err)
	}

	source, _, _, binding, caps := adapterFixtureParts(planningsync.KindMission, planningsync.ProjectionObject)
	source.Revision = "mission-rev-3"
	secondPreview, err := planningsync.PreviewProjection(source, binding, caps, planningsync.OperationUpdate)
	if err != nil {
		t.Fatal(err)
	}
	secondReview, err := planningsync.ReviewOutbound(secondPreview, planningsync.PrivacyReviewInput{SyncPosture: planningsync.SyncPostureBound, ProjectPolicy: privacy.ProjectPolicy{Classification: privacy.ClassificationInternal}, ProviderPosture: privacy.StatusLocal, SourceVisibility: collabsync.VisibilityProject, DestinationVisibility: collabsync.VisibilityProject})
	if err != nil {
		t.Fatal(err)
	}
	secondEnvelope, err := json.Marshal(planningsync.ReviewedEnvelope{SchemaVersion: planningsync.SurfaceSchemaVersion, Preview: secondPreview, Review: secondReview})
	if err != nil {
		t.Fatal(err)
	}
	second := first
	second.Payload, second.PreviewDigest, second.ReviewDigest = secondEnvelope, secondPreview.Digest, secondReview.Digest
	_, err = adapter.PushCapability(context.Background(), second)
	var delivery *collabsync.DeliveryError
	if !errors.As(err, &delivery) || delivery.Kind != collabsync.FailurePermanent || delivery.Code != "idempotency_collision" || len(runner.requests) != 1 {
		t.Fatalf("collision err=%#v runner requests=%d", err, len(runner.requests))
	}
}

func TestAdapterRefusesRunnerRetargetedResult(t *testing.T) {
	runner := &mutationFixtureRunner{result: MutationResult{RemoteID: "99", RemoteRevision: "wrong"}}
	adapter, runtime, preview, review := adapterRuntimeFixture(t, runner, planningsync.KindMission, planningsync.ProjectionObject)
	_, err := adapter.PushCapability(context.Background(), durablePushRequest(t, runtime, preview, review))
	var delivery *collabsync.DeliveryError
	if !errors.As(err, &delivery) || delivery.Kind != collabsync.FailurePermanent || delivery.Code != "retargeted_result" || len(runner.requests) != 1 {
		t.Fatalf("retargeted result err=%#v requests=%d", err, len(runner.requests))
	}
}

func TestAdapterRefusesDurableMappingDriftBeforeRunner(t *testing.T) {
	runner := &mutationFixtureRunner{result: MutationResult{RemoteID: "42"}}
	adapter, runtime, preview, review := adapterRuntimeFixture(t, runner, planningsync.KindMission, planningsync.ProjectionObject)
	request := durablePushRequest(t, runtime, preview, review)
	request.Binding.MappingVersion = "github-retargeted-v2"
	_, err := adapter.PushCapability(context.Background(), request)
	var delivery *collabsync.DeliveryError
	if !errors.As(err, &delivery) || delivery.Kind != collabsync.FailurePermanent || delivery.Code != "invalid_reviewed_operation" || len(runner.requests) != 0 {
		t.Fatalf("mapping drift err=%#v requests=%d", err, len(runner.requests))
	}
}

func TestAdapterClassifiesRetryableAndPermanentRunnerFailures(t *testing.T) {
	cases := []struct {
		name string
		run  error
		kind collabsync.FailureKind
		code string
	}{
		{name: "retry", run: &MutationError{Kind: MutationFailureTransient, Code: "network_unavailable", Cause: errors.New("offline")}, kind: collabsync.FailureTransient, code: "network_unavailable"},
		{name: "permanent", run: &MutationError{Kind: MutationFailurePermanent, Code: "validation_failed", Cause: errors.New("rejected")}, kind: collabsync.FailurePermanent, code: "validation_failed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			runner := &mutationFixtureRunner{err: tc.run}
			adapter, runtime, preview, review := adapterRuntimeFixture(t, runner, planningsync.KindMission, planningsync.ProjectionObject)
			saved, _, _ := runtime.SaveOutboundReview(planningsync.SaveReviewRequest{SchemaVersion: planningsync.SurfaceSchemaVersion, Preview: preview, Review: review, ApprovedDigest: review.Digest})
			_, _, _ = runtime.EnqueueOutbound(planningsync.EnqueueReviewRequest{SchemaVersion: planningsync.SurfaceSchemaVersion, ReviewID: saved.ID, ApprovedDigest: review.Digest})
			_, found, err := runtime.Operations.RunNextCapabilityPush(context.Background(), planningsync.RuntimeCapability, adapter, collabsync.RetryPolicy{MaxAttempts: 3})
			var delivery *collabsync.DeliveryError
			if !found || !errors.As(err, &delivery) || delivery.Kind != tc.kind || delivery.Code != tc.code {
				t.Fatalf("found=%v error=%#v", found, err)
			}
			state, _, _ := runtime.Operations.Load()
			wantState := collabsync.DeliveryRetry
			if tc.kind == collabsync.FailurePermanent {
				wantState = collabsync.DeliveryFailed
			}
			if len(state.CapabilityOutbox) != 1 || state.CapabilityOutbox[0].State != wantState || state.CapabilityOutbox[0].LastFailureCode != tc.code {
				t.Fatalf("outbox=%+v", state.CapabilityOutbox)
			}
		})
	}
}

func adapterRuntimeFixture(t *testing.T, runner MutationRunner, kind planningsync.ObjectKind, mode planningsync.ProjectionMode) (*Adapter, *planningsync.Runtime, planningsync.Preview, planningsync.OutboundReview) {
	t.Helper()
	source, operation, remote, binding, caps := adapterFixtureParts(kind, mode)
	transport, err := NewAdapter(runner, caps)
	if err != nil {
		t.Fatal(err)
	}
	store := collabsync.NewOperationsStore(filepath.Join(t.TempDir(), "operations.json"), adapterClock{now: time.Date(2026, 9, 29, 15, 0, 0, 0, time.UTC)})
	runtime := planningsync.NewRuntime(store)
	if _, err := runtime.SaveBinding(planningsync.BindingSetup{Binding: binding, Capabilities: caps, Credential: collabsync.CredentialReference{Profile: "release", Reference: "GH_PROFILE_RELEASE"}, SyncPosture: planningsync.SyncPostureBound}); err != nil {
		t.Fatal(err)
	}
	preview, err := planningsync.PreviewProjection(source, binding, caps, operation)
	if err != nil {
		t.Fatal(err)
	}
	if remote != nil && (preview.RemoteObject == nil || *preview.RemoteObject != *remote) {
		t.Fatalf("preview remote=%+v want=%+v", preview.RemoteObject, remote)
	}
	review, err := planningsync.ReviewOutbound(preview, planningsync.PrivacyReviewInput{SyncPosture: planningsync.SyncPostureBound, ProjectPolicy: privacy.ProjectPolicy{Classification: privacy.ClassificationInternal}, ProviderPosture: privacy.StatusLocal, SourceVisibility: collabsync.VisibilityProject, DestinationVisibility: collabsync.VisibilityProject})
	if err != nil || !review.Allowed {
		t.Fatalf("review=%+v err=%v", review, err)
	}
	return transport, runtime, preview, review
}

func adapterFixtureParts(kind planningsync.ObjectKind, mode planningsync.ProjectionMode) (planningsync.PlanningObject, planningsync.Operation, *planningsync.RemoteObjectRef, planningsync.Binding, planningsync.Capabilities) {
	missionRef := planningsync.ObjectRef{Project: "Commandem", Kind: planningsync.KindMission, ID: "m-1234abcd"}
	remote := &planningsync.RemoteObjectRef{Source: missionRef, RemoteKind: "issue", RemoteID: "42"}
	binding := planningsync.Binding{
		ID: "github-reviewed", Connection: planningsync.ConnectionRef{Provider: "github", Account: "github-work", Profile: "release"},
		LocalProject: "Commandem", RemoteContainer: "owner/private", Direction: planningsync.DirectionBidirectional, Authority: planningsync.AuthorityLocalPrimary, RemoteObject: remote,
		Mapping: planningsync.MappingProfile{Version: "github-reviewed-v1", Kinds: map[planningsync.ObjectKind]planningsync.KindMapping{
			planningsync.KindMission: {RemoteKind: "issue", ProjectionMode: planningsync.ProjectionObject, Fields: map[planningsync.Field]string{planningsync.FieldTitle: "title", planningsync.FieldStatus: "state"}},
			planningsync.KindTask:    {RemoteKind: "issue", ProjectionMode: planningsync.ProjectionManagedBlock, ContainerField: "body", Fields: map[planningsync.Field]string{planningsync.FieldTitle: "checklist_label", planningsync.FieldStatus: "checked", planningsync.FieldOrder: "checklist_order"}},
		}},
	}
	caps := planningsync.Capabilities{Provider: "github", EvidenceRevision: "github-write-fixture-v1", Kinds: map[planningsync.ObjectKind]planningsync.KindCapability{
		planningsync.KindMission: {RemoteKinds: []string{"issue"}, ProjectionModes: []planningsync.ProjectionMode{planningsync.ProjectionObject}, Operations: []planningsync.Operation{planningsync.OperationUpdate}, WritableFields: []string{"title", "state"}, PrivateResources: collabsync.Capability{Support: collabsync.SupportSupported}},
		planningsync.KindTask:    {RemoteKinds: []string{"issue"}, ProjectionModes: []planningsync.ProjectionMode{planningsync.ProjectionManagedBlock}, Operations: []planningsync.Operation{planningsync.OperationUpdate}, WritableFields: []string{"body", "checklist_label", "checked", "checklist_order"}, PrivateResources: collabsync.Capability{Support: collabsync.SupportSupported}},
	}}
	if kind == planningsync.KindTask {
		source := planningsync.PlanningObject{Ref: planningsync.ObjectRef{Project: "Commandem", Kind: kind, ID: "t-1234abcd"}, Parent: &missionRef, Revision: "task-rev-1", Fields: map[planningsync.Field]string{planningsync.FieldTitle: "Keep exact task", planningsync.FieldStatus: "done", planningsync.FieldOrder: "1"}}
		return source, planningsync.OperationUpdate, remote, binding, caps
	}
	return missionSource(), planningsync.OperationUpdate, remote, binding, caps
}

func missionSource() planningsync.PlanningObject {
	return planningsync.PlanningObject{Ref: planningsync.ObjectRef{Project: "Commandem", Kind: planningsync.KindMission, ID: "m-1234abcd"}, Revision: "mission-rev-2", Fields: map[planningsync.Field]string{planningsync.FieldTitle: "Exact reviewed title", planningsync.FieldStatus: "now"}}
}

func mustJSON(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func durablePushRequest(t *testing.T, runtime *planningsync.Runtime, preview planningsync.Preview, review planningsync.OutboundReview) collabsync.CapabilityPushRequest {
	t.Helper()
	saved, _, err := runtime.SaveOutboundReview(planningsync.SaveReviewRequest{SchemaVersion: planningsync.SurfaceSchemaVersion, Preview: preview, Review: review, ApprovedDigest: review.Digest})
	if err != nil {
		t.Fatal(err)
	}
	op, _, err := runtime.EnqueueOutbound(planningsync.EnqueueReviewRequest{SchemaVersion: planningsync.SurfaceSchemaVersion, ReviewID: saved.ID, ApprovedDigest: review.Digest})
	if err != nil {
		t.Fatal(err)
	}
	state, _, err := runtime.Operations.Load()
	if err != nil || len(state.CapabilityBindings) != 1 {
		t.Fatalf("binding state=%+v err=%v", state.CapabilityBindings, err)
	}
	return collabsync.CapabilityPushRequest{Binding: state.CapabilityBindings[0], Payload: op.Payload, PreviewDigest: op.PreviewDigest, ReviewDigest: op.ReviewDigest, IdempotencyKey: op.IdempotencyKey}
}

func cloneKindCapabilities(source map[planningsync.ObjectKind]planningsync.KindCapability) map[planningsync.ObjectKind]planningsync.KindCapability {
	clone := make(map[planningsync.ObjectKind]planningsync.KindCapability, len(source))
	for kind, capability := range source {
		capability.Operations = append([]planningsync.Operation(nil), capability.Operations...)
		clone[kind] = capability
	}
	return clone
}
