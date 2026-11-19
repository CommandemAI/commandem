package planningsync

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/privacy"
)

type runtimeClock struct{ now time.Time }

func (c runtimeClock) Now() time.Time { return c.now }

func planningRuntimeFixture(t *testing.T) (*Runtime, Binding, Capabilities, Preview, OutboundReview) {
	t.Helper()
	store := collabsync.NewOperationsStore(filepath.Join(t.TempDir(), "operations.json"), runtimeClock{now: time.Date(2026, 9, 27, 16, 0, 0, 0, time.UTC)})
	runtime := NewRuntime(store)
	binding := testBinding()
	caps := testCapabilities()
	if _, err := runtime.SaveBinding(BindingSetup{Binding: binding, Capabilities: caps, Credential: collabsync.CredentialReference{Profile: binding.Connection.Profile, Reference: "PLANNING_TEST_KEY"}, SyncPosture: SyncPostureBound}); err != nil {
		t.Fatal(err)
	}
	preview := privacyTestPreview(t)
	review, err := ReviewOutbound(preview, PrivacyReviewInput{SyncPosture: SyncPostureBound, ProjectPolicy: privacy.ProjectPolicy{Classification: privacy.ClassificationInternal}, ProviderPosture: privacy.StatusLocal, SourceVisibility: collabsync.VisibilityProject, DestinationVisibility: collabsync.VisibilityProject})
	if err != nil || !review.Allowed {
		t.Fatalf("review = %#v err=%v", review, err)
	}
	return runtime, binding, caps, preview, review
}

func TestRuntimeRefusesLocalOnlyAndIncognitoSetupWithoutWriting(t *testing.T) {
	path := filepath.Join(t.TempDir(), "operations.json")
	runtime := NewRuntime(collabsync.NewOperationsStore(path, runtimeClock{now: time.Now().UTC()}))
	binding, caps := testBinding(), testCapabilities()
	setup := BindingSetup{Binding: binding, Capabilities: caps, Credential: collabsync.CredentialReference{Profile: binding.Connection.Profile}, SyncPosture: SyncPostureLocalOnly}
	if _, err := runtime.SaveBinding(setup); err == nil || !strings.Contains(err.Error(), "bound posture") {
		t.Fatalf("local-only setup = %v", err)
	}
	setup.SyncPosture, setup.PrivacyMode = SyncPostureBound, privacy.ModeIncognito
	if _, err := runtime.SaveBinding(setup); err == nil || !strings.Contains(err.Error(), "Incognito") {
		t.Fatalf("Incognito setup = %v", err)
	}
	state, report, err := runtime.Operations.Load()
	if err != nil || !report.Missing || len(state.CapabilityBindings) != 0 {
		t.Fatalf("refused setup wrote state: %#v %#v %v", state, report, err)
	}
}

func TestRuntimePersistsAndAtomicallyConsumesExactOutboundReview(t *testing.T) {
	runtime, _, _, preview, review := planningRuntimeFixture(t)
	saved, created, err := runtime.SaveOutboundReview(SaveReviewRequest{SchemaVersion: SurfaceSchemaVersion, Preview: preview, Review: review, ApprovedDigest: review.Digest})
	if err != nil || !created || saved.State != collabsync.CapabilityReviewPending {
		t.Fatalf("save = %#v created=%v err=%v", saved, created, err)
	}
	if _, _, err := runtime.EnqueueOutbound(EnqueueReviewRequest{SchemaVersion: SurfaceSchemaVersion, ReviewID: saved.ID, ApprovedDigest: "sha256:wrong"}); err == nil {
		t.Fatal("wrong digest consumed review")
	}
	state, _, _ := runtime.Operations.Load()
	if len(state.CapabilityOutbox) != 0 || state.CapabilityReviews[0].State != collabsync.CapabilityReviewPending {
		t.Fatalf("failed enqueue mutated state: %#v", state)
	}
	op, created, err := runtime.EnqueueOutbound(EnqueueReviewRequest{SchemaVersion: SurfaceSchemaVersion, ReviewID: saved.ID, ApprovedDigest: review.Digest})
	if err != nil || !created || op.PreviewDigest != preview.Digest || op.ReviewDigest != review.Digest {
		t.Fatalf("enqueue = %#v created=%v err=%v", op, created, err)
	}
	replayed, created, err := runtime.EnqueueOutbound(EnqueueReviewRequest{SchemaVersion: SurfaceSchemaVersion, ReviewID: saved.ID, ApprovedDigest: review.Digest})
	if err != nil || created || replayed.ID != op.ID || replayed.IdempotencyKey != op.IdempotencyKey {
		t.Fatalf("replay = %#v created=%v err=%v", replayed, created, err)
	}

	snapshot, err := runtime.Snapshot()
	if err != nil || len(snapshot.Bindings) != 1 || len(snapshot.Operations) != 1 || len(snapshot.Health) != 1 {
		t.Fatalf("snapshot = %#v err=%v", snapshot, err)
	}
	for _, availability := range snapshot.Availability {
		if !availability.Available {
			t.Fatalf("runtime surface %s unavailable: %s", availability.Action, availability.Reason)
		}
	}
}

