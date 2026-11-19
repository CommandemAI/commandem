package main

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/matrixlearning"
)

// The old formatter and real old inspector are exercised together. All capture
// records and support state belong to this private fixture; no owner graph,
// provider, transcript or project registration is read.
func captureLinkFormatterFixture(t *testing.T, withLock bool) matrixCaptureStatusReport {
	t.Helper()
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("descriptor-safe capture store requires Darwin/Linux")
	}
	home := t.TempDir()
	state := filepath.Join(home, "support")
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", state)
	t.Setenv("POLARIS_HOME", "")
	if err := os.MkdirAll(state, 0700); err != nil {
		t.Fatal(err)
	}
	h := func(v string) string { return matrixlearning.HashBytes([]byte(v)) }
	op := matrixlearning.Opportunity{SchemaVersion: matrixlearning.SchemaVersion,
		Target: matrixlearning.TargetOpportunitySelectedDelivered, FeatureRevision: matrixlearning.ProductFeatureRevision,
		TransitionHash: h("private-transition"), PlanHash: h("private-plan"), PreviewHash: h("private-preview"),
		SourceAnchorHash: h("private-source"), SourceRevisionHash: h("private-source-revision"), DestinationRouteHash: h("private-route"),
		MatrixRevisionHash: h("private-matrix"), GraphRevisionHash: h("private-graph"), ParticipationHash: h("private-participation"),
		PreparedAt: time.Date(2026, 10, 23, 12, 0, 0, 0, time.UTC), PrivacyMode: "standard", Retention: "durable",
		Candidates: []matrixlearning.CandidateSnapshot{{CandidateHash: h("private-candidate"), IdentityHash: h("private-source"), SourceRevisionHash: h("private-source-revision"), Rank: 1, CurrentSource: true, State: matrixlearning.CandidateEligible, Relation: matrixlearning.RelationSource, Features: matrixlearning.PairFeatures{SimilarityBasis: matrixlearning.SimilarityUnavailable}, ScoreProvenance: matrixlearning.ScoreUnavailable}}}
	prepared, err := matrixlearning.NewPreparedEvent(op)
	if err != nil {
		t.Fatal(err)
	}
	digest, err := prepared.Prepared.Digest()
	if err != nil {
		t.Fatal(err)
	}
	reviewed, err := matrixlearning.NewReviewEvent(matrixlearning.Review{OpportunityID: prepared.OpportunityID, PreparedDigest: digest, ReviewHash: h("private-review"), PayloadHash: h("private-payload"), SelectedCandidateIDs: []string{h("private-candidate")}})
	if err != nil {
		t.Fatal(err)
	}
	delivered, err := matrixlearning.NewDeliveryEvent(matrixlearning.Delivery{OpportunityID: prepared.OpportunityID, PreparedDigest: digest, ReviewID: reviewed.ID, ManifestHash: h("private-manifest"), DestinationRouteHash: op.DestinationRouteHash, DestinationHash: h("private-destination"), PayloadHash: h("private-payload"), DeliveredCandidateIDs: []string{h("private-candidate")}, WrittenAt: op.PreparedAt.Add(time.Second)})
	if err != nil {
		t.Fatal(err)
	}
	store := matrixlearning.Store{Root: filepath.Join(state, "matrix_learning_v1")}
	for _, event := range []matrixlearning.Event{prepared, reviewed, delivered} {
		if err := store.Put(context.Background(), event); err != nil {
			t.Fatal(err)
		}
	}
	if !withLock {
		if err := os.Remove(filepath.Join(store.Root, ".lock")); err != nil {
			t.Fatal(err)
		}
	}
	return matrixCaptureStatusReport{SchemaVersion: 1, Capture: matrixCaptureStatus{CountScope: "capture_store_global", ObservationOnly: true,
		Participation: matrixCaptureParticipation{Scope: "none", State: "not_evaluated", Reason: "no_project_requested", RequiresExplicitProjectOptIn: true},
		Store:         store.Inspect(context.Background())}}
}

func TestCaptureLinkFormatterBaselineExistingEnvelopeOpposite(t *testing.T) {
	report := captureLinkFormatterFixture(t, true)
	var human strings.Builder
	writeMatrixCaptureStatus(&human, report)
	if !strings.Contains(human.String(), "Observed global envelopes: 1 prepared, 1 reviewed, 1 delivered.") || !strings.Contains(human.String(), "Recorder participation: not_evaluated (none; no_project_requested).") {
		t.Fatalf("EXISTING_ENVELOPE_CONTROL: %s", human.String())
	}
}

func TestCaptureLinkFormatterBaselineExposesRelationshipCounts(t *testing.T) {
	report := captureLinkFormatterFixture(t, true)
	var human strings.Builder
	writeMatrixCaptureStatus(&human, report)
	want := "Link integrity: evaluated; reviewed 1 consistent, 0 preparation unavailable, 0 conflicting; delivered 1 consistent, 0 preparation unavailable, 0 review unavailable, 0 conflicting."
	if !strings.Contains(human.String(), want) {
		t.Fatalf("CAPTURE_LINK_DISCLOSURE_MISSING: %s", human.String())
	}
}

func TestCaptureLinkFormatterBaselineUncoordinatedSnapshotIsNotEvaluated(t *testing.T) {
	report := captureLinkFormatterFixture(t, false)
	var human strings.Builder
	writeMatrixCaptureStatus(&human, report)
	if !strings.Contains(human.String(), "Link integrity: not_evaluated (") {
		t.Fatalf("CAPTURE_LINK_UNEVALUATED_MISSING: %s", human.String())
	}
	if strings.Contains(human.String(), "reviewed 0 consistent") || strings.Contains(human.String(), "delivered 0 consistent") {
		t.Fatalf("unevaluated fabricated relationship counts: %s", human.String())
	}
}
