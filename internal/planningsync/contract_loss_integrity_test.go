package planningsync

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/privacy"
)

func TestPlanningLossIntegrityProjectControlsRemainAccepted(t *testing.T) {
	for _, advisory := range []bool{false, true} {
		name := "loss_free"
		if advisory {
			name = "advisory"
		}
		t.Run(name, func(t *testing.T) {
			preview, _, _ := planningLossIntegrityProject(t, advisory, false)
			repeated, _, _ := planningLossIntegrityProject(t, advisory, false)
			if !reflect.DeepEqual(preview, repeated) || preview.Blocked {
				t.Fatal("nonblocking Project preview was unstable or blocked")
			}
			if advisory {
				if len(preview.Losses) != 1 || preview.Losses[0].Field != FieldEstimate || preview.Losses[0].Severity != LossAdvisory {
					t.Fatal("advisory control did not deliver the populated unsupported estimate")
				}
			} else if len(preview.Losses) != 0 {
				t.Fatal("loss-free control unexpectedly lost a field")
			}
			draft, err := PrepareApply(preview, preview.Digest)
			if err != nil || draft.Status != OperationPrepared || draft.PreviewDigest != preview.Digest || draft.Source == nil || *draft.Source != preview.Source {
				t.Fatalf("nonblocking Project preflight failed: %v", err)
			}
			review := planningLossIntegrityReview(t, preview)
			if err := ValidateReviewedEnvelope(ReviewedEnvelope{SchemaVersion: SurfaceSchemaVersion, Preview: preview, Review: review}, preview.Digest, review.Digest); err != nil {
				t.Fatalf("nonblocking reviewed envelope failed: %v", err)
			}
		})
	}
}

func TestPlanningLossIntegrityRejectsResealedBlockingLossAcrossConsumers(t *testing.T) {
	blocked, _, _ := planningLossIntegrityProject(t, true, true)
	if !blocked.Blocked || len(blocked.Losses) != 1 || blocked.Losses[0].Field != FieldEstimate || blocked.Losses[0].Severity != LossBlocking {
		t.Fatal("production projection did not deliver the required Project estimate loss")
	}
	treatment := blocked
	treatment.Blocked = false
	treatment.Digest = planningLossIntegrityPreviewDigest(t, treatment)
	if treatment.Digest == blocked.Digest || !reflect.DeepEqual(treatment.Losses, blocked.Losses) {
		t.Fatal("treatment did not preserve actual losses while resealing the changed summary")
	}
	advisory, _, _ := planningLossIntegrityProject(t, true, false)
	review := planningLossIntegrityReview(t, advisory)
	review.PreviewDigest = treatment.Digest
	review.Digest = planningLossIntegrityReviewDigest(t, review)
	if err := VerifyOutboundApproval(review, review.Digest); err != nil {
		t.Fatalf("treatment review did not have a valid independent self-digest: %v", err)
	}
	if err := reviewMatchesPreview(review, treatment); err != nil {
		t.Fatalf("treatment envelope did not match before the integrity boundary: %v", err)
	}
	envelope := ReviewedEnvelope{SchemaVersion: SurfaceSchemaVersion, Preview: treatment, Review: review}
	checks := []struct {
		name string
		run  func() error
	}{
		{"integrity", func() error { return ValidatePreviewIntegrity(treatment) }},
		{"approval", func() error { return VerifyApprovalDigest(treatment, treatment.Digest) }},
		{"prepare_apply", func() error { _, err := PrepareApply(treatment, treatment.Digest); return err }},
		{"outbound_review", func() error { _, err := ReviewOutbound(treatment, planningLossIntegrityPolicy()); return err }},
		{"reviewed_envelope", func() error { return ValidateReviewedEnvelope(envelope, treatment.Digest, review.Digest) }},
	}
	for _, check := range checks {
		t.Run(check.name, func(t *testing.T) {
			planningLossIntegrityAssertBlocked(t, check.run())
		})
	}
}

