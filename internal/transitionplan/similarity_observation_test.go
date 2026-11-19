package transitionplan

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/contextmanifest"
)

func transitionSimilarityRecordedFixture() *contextmanifest.MatrixSimilarityObservation {
	return &contextmanifest.MatrixSimilarityObservation{
		SchemaVersion: 1, Scope: "graph_build", State: "recorded",
		AlgorithmRevision: contextmanifest.MatrixSimilarityObservationAlgorithm,
		ConfiguredBackend: "embedding_cosine", AttemptedBackend: "embedding_cosine", EffectiveBackend: "mixed",
		CosinePairs: 1, LexicalPairs: 2, FallbackPairs: 2,
	}
}

func transitionSimilarityReview(plan Plan, preview BridgePreview) BridgeReview {
	return BridgeReview{SchemaVersion: BridgeSchemaVersion, TransitionID: plan.TransitionID,
		PlanRevision: plan.PlanRevision, PreviewRevision: preview.PreviewRevision, SelectedIDs: []string{"candidate:a"}}
}

func transitionSimilarityFixture(t *testing.T, observation *contextmanifest.MatrixSimilarityObservation) (Plan, BridgePreview, []BridgeSource, CurrentBridgeEvidence) {
	t.Helper()
	plan, _, sources, current := bridgeFixture(t)
	plan.Matrix.SimilarityObservation = contextmanifest.CopyMatrixSimilarityObservation(observation)
	plan = finish(plan)
	preview, err := BuildBridgePreview(plan, sources)
	if err != nil {
		t.Fatal(err)
	}
	return plan, preview, sources, current
}

