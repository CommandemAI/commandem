package matrixlearning

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
	"time"
)

func digestFixture(s string) string { return HashBytes([]byte(s)) }

func validOpportunityFixture() Opportunity {
	transition, plan, preview := digestFixture("transition"), digestFixture("plan"), digestFixture("preview")
	id, _ := ComputeOpportunityID(transition, plan, preview)
	similarity := 0.4
	return Opportunity{SchemaVersion: SchemaVersion, ID: id, Target: TargetOpportunitySelectedDelivered,
		FeatureRevision: ProductFeatureRevision, TransitionHash: transition, PlanHash: plan, PreviewHash: preview,
		SourceAnchorHash: digestFixture("source"), SourceRevisionHash: digestFixture("source-revision"),
		DestinationRouteHash: digestFixture("route"), MatrixRevisionHash: digestFixture("matrix"),
		GraphRevisionHash: digestFixture("graph"), ParticipationHash: digestFixture("participation"),
		PreparedAt: time.Date(2026, 10, 23, 12, 0, 0, 0, time.UTC), PrivacyMode: "standard", Retention: "durable",
		Candidates: []CandidateSnapshot{
			{CandidateHash: digestFixture("current-candidate"), IdentityHash: digestFixture("source"),
				SourceRevisionHash: digestFixture("source-revision"), Rank: 1, CurrentSource: true,
				State: CandidateEligible, Relation: RelationSource,
				Features: PairFeatures{SimilarityBasis: SimilarityUnavailable}, ScoreProvenance: ScoreUnavailable},
			{CandidateHash: digestFixture("neighbor-candidate"), IdentityHash: digestFixture("neighbor"),
				SourceRevisionHash: digestFixture("neighbor-revision"), Rank: 2,
				State: CandidateEligible, Relation: RelationSimilar,
				Features:      PairFeatures{Similarity: &similarity, SimilarityBasis: SimilarityDeterministic},
				RecordedScore: &similarity, ScoreProvenance: ScoreDeterministic},
		}}
}

func TestOpportunityIdentityDoesNotMoveWithFrozenFeatures(t *testing.T) {
	a := validOpportunityFixture()
	b := cloneOpportunity(a)
	changed := true
	b.Candidates[1].Features.SharedFile = &changed
	if a.ID != b.ID {
		t.Fatal("features replaced the pre-outcome opportunity identity")
	}
	ad, err := a.Digest()
	if err != nil {
		t.Fatal(err)
	}
	bd, err := b.Digest()
	if err != nil || ad == bd {
		t.Fatalf("frozen feature change was not bound to prepared digest: err=%v", err)
	}
	ae, err := NewPreparedEvent(a)
	if err != nil {
		t.Fatal(err)
	}
	be, err := NewPreparedEvent(b)
	if err != nil || ae.ID == be.ID || ae.OpportunityID != be.OpportunityID {
		t.Fatalf("prepared event cannot expose same-anchor feature conflict: err=%v", err)
	}
}

func TestPreparedEventCopiesInputsAndBindsMutation(t *testing.T) {
	op := validOpportunityFixture()
	event, err := NewPreparedEvent(op)
	if err != nil {
		t.Fatal(err)
	}
	*op.Candidates[1].Features.Similarity = 0.9
	op.Candidates[0].CandidateHash = digestFixture("replacement")
	if err := event.Validate(); err != nil || *event.Prepared.Candidates[1].Features.Similarity != 0.4 {
		t.Fatalf("caller mutation changed frozen prepared event: %v", err)
	}
	*event.Prepared.Candidates[1].Features.Similarity = 0.6
	if err := event.Validate(); err == nil {
		t.Fatal("changed event payload retained its prior digest")
	}
}

func TestOpportunityRejectsUnsupportedAndMisleadingEvidence(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(*Opportunity)
	}{
		{"raw_identity", func(o *Opportunity) { o.SourceAnchorHash = "private-identity-canary" }},
		{"missing_participation", func(o *Opportunity) { o.ParticipationHash = "" }},
		{"wrong_id", func(o *Opportunity) { o.ID = digestFixture("unrelated") }},
		{"unknown_target", func(o *Opportunity) { o.Target = "relatedness_gold" }},
		{"unknown_feature_contract", func(o *Opportunity) { o.FeatureRevision = "future" }},
		{"incognito", func(o *Opportunity) { o.PrivacyMode = "incognito" }},
		{"strict", func(o *Opportunity) { o.PrivacyMode = "strict" }},
		{"ephemeral", func(o *Opportunity) { o.Retention = "ephemeral" }},
		{"no_cutoff", func(o *Opportunity) { o.PreparedAt = time.Time{} }},
		{"too_many_candidates", func(o *Opportunity) { o.Candidates = make([]CandidateSnapshot, MaxCandidates+1) }},
		{"duplicate_candidate", func(o *Opportunity) { o.Candidates[1].CandidateHash = o.Candidates[0].CandidateHash }},
		{"unknown_state", func(o *Opportunity) { o.Candidates[1].State = "delivered" }},
		{"unknown_exclusion", func(o *Opportunity) {
			o.Candidates[1].State = CandidateExcluded
			o.Candidates[1].Exclusion = "raw-error-canary"
		}},
		{"eligible_exclusion", func(o *Opportunity) { o.Candidates[1].Exclusion = ExclusionPrivacyBlocked }},
		{"missing_source_revision", func(o *Opportunity) { o.Candidates[1].SourceRevisionHash = "" }},
		{"rebound_current_source", func(o *Opportunity) { o.Candidates[0].IdentityHash = digestFixture("other-source") }},
		{"duplicate_current_source", func(o *Opportunity) { o.Candidates[1].CurrentSource = true }},
		{"unknown_similarity_basis", func(o *Opportunity) { o.Candidates[1].Features.SimilarityBasis = SimilarityUnavailable }},
		{"nan_similarity", func(o *Opportunity) { v := math.NaN(); o.Candidates[1].Features.Similarity = &v }},
		{"infinite_score", func(o *Opportunity) { v := math.Inf(1); o.Candidates[1].RecordedScore = &v }},
		{"invalid_time_proximity", func(o *Opportunity) { v := 2.0; o.Candidates[1].Features.TimeProximity = &v }},
		{"unbound_learned_revision", func(o *Opportunity) { o.Candidates[1].ScoreProvenance = ScoreRecordedLearned }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			op := validOpportunityFixture()
			tc.edit(&op)
			if _, err := NewPreparedEvent(op); err == nil {
				t.Fatal("unsupported observation admitted")
			} else if strings.Contains(err.Error(), "canary") {
				t.Fatal("validation echoed private identity/error text")
			}
		})
	}
}