func TestPlanningLossIntegrityRejectsBlockingLossAfterAnAdvisoryLoss(t *testing.T) {
	blocked, _, _ := planningLossIntegrityProject(t, true, true, true)
	if !blocked.Blocked || len(blocked.Losses) != 2 || blocked.Losses[0].Severity != LossAdvisory || blocked.Losses[1].Field != FieldEstimate || blocked.Losses[1].Severity != LossBlocking {
		t.Fatal("production Project projection did not deliver an advisory loss before the blocker")
	}
	treatment := blocked
	treatment.Blocked = false
	treatment.Digest = planningLossIntegrityPreviewDigest(t, treatment)
	planningLossIntegrityAssertBlocked(t, ValidatePreviewIntegrity(treatment))
	_, err := PrepareApply(treatment, treatment.Digest)
	planningLossIntegrityAssertBlocked(t, err)
}

func TestPlanningLossIntegrityRejectsResealedBlockingLossBeforeSavingReview(t *testing.T) {
	blocked, binding, caps := planningLossIntegrityProject(t, true, true)
	advisory, _, _ := planningLossIntegrityProject(t, true, false)
	path := filepath.Join(t.TempDir(), "operations.json")
	runtime := NewRuntime(collabsync.NewOperationsStore(path, runtimeClock{now: time.Date(2026, 10, 6, 12, 0, 0, 0, time.UTC)}))
	if _, err := runtime.SaveBinding(BindingSetup{Binding: binding, Capabilities: caps, Credential: collabsync.CredentialReference{Profile: binding.Connection.Profile, Reference: "LOSS_INTEGRITY_FIXTURE_KEY"}, SyncPosture: SyncPostureBound}); err != nil {
		t.Fatal(err)
	}
	review := planningLossIntegrityReview(t, advisory)
	if _, created, err := runtime.SaveOutboundReview(SaveReviewRequest{SchemaVersion: SurfaceSchemaVersion, Preview: advisory, Review: review, ApprovedDigest: review.Digest}); err != nil || !created {
		t.Fatalf("valid advisory saved-review control failed: created=%t err=%v", created, err)
	}
	canary := filepath.Join(filepath.Dir(path), "unrelated.txt")
	if err := os.WriteFile(canary, []byte("unrelated private state canary"), 0o600); err != nil {
		t.Fatal(err)
	}
	before := planningLossIntegrityTree(t, filepath.Dir(path))
	treatment := blocked
	treatment.Blocked = false
	treatment.Digest = planningLossIntegrityPreviewDigest(t, treatment)
	review.PreviewDigest = treatment.Digest
	review.Digest = planningLossIntegrityReviewDigest(t, review)
	if err := VerifyOutboundApproval(review, review.Digest); err != nil {
		t.Fatalf("saved-review treatment lacked a valid matching approval: %v", err)
	}
	if err := reviewMatchesPreview(review, treatment); err != nil {
		t.Fatalf("saved-review treatment had an unrelated envelope mismatch: %v", err)
	}
	saved, created, err := runtime.SaveOutboundReview(SaveReviewRequest{SchemaVersion: SurfaceSchemaVersion, Preview: treatment, Review: review, ApprovedDigest: review.Digest})
	planningLossIntegrityAssertBlocked(t, err)
	if created || saved.ID != "" {
		t.Error("resealed blocking loss created a durable review")
	}
	if !reflect.DeepEqual(before, planningLossIntegrityTree(t, filepath.Dir(path))) {
		t.Error("refused blocking loss changed operations/canary bytes, modes, mtimes or directory entries")
	}
}

func TestPlanningLossIntegrityPreservesExistingRefusalControls(t *testing.T) {
	blocked, _, _ := planningLossIntegrityProject(t, true, true)
	planningLossIntegrityAssertBlocked(t, ValidatePreviewIntegrity(blocked))
	advisory, _, _ := planningLossIntegrityProject(t, true, false)
	stale := advisory
	stale.Writes = append([]FieldWrite(nil), advisory.Writes...)
	stale.Writes[0].Value = "changed after digest"
	if err := ValidatePreviewIntegrity(stale); err == nil || !strings.Contains(err.Error(), "changed after") {
		t.Errorf("stale self-digest was accepted or refused for a different invariant: %v", err)
	}
	healthy, _, _ := planningLossIntegrityProject(t, false, false)
	if err := VerifyApprovalDigest(advisory, healthy.Digest); err == nil || !strings.Contains(err.Error(), "does not match") {
		t.Errorf("different valid approval was accepted or refused for a different invariant: %v", err)
	}
}

