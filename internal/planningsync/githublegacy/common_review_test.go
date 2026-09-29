package githublegacy

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/planningsync"
	"github.com/CommandemAI/commandem/internal/planningsync/roadmapsource"
	"github.com/CommandemAI/commandem/internal/privacy"
	"github.com/CommandemAI/commandem/internal/registry"
)

func TestMigratedIssueIdentityFlowsThroughExactCommonReview(t *testing.T) {
	mission := registry.Mission{Id: "m-1234abcd", Title: "Keep exact target", Status: "now", Issue: 42}
	store := collabsync.NewOperationsStore(filepath.Join(t.TempDir(), "operations.json"), fixedClock{now: time.Date(2026, 9, 29, 12, 0, 0, 0, time.UTC)})
	plan, err := BuildPlan("Commandem", "owner/private", []registry.Mission{mission}, nil)
	if err != nil {
		t.Fatal(err)
	}
	options := ApplyOptions{
		Connection: planningsync.ConnectionRef{Provider: Provider, Account: "github-work", Profile: "release"},
		Credential: collabsync.CredentialReference{Profile: "release", Reference: "GH_PROFILE_RELEASE"},
	}
	if _, err := ApplyPlan(store, plan, options); err != nil {
		t.Fatal(err)
	}
	state, _, err := store.Load()
	if err != nil || len(state.CapabilityBindings) != 1 {
		t.Fatalf("migrated state=%#v err=%v", state, err)
	}
	var binding planningsync.Binding
	if err := json.Unmarshal(state.CapabilityBindings[0].Contract, &binding); err != nil {
		t.Fatal(err)
	}
	if binding.RemoteObject == nil || binding.RemoteObject.Source.ID != mission.Id || binding.RemoteObject.RemoteKind != RemoteKindIssue || binding.RemoteObject.RemoteID != "42" {
		t.Fatalf("common binding lost migrated identity: %+v", binding.RemoteObject)
	}

	projection, err := roadmapsource.ProjectMission("Commandem", mission, nil)
	if err != nil {
		t.Fatal(err)
	}
	caps := planningsync.Capabilities{
		Provider: Provider, EvidenceRevision: CapabilityRevision,
		Kinds: map[planningsync.ObjectKind]planningsync.KindCapability{
			planningsync.KindMission: {
				RemoteKinds: []string{RemoteKindIssue}, ProjectionModes: []planningsync.ProjectionMode{planningsync.ProjectionObject},
				Operations: []planningsync.Operation{planningsync.OperationUpdate}, WritableFields: []string{},
				PrivateResources: collabsync.Capability{Support: collabsync.SupportSupported},
			},
		},
	}
	preview, err := planningsync.PreviewProjection(projection.Source, binding, caps, planningsync.OperationUpdate)
	if err != nil {
		t.Fatal(err)
	}
	if preview.RemoteObject == nil || *preview.RemoteObject != *binding.RemoteObject || preview.Digest == "" {
		t.Fatalf("common preview target=%+v digest=%q", preview.RemoteObject, preview.Digest)
	}
	review, err := planningsync.ReviewOutbound(preview, planningsync.PrivacyReviewInput{
		SyncPosture: planningsync.SyncPostureBound, ProjectPolicy: privacy.ProjectPolicy{Classification: privacy.ClassificationInternal},
		ProviderPosture: privacy.StatusLocal, SourceVisibility: collabsync.VisibilityProject, DestinationVisibility: collabsync.VisibilityProject,
	})
	if err != nil || !review.Allowed || review.RemoteObject == nil || *review.RemoteObject != *preview.RemoteObject {
		t.Fatalf("common review=%+v err=%v", review, err)
	}
	runtime := planningsync.NewRuntime(store)
	saved, created, err := runtime.SaveOutboundReview(planningsync.SaveReviewRequest{
		SchemaVersion: planningsync.SurfaceSchemaVersion, Preview: preview, Review: review, ApprovedDigest: review.Digest,
	})
	if err != nil || !created {
		t.Fatalf("save review=%+v created=%v err=%v", saved, created, err)
	}
	if _, created, err := runtime.EnqueueOutbound(planningsync.EnqueueReviewRequest{
		SchemaVersion: planningsync.SurfaceSchemaVersion, ReviewID: saved.ID, ApprovedDigest: review.Digest,
	}); err != nil || !created {
		t.Fatalf("enqueue created=%v err=%v", created, err)
	}
	snapshot, err := runtime.Snapshot()
	if err != nil || len(snapshot.Bindings) != 1 || snapshot.Bindings[0].RemoteID != "42" || len(snapshot.Operations) != 1 || snapshot.Operations[0].RemoteObject == nil || snapshot.Operations[0].RemoteObject.RemoteID != "42" {
		t.Fatalf("common runtime snapshot=%+v err=%v", snapshot, err)
	}
}

func TestCommonPreviewRefusesRemoteIdentityRetargeting(t *testing.T) {
	binding := planningsync.Binding{
		ID: "github-plan-exact", Connection: planningsync.ConnectionRef{Provider: Provider, Account: "acct", Profile: "profile"},
		LocalProject: "Commandem", RemoteContainer: "owner/private", Direction: planningsync.DirectionBidirectional, Authority: planningsync.AuthorityLocalPrimary,
		Mapping: planningsync.MappingProfile{Version: MappingVersion, Kinds: map[planningsync.ObjectKind]planningsync.KindMapping{
			planningsync.KindMission: {RemoteKind: RemoteKindIssue, ProjectionMode: planningsync.ProjectionObject},
		}},
		RemoteObject: &planningsync.RemoteObjectRef{Source: planningsync.ObjectRef{Project: "Commandem", Kind: planningsync.KindMission, ID: "m-1234abcd"}, RemoteKind: RemoteKindIssue, RemoteID: "42"},
	}
	caps := planningsync.Capabilities{Provider: Provider, EvidenceRevision: "caps", Kinds: map[planningsync.ObjectKind]planningsync.KindCapability{
		planningsync.KindMission: {RemoteKinds: []string{RemoteKindIssue}, ProjectionModes: []planningsync.ProjectionMode{planningsync.ProjectionObject}, Operations: []planningsync.Operation{planningsync.OperationCreate, planningsync.OperationUpdate}, WritableFields: []string{}, PrivateResources: collabsync.Capability{Support: collabsync.SupportSupported}},
	}}
	source := planningsync.PlanningObject{Ref: planningsync.ObjectRef{Project: "Commandem", Kind: planningsync.KindMission, ID: "m-87654321"}, Revision: "sha256:source", Fields: map[planningsync.Field]string{}}
	if _, err := planningsync.PreviewProjection(source, binding, caps, planningsync.OperationUpdate); err == nil || !strings.Contains(err.Error(), "remote object belongs") {
		t.Fatalf("retargeting error=%v", err)
	}
	source.Ref = binding.RemoteObject.Source
	if _, err := planningsync.PreviewProjection(source, binding, caps, planningsync.OperationCreate); err == nil || !strings.Contains(err.Error(), "create is refused") {
		t.Fatalf("duplicate create error=%v", err)
	}
}