func TestRuntimeRejectsReviewTamperStaleEvidenceAndPrivateDowngrade(t *testing.T) {
	runtime, binding, caps, preview, review := planningRuntimeFixture(t)
	tampered := review
	tampered.Writes = append([]FieldWrite(nil), review.Writes...)
	tampered.Writes[0].Value = "changed"
	if _, _, err := runtime.SaveOutboundReview(SaveReviewRequest{SchemaVersion: SurfaceSchemaVersion, Preview: preview, Review: tampered, ApprovedDigest: review.Digest}); err == nil {
		t.Fatal("tampered review persisted")
	}

	privateReview, err := ReviewOutbound(preview, PrivacyReviewInput{SyncPosture: SyncPostureBound, ProjectPolicy: privacy.ProjectPolicy{Classification: privacy.ClassificationConfidential}, ProviderPosture: privacy.StatusLocal, SourceVisibility: collabsync.VisibilityPrivate, DestinationVisibility: collabsync.VisibilityShared})
	if err != nil || privateReview.Allowed {
		t.Fatalf("private downgrade review = %#v err=%v", privateReview, err)
	}
	if _, _, err := runtime.SaveOutboundReview(SaveReviewRequest{SchemaVersion: SurfaceSchemaVersion, Preview: preview, Review: privateReview, ApprovedDigest: privateReview.Digest}); err == nil || !strings.Contains(err.Error(), "denied") {
		t.Fatalf("private downgrade persisted: %v", err)
	}

	saved, _, err := runtime.SaveOutboundReview(SaveReviewRequest{SchemaVersion: SurfaceSchemaVersion, Preview: preview, Review: review, ApprovedDigest: review.Digest})
	if err != nil {
		t.Fatal(err)
	}
	caps.EvidenceRevision = "caps-v2"
	if _, err := runtime.SaveBinding(BindingSetup{Binding: binding, Capabilities: caps, Credential: collabsync.CredentialReference{Profile: binding.Connection.Profile, Reference: "PLANNING_TEST_KEY"}, SyncPosture: SyncPostureBound}); err == nil {
		t.Fatal("binding/capability drift with durable review was accepted")
	}
	if _, _, err := runtime.EnqueueOutbound(EnqueueReviewRequest{SchemaVersion: SurfaceSchemaVersion, ReviewID: saved.ID, ApprovedDigest: saved.ApprovalDigest}); err != nil {
		t.Fatalf("failed binding update damaged original review: %v", err)
	}
}

func TestRuntimePersistsPrivateProofAndRefusesExternalPrimaryAuthority(t *testing.T) {
	runtime, _, _, preview, _ := planningRuntimeFixture(t)
	privateReview, err := ReviewOutbound(preview, PrivacyReviewInput{SyncPosture: SyncPostureBound, ProjectPolicy: privacy.ProjectPolicy{Classification: privacy.ClassificationConfidential}, ProviderPosture: privacy.StatusLocal, SourceVisibility: collabsync.VisibilityPrivate, DestinationVisibility: collabsync.VisibilityPrivate})
	if err != nil || !privateReview.Allowed || privateReview.PrivateResources.Support != collabsync.SupportSupported {
		t.Fatalf("private proof=%#v err=%v", privateReview, err)
	}
	if _, created, err := runtime.SaveOutboundReview(SaveReviewRequest{SchemaVersion: SurfaceSchemaVersion, Preview: preview, Review: privateReview, ApprovedDigest: privateReview.Digest}); err != nil || !created {
		t.Fatalf("persist private proof: created=%v err=%v", created, err)
	}

	external := preview
	external.Authority = AuthorityExternalPrimary
	external.Digest, err = previewDigest(external)
	if err != nil {
		t.Fatal(err)
	}
	externalReview, err := ReviewOutbound(external, PrivacyReviewInput{SyncPosture: SyncPostureBound, ProjectPolicy: privacy.ProjectPolicy{Classification: privacy.ClassificationInternal}, ProviderPosture: privacy.StatusLocal, SourceVisibility: collabsync.VisibilityProject, DestinationVisibility: collabsync.VisibilityProject})
	if err != nil || externalReview.Allowed {
		t.Fatalf("external-primary review=%#v err=%v", externalReview, err)
	}
	if _, _, err := runtime.SaveOutboundReview(SaveReviewRequest{SchemaVersion: SurfaceSchemaVersion, Preview: external, Review: externalReview, ApprovedDigest: externalReview.Digest}); err == nil || !strings.Contains(err.Error(), "denied") {
		t.Fatalf("external-primary proof persisted: %v", err)
	}
	state, _, err := runtime.Operations.Load()
	if err != nil || len(state.CapabilityReviews) != 1 || state.CapabilityBindings[0].Profile != preview.Connection.Profile || state.CapabilityBindings[0].Account != preview.Connection.Account {
		t.Fatalf("authority refusal/profile persistence state=%#v err=%v", state, err)
	}
}

func TestRuntimeRefusesCredentialFromAnotherProfile(t *testing.T) {
	store := collabsync.NewOperationsStore(filepath.Join(t.TempDir(), "operations.json"), runtimeClock{now: time.Now().UTC()})
	runtime := NewRuntime(store)
	binding, caps := testBinding(), testCapabilities()
	_, err := runtime.SaveBinding(BindingSetup{Binding: binding, Capabilities: caps, Credential: collabsync.CredentialReference{Profile: "other", Reference: "PLANNING_TEST_KEY"}, SyncPosture: SyncPostureBound})
	if err == nil || !strings.Contains(err.Error(), "Profile") {
		t.Fatalf("cross-Profile credential accepted: %v", err)
	}
	state, report, loadErr := store.Load()
	if loadErr != nil || !report.Missing || len(state.CapabilityBindings) != 0 {
		t.Fatalf("cross-Profile refusal wrote state: %#v %#v %v", state, report, loadErr)
	}
}