func planningLossIntegrityProject(t *testing.T, populated, required bool, mixed ...bool) (Preview, Binding, Capabilities) {
	t.Helper()
	source := PlanningObject{Ref: ObjectRef{Project: "LossIntegrityDemo", Kind: KindProject, ID: "p-1234abcd"}, Revision: "local:loss-integrity:1", Fields: map[Field]string{FieldTitle: "Project projection control"}}
	if populated {
		source.Fields[FieldEstimate] = "XL"
	}
	if len(mixed) != 0 && mixed[0] {
		source.Fields[FieldDescription] = "Visible advisory description"
	}
	binding := Binding{ID: "project-loss-binding", Connection: ConnectionRef{Provider: "fixture", Account: "fixture-account", Profile: "fixture-profile"}, LocalProject: source.Ref.Project, RemoteContainer: "fixture-projects", Direction: DirectionExport, Authority: AuthorityLocalPrimary,
		Mapping: MappingProfile{Version: "loss-integrity-v1", Kinds: map[ObjectKind]KindMapping{KindProject: {RemoteKind: "project", ProjectionMode: ProjectionObject, Fields: map[Field]string{FieldTitle: "title"}}}, RequiredFields: map[ObjectKind][]Field{}}}
	if required {
		binding.Mapping.RequiredFields[KindProject] = []Field{FieldEstimate}
	}
	caps := Capabilities{Provider: "fixture", EvidenceRevision: "offline-loss-integrity-fixture", Kinds: map[ObjectKind]KindCapability{KindProject: {RemoteKinds: []string{"project"}, ProjectionModes: []ProjectionMode{ProjectionObject}, Operations: []Operation{OperationUpdate}, WritableFields: []string{"title"}, PrivateResources: collabsync.Capability{Support: collabsync.SupportSupported}}}}
	preview, err := PreviewProjection(source, binding, caps, OperationUpdate)
	if err != nil {
		t.Fatal(err)
	}
	return preview, binding, caps
}

func planningLossIntegrityPolicy() PrivacyReviewInput {
	return PrivacyReviewInput{SyncPosture: SyncPostureBound, ProjectPolicy: privacy.ProjectPolicy{Classification: privacy.ClassificationInternal}, ProviderPosture: privacy.StatusLocal, SourceVisibility: collabsync.VisibilityProject, DestinationVisibility: collabsync.VisibilityProject}
}

func planningLossIntegrityReview(t *testing.T, preview Preview) OutboundReview {
	t.Helper()
	review, err := ReviewOutbound(preview, planningLossIntegrityPolicy())
	if err != nil || !review.Allowed {
		t.Fatalf("healthy outbound-review control failed: allowed=%t err=%v", review.Allowed, err)
	}
	return review
}

// The wire format intentionally permits a caller to compute a self-digest.
// These independent standard-library hashes do not invoke production validators.
func planningLossIntegrityPreviewDigest(t *testing.T, preview Preview) string {
	t.Helper()
	preview.Digest = ""
	return planningLossIntegrityJSONDigest(t, preview)
}

func planningLossIntegrityReviewDigest(t *testing.T, review OutboundReview) string {
	t.Helper()
	review.Digest = ""
	return planningLossIntegrityJSONDigest(t, review)
}

func planningLossIntegrityJSONDigest(t *testing.T, value any) string {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(raw)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func planningLossIntegrityAssertBlocked(t *testing.T, err error) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), "blocked") {
		t.Errorf("blocking loss was accepted or refused for a different invariant: %v", err)
	}
}

type planningLossIntegrityTreeEntry struct {
	Body     string
	Mode     fs.FileMode
	Modified time.Time
}

func planningLossIntegrityTree(t *testing.T, root string) map[string]planningLossIntegrityTreeEntry {
	t.Helper()
	entries := map[string]planningLossIntegrityTreeEntry{}
	if err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		value := planningLossIntegrityTreeEntry{Mode: info.Mode(), Modified: info.ModTime()}
		if !entry.IsDir() {
			raw, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			value.Body = string(raw)
		}
		entries[relative] = value
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return entries
}