func TestTransitionSimilarityNewPlanNormalizesAndCopiesSource(t *testing.T) {
	req, snapshot := baseRequest(), baseSnapshot()
	source := transitionSimilarityRecordedFixture()
	snapshot.SimilarityObservation = source
	plan, err := Resolve(req, snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Matrix.SimilarityObservation == nil || plan.Matrix.SimilarityObservation == source || *plan.Matrix.SimilarityObservation != *source {
		t.Fatalf("new plan did not independently preserve source: %+v", plan.Matrix)
	}
	source.CosinePairs = 99
	if plan.Matrix.SimilarityObservation.CosinePairs != 1 {
		t.Fatal("source mutation changed the already-created plan")
	}
	if finish(plan).PlanRevision != plan.PlanRevision {
		t.Fatal("source mutation changed plan integrity")
	}
}

func TestTransitionSimilarityMalformedSourceIsMetadataOnly(t *testing.T) {
	req, snapshot := baseRequest(), baseSnapshot()
	healthy, err := Resolve(req, snapshot)
	if err != nil {
		t.Fatal(err)
	}
	invalid := transitionSimilarityRecordedFixture()
	invalid.AlgorithmRevision = "PRIVATE_ALGORITHM_CANARY"
	invalid.EffectiveBackend = "PRIVATE_BACKEND_CANARY"
	snapshot.SimilarityObservation = invalid
	plan, err := Resolve(req, snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Status != healthy.Status || plan.Policy != healthy.Policy || !reflect.DeepEqual(plan.Decision, healthy.Decision) || !reflect.DeepEqual(plan.Errors, healthy.Errors) || !reflect.DeepEqual(plan.Warnings, healthy.Warnings) {
		t.Fatalf("malformed observation altered transition outcome: plan=%+v healthy=%+v", plan, healthy)
	}
	observation := plan.Matrix.SimilarityObservation
	if observation == nil || observation.State != "invalid_recorded" || observation.EffectiveBackend != "unknown" || observation.AlgorithmRevision != "unknown" || observation.CosinePairs != 0 || observation.LexicalPairs != 0 {
		t.Fatalf("malformed observation not closed: %+v", observation)
	}
	b, err := json.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(b, []byte("PRIVATE_")) {
		t.Fatalf("raw observation leaked: %s", b)
	}
}

func TestTransitionSimilarityNilLegacyJSONAndReviewRemainCompatible(t *testing.T) {
	plan, preview, sources, current := bridgeFixture(t)
	if plan.Matrix.SimilarityObservation != nil || preview.SimilarityObservation != nil {
		t.Fatal("missing legacy metadata was populated")
	}
	planBytes, err := json.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	previewBytes, err := json.Marshal(preview)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(planBytes, []byte("similarity_observation")) || bytes.Contains(previewBytes, []byte("similarity_observation")) {
		t.Fatal("nil metadata changed legacy wire shape")
	}
	var decodedPlan Plan
	var decodedPreview BridgePreview
	if err := json.Unmarshal(planBytes, &decodedPlan); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(previewBytes, &decodedPreview); err != nil {
		t.Fatal(err)
	}
	if finish(decodedPlan).PlanRevision != plan.PlanRevision || previewDigest(decodedPreview) != preview.PreviewRevision {
		t.Fatal("legacy JSON round-trip changed hashes")
	}
	regenerated, err := BuildBridgePreview(decodedPlan, sources)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(regenerated, decodedPreview) {
		t.Fatal("legacy source revalidation changed preview")
	}
	reviewed := RenderReviewedBridge(decodedPlan, decodedPreview, transitionSimilarityReview(decodedPlan, decodedPreview), current)
	if reviewed.Status != "ready" || reviewed.ManifestDraft == nil || reviewed.ManifestDraft.Transition == nil || reviewed.ManifestDraft.Transition.SimilarityObservation != nil {
		t.Fatalf("legacy reviewed bridge changed: %+v", reviewed)
	}
	b, err := json.Marshal(reviewed)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(b, []byte("similarity_observation")) {
		t.Fatal("legacy manifest gained metadata")
	}
}

func TestTransitionSimilarityNilSnapshotRemainsNilInNewPlan(t *testing.T) {
	plan, err := Resolve(baseRequest(), baseSnapshot())
	if err != nil {
		t.Fatal(err)
	}
	if plan.Matrix.SimilarityObservation != nil {
		t.Fatal("new plan invented provenance for an omitted snapshot field")
	}
	b, err := json.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(b, []byte("similarity_observation")) {
		t.Fatal("new plan serialized omitted snapshot metadata")
	}
}

func TestTransitionSimilarityPreviewAndManifestCopyWithoutChangingPayload(t *testing.T) {
	legacyPlan, legacyPreview, _, legacyCurrent := bridgeFixture(t)
	legacyReviewed := RenderReviewedBridge(legacyPlan, legacyPreview, transitionSimilarityReview(legacyPlan, legacyPreview), legacyCurrent)
	if legacyReviewed.Status != "ready" {
		t.Fatalf("invalid healthy fixture: %+v", legacyReviewed)
	}
	source := transitionSimilarityRecordedFixture()
	plan, preview, _, current := transitionSimilarityFixture(t, source)
	if preview.SimilarityObservation == nil || preview.SimilarityObservation == plan.Matrix.SimilarityObservation || *preview.SimilarityObservation != *source {
		t.Fatalf("preview copy mismatch: %+v", preview.SimilarityObservation)
	}
	reviewed := RenderReviewedBridge(plan, preview, transitionSimilarityReview(plan, preview), current)
	if reviewed.Status != "ready" || reviewed.ManifestDraft == nil || reviewed.ManifestDraft.Transition == nil {
		t.Fatalf("review failed: %+v", reviewed)
	}
	observation := reviewed.ManifestDraft.Transition.SimilarityObservation
	if observation == nil || observation == plan.Matrix.SimilarityObservation || observation == preview.SimilarityObservation || *observation != *source {
		t.Fatalf("manifest copy mismatch: %+v", observation)
	}
	if reviewed.Payload != legacyReviewed.Payload || reviewed.PayloadRevision != legacyReviewed.PayloadRevision || reviewed.PayloadBytes != legacyReviewed.PayloadBytes || reviewed.TokenEstimate != legacyReviewed.TokenEstimate {
		t.Fatal("graph observation changed selected bridge payload or budget")
	}
	if plan.Matrix.ScorerKind != legacyPlan.Matrix.ScorerKind || plan.Matrix.ScorerVersion != legacyPlan.Matrix.ScorerVersion || preview.ScorerKind != legacyPreview.ScorerKind || preview.ScorerVersion != legacyPreview.ScorerVersion {
		t.Fatal("new metadata reinterpreted existing scorer fields")
	}
	if len(reviewed.ManifestDraft.Entries) != len(legacyReviewed.ManifestDraft.Entries) {
		t.Fatal("new metadata changed considered/selected entry set")
	}
	for i, entry := range reviewed.ManifestDraft.Entries {
		before := legacyReviewed.ManifestDraft.Entries[i]
		if !reflect.DeepEqual(entry, before) {
			t.Fatalf("new graph metadata changed per-candidate retrieval/evidence at %d: %+v != %+v", i, entry, before)
		}
		b, err := json.Marshal(entry)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(b, []byte("similarity_observation")) {
			t.Fatal("graph-wide observation was attached to a candidate")
		}
	}
	plan.Matrix.SimilarityObservation.CosinePairs = 99
	if preview.SimilarityObservation.CosinePairs != 1 || observation.CosinePairs != 1 {
		t.Fatal("plan mutation changed already-created preview/manifest")
	}
	preview.SimilarityObservation.LexicalPairs = 98
	if observation.LexicalPairs != 2 {
		t.Fatal("preview mutation changed already-created manifest")
	}
}

func TestTransitionSimilarityLearnedFieldsStaySeparateFromBaseObservation(t *testing.T) {
	plan, _, sources, current := bridgeFixture(t)
	plan.Matrix.ScorerKind = "learned"
	plan.Matrix.ScorerVersion = "synthetic-link-v1"
	plan.Matrix.SimilarityObservation = transitionSimilarityRecordedFixture()
	plan = finish(plan)
	preview, err := BuildBridgePreview(plan, sources)
	if err != nil {
		t.Fatal(err)
	}
	reviewed := RenderReviewedBridge(plan, preview, transitionSimilarityReview(plan, preview), current)
	if reviewed.Status != "ready" || reviewed.ManifestDraft == nil || reviewed.ManifestDraft.Transition == nil {
		t.Fatalf("review failed: %+v", reviewed)
	}
	transition := reviewed.ManifestDraft.Transition
	if preview.ScorerKind != "learned" || preview.ScorerVersion != "synthetic-link-v1" || transition.ScorerKind != "learned" || transition.ScorerVersion != "synthetic-link-v1" || transition.SimilarityObservation == nil || transition.SimilarityObservation.EffectiveBackend != "mixed" {
		t.Fatalf("learned/base layers conflated: preview=%+v transition=%+v", preview, transition)
	}
	for _, entry := range reviewed.ManifestDraft.Entries {
		if entry.Retrieval == nil || entry.Retrieval.Ranker != "learned:synthetic-link-v1" || entry.Retrieval.RankingTrace != nil {
			t.Fatalf("existing per-candidate retrieval reinterpreted: %+v", entry)
		}
	}
}

func TestTransitionSimilarityPlanTamperIsNotNormalizedBeforeHashCheck(t *testing.T) {
	observation := contextmanifest.NormalizeMatrixSimilarityObservation(&contextmanifest.MatrixSimilarityObservation{})
	plan, _, sources, _ := transitionSimilarityFixture(t, observation)
	// A normalizer would collapse this back to the same invalid_recorded object,
	// hiding the mutation if it were applied before the existing hash check.
	plan.Matrix.SimilarityObservation.ConfiguredBackend = "PRIVATE_PLAN_TAMPER_CANARY"
	if _, err := BuildBridgePreview(plan, sources); err == nil || !strings.Contains(err.Error(), "plan content no longer matches") {
		t.Fatalf("plan tamper admitted or wrong refusal: %v", err)
	}
}

func TestTransitionSimilarityPreviewTamperIsNotNormalizedBeforeHashCheck(t *testing.T) {
	observation := contextmanifest.NormalizeMatrixSimilarityObservation(&contextmanifest.MatrixSimilarityObservation{})
	plan, preview, _, current := transitionSimilarityFixture(t, observation)
	review := transitionSimilarityReview(plan, preview)
	preview.SimilarityObservation.ConfiguredBackend = "PRIVATE_PREVIEW_TAMPER_CANARY"
	got := RenderReviewedBridge(plan, preview, review, current)
	if got.Status != "blocked" || got.Error == nil || got.Error.Code != "bridge_review_stale" || got.Payload != "" || got.ManifestDraft != nil {
		t.Fatalf("preview tamper was normalized away: %+v", got)
	}
}