func TestOpportunitySeparatesChosenRelationFromSemanticObservation(t *testing.T) {
	op := validOpportunityFixture()
	c := &op.Candidates[1]
	// The selected relation can be shared-file weight 1 while a separate,
	// actually observed similarity edge supplies semantic value 0.4.
	one := 1.0
	c.Relation, c.RecordedScore = RelationSharedFile, &one
	if err := op.Validate(); err != nil || *c.Features.Similarity != 0.4 {
		t.Fatalf("independent semantic evidence was confused with selected relation: %v", err)
	}
	// A branch-only observation can preserve its ranking weight without
	// claiming a semantic similarity measurement exists.
	c.Relation = RelationBranch
	c.Features.Similarity, c.Features.SimilarityBasis = nil, SimilarityUnavailable
	if err := op.Validate(); err != nil || c.Features.Similarity != nil {
		t.Fatalf("branch weight was promoted to semantic similarity: %v", err)
	}
}

func TestOpportunityPreservesUnknownVersusKnownFalseAndZero(t *testing.T) {
	a := validOpportunityFixture()
	b := cloneOpportunity(a)
	f, zero := false, 0.0
	b.Candidates[0].Features.SharedFile = &f
	b.Candidates[0].Features.TimeProximity = &zero
	ad, _ := a.Digest()
	bd, err := b.Digest()
	if err != nil || ad == bd {
		t.Fatalf("unknown and known zero/false collapsed: %v", err)
	}
	if !a.HasEligibleCandidate(a.Candidates[0].CandidateHash) {
		t.Fatal("legitimate current-source selection was discarded")
	}
	b.Candidates[1].State, b.Candidates[1].Exclusion = CandidateExcluded, ExclusionIdentityUnknown
	b.Candidates[1].SourceRevisionHash = ""
	if err := b.Validate(); err != nil || b.HasEligibleCandidate(b.Candidates[1].CandidateHash) {
		t.Fatalf("excluded unknown source was promoted or lost: %v", err)
	}
}

func TestEventEnvelopeAndStageBindings(t *testing.T) {
	op := validOpportunityFixture()
	preparedDigest, _ := op.Digest()
	review := Review{OpportunityID: op.ID, PreparedDigest: preparedDigest, ReviewHash: digestFixture("review"),
		PayloadHash: digestFixture("payload"), SelectedCandidateIDs: []string{op.Candidates[1].CandidateHash, op.Candidates[0].CandidateHash}}
	re, err := NewReviewEvent(review)
	if err != nil {
		t.Fatal(err)
	}
	review.SelectedCandidateIDs[0] = digestFixture("changed")
	if err := re.Validate(); err != nil {
		t.Fatal("review event aliases caller selection")
	}
	delivery := Delivery{OpportunityID: op.ID, PreparedDigest: preparedDigest, ReviewID: re.ID,
		ManifestHash: digestFixture("manifest"), DestinationRouteHash: op.DestinationRouteHash,
		DestinationHash: digestFixture("fresh-native-destination"), PayloadHash: re.Review.PayloadHash,
		DeliveredCandidateIDs: append([]string(nil), re.Review.SelectedCandidateIDs...), WrittenAt: op.PreparedAt.Add(time.Second)}
	de, err := NewDeliveryEvent(delivery)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range []Event{re, de} {
		body, err := json.Marshal(event)
		var roundtrip Event
		if err != nil || json.Unmarshal(body, &roundtrip) != nil || roundtrip.Validate() != nil {
			t.Fatalf("typed event did not roundtrip: %v", err)
		}
	}
	de.OpportunityID = digestFixture("wrong-opportunity")
	if err := de.Validate(); err == nil {
		t.Fatal("event envelope rebound a valid delivery")
	}
	re.Prepared = &op
	if err := re.Validate(); err == nil {
		t.Fatal("multiple stage payloads admitted")
	}
	clean, err := NewReviewEvent(Review{OpportunityID: op.ID, PreparedDigest: preparedDigest,
		ReviewHash: digestFixture("clean-review"), StartClean: true})
	if err != nil || len(clean.Review.SelectedCandidateIDs) != 0 {
		t.Fatalf("Start clean fabricated a selection: %v", err)
	}
	clean.Review.SelectedCandidateIDs = []string{op.Candidates[0].CandidateHash}
	if _, err := NewReviewEvent(*clean.Review); err == nil {
		t.Fatal("Start clean with selected context admitted")
	}
}
