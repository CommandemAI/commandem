package transitionplan

import (
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/contextmanifest"
)

func transitionSimilarityDeliveryFixture(t *testing.T) (Plan, BridgePreview, BridgeReview, CurrentBridgeEvidence, ReviewedBridge, BridgeDeliveryAcceptance) {
	t.Helper()
	plan, preview, _, current := transitionSimilarityFixture(t, transitionSimilarityRecordedFixture())
	review := transitionSimilarityReview(plan, preview)
	reviewed := RenderReviewedBridge(plan, preview, review, current)
	if reviewed.Status != "ready" || reviewed.ManifestDraft == nil || reviewed.ManifestDraft.Transition == nil || reviewed.ManifestDraft.Transition.SimilarityObservation == nil {
		t.Fatalf("invalid observed bridge fixture: %+v", reviewed)
	}
	_, _, _, _, _, acceptance := bridgeDeliveryFixture(t)
	acceptance.RequestText = "Please continue.\n\n" + reviewed.Payload
	return plan, preview, review, current, reviewed, acceptance
}

func TestTransitionSimilaritySealedDeliveryOwnsIndependentObservation(t *testing.T) {
	plan, preview, review, current, reviewed, acceptance := transitionSimilarityDeliveryFixture(t)
	sealed, err := SealBridgeDelivery(plan, preview, review, current, reviewed, acceptance)
	if err != nil {
		t.Fatal(err)
	}
	if sealed.Transition == nil || sealed.Transition.SimilarityObservation == nil || sealed.RunID != acceptance.OwnerID || sealed.SessionID != acceptance.SessionID || sealed.TurnID != acceptance.TurnID || sealed.TurnSeq != acceptance.TurnSequence {
		t.Fatalf("delivery identity/observation missing: %+v", sealed)
	}
	observation := sealed.Transition.SimilarityObservation
	for _, input := range []*contextmanifest.MatrixSimilarityObservation{plan.Matrix.SimilarityObservation, preview.SimilarityObservation, reviewed.ManifestDraft.Transition.SimilarityObservation} {
		if observation == input || *observation != *input {
			t.Fatalf("sealed observation aliases/differs from reviewed inputs: sealed=%+v input=%+v", observation, input)
		}
	}
	delivered := 0
	for _, entry := range sealed.Entries {
		if entry.Precedence == "matrix" && entry.State == "delivered" {
			delivered++
			if entry.Retrieval == nil || entry.Retrieval.Ranker != preview.ScorerKind+":"+preview.ScorerVersion || entry.Retrieval.RankingTrace != nil {
				t.Fatalf("delivery changed existing candidate retrieval: %+v", entry)
			}
		}
	}
	if delivered != 1 {
		t.Fatalf("delivered Matrix entries=%d", delivered)
	}
	observation.CosinePairs = 99
	if plan.Matrix.SimilarityObservation.CosinePairs != 1 || preview.SimilarityObservation.CosinePairs != 1 || reviewed.ManifestDraft.Transition.SimilarityObservation.CosinePairs != 1 {
		t.Fatal("sealed manifest mutation changed its reviewed inputs")
	}
	observation.CosinePairs = 1
	reviewed.ManifestDraft.Transition.SimilarityObservation.LexicalPairs = 98
	if observation.LexicalPairs != 2 || plan.Matrix.SimilarityObservation.LexicalPairs != 2 || preview.SimilarityObservation.LexicalPairs != 2 {
		t.Fatal("reviewed manifest mutation changed the previously sealed output or plan/preview")
	}
}

func TestTransitionSimilarityDeliveryRefusesChangedReviewedObservation(t *testing.T) {
	for _, name := range []string{"removed", "counter", "raw_revision"} {
		t.Run(name, func(t *testing.T) {
			plan, preview, review, current, reviewed, acceptance := transitionSimilarityDeliveryFixture(t)
			originalPayload, originalRevision := reviewed.Payload, reviewed.PayloadRevision
			switch name {
			case "removed":
				reviewed.ManifestDraft.Transition.SimilarityObservation = nil
			case "counter":
				reviewed.ManifestDraft.Transition.SimilarityObservation.CosinePairs = 99
			case "raw_revision":
				reviewed.ManifestDraft.Transition.SimilarityObservation.AlgorithmRevision = "PRIVATE_DELIVERY_OBSERVATION_CANARY"
			}
			if reviewed.Payload != originalPayload || reviewed.PayloadRevision != originalRevision {
				t.Fatal("invalid fixture: metadata-only mutation changed payload")
			}
			sealed, err := SealBridgeDelivery(plan, preview, review, current, reviewed, acceptance)
			if err == nil || !strings.Contains(err.Error(), "reviewed bridge evidence or payload changed before delivery") || sealed.Transition != nil || len(sealed.Entries) != 0 {
				t.Fatalf("changed reviewed observation sealed: manifest=%+v err=%v", sealed, err)
			}
			if strings.Contains(err.Error(), "PRIVATE_") {
				t.Fatalf("raw observation escaped through refusal: %v", err)
			}
		})
	}
}
