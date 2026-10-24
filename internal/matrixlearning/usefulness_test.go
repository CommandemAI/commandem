package matrixlearning

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func usefulnessFixture(t *testing.T) (UsefulnessStore, UsefulnessInput) {
	t.Helper()
	s, p, v, d := validStoreFixture(t)
	input := UsefulnessInput{Prepared: *p.Prepared, Review: v, Delivery: d, CurrentParticipationHash: digestFixture("current-explicit-participation"), Rating: UsefulnessRating{
		ScopeHash: digestFixture("whole-bridge-scope"), TransitionHash: p.Prepared.TransitionHash, PlanHash: p.Prepared.PlanHash, PreviewHash: p.Prepared.PreviewHash, MatrixRevisionHash: p.Prepared.MatrixRevisionHash,
		ManifestHash: d.Delivery.ManifestHash, PayloadHash: d.Delivery.PayloadHash, DestinationHash: d.Delivery.DestinationHash, Outcome: UsefulnessUseful, RatedAt: d.Delivery.WrittenAt.Add(time.Second)}}
	return UsefulnessStore{Root: s.Root + "-usefulness"}, input
}
func usefulnessRequireRecord(t *testing.T, in UsefulnessInput) UsefulnessRecord {
	t.Helper()
	r, err := NewUsefulnessRecord(in)
	if err != nil {
		t.Fatal("literal usefulness fixture admission failed")
	}
	return r
}

func TestUsefulnessRecordBindsExplicitOutcomeAndPolicyWithoutMutation(t *testing.T) {
	_, in := usefulnessFixture(t)
	before, _ := json.Marshal(in)
	original := usefulnessRequireRecord(t, in)
	after, _ := json.Marshal(in)
	if string(before) != string(after) {
		t.Fatal("constructor changed input")
	}
	if original.Validate() != nil || !ValidDigest(original.ID) || !ValidDigest(original.Rating.RatingHash) {
		t.Fatal("healthy record did not validate")
	}
	outcomes := map[string]bool{}
	for _, outcome := range []UsefulnessOutcome{UsefulnessUseful, UsefulnessDistracting, UsefulnessStale} {
		changed := in
		changed.Rating.Outcome = outcome
		r := usefulnessRequireRecord(t, changed)
		outcomes[r.ID] = true
		if r.Rating.Outcome != outcome {
			t.Error("explicit outcome collapsed")
		}
	}
	if len(outcomes) != 3 {
		t.Error("outcome did not bind identity")
	}
	changed := in
	changed.Rating.RatedAt = changed.Rating.RatedAt.Add(time.Second)
	timeRecord := usefulnessRequireRecord(t, changed)
	if timeRecord.ID == original.ID || timeRecord.Rating.RatingHash == original.Rating.RatingHash {
		t.Error("rating version omitted time")
	}
	changed = in
	changed.CurrentParticipationHash = digestFixture("current-allowed-new-policy")
	policyRecord := usefulnessRequireRecord(t, changed)
	if policyRecord.ID == original.ID || policyRecord.Rating.RatingHash != original.Rating.RatingHash {
		t.Error("policy/explicit-rating identities conflated")
	}
	// Observed wall-clock rollback is retained rather than inventing causality.
	changed = in
	changed.Rating.RatedAt = changed.Prepared.PreparedAt.Add(-time.Hour)
	if _, err := NewUsefulnessRecord(changed); err != nil {
		t.Error("wall-clock rollback added an unauthorized refusal")
	}
	// Constructor owns its nested immutable evidence rather than aliasing caller.
	in.Prepared.Candidates[0].CandidateHash = digestFixture("later-caller-mutation")
	in.Review.Review.SelectedCandidateIDs[0] = digestFixture("later-review-mutation")
	if original.Validate() != nil {
		t.Error("record aliased mutable caller state")
	}
}

func TestUsefulnessRecordRefusesMismatchedClosedEvidence(t *testing.T) {
	_, valid := usefulnessFixture(t)
	cases := []struct {
		name   string
		change func(*UsefulnessInput)
	}{
		{"current_policy", func(x *UsefulnessInput) { x.CurrentParticipationHash = "" }},
		{"outcome", func(x *UsefulnessInput) { x.Rating.Outcome = "related" }},
		{"rating_time", func(x *UsefulnessInput) { x.Rating.RatedAt = time.Time{} }},
		{"scope", func(x *UsefulnessInput) { x.Rating.ScopeHash = "" }},
		{"transition", func(x *UsefulnessInput) { x.Rating.TransitionHash = digestFixture("wrong") }},
		{"plan", func(x *UsefulnessInput) { x.Rating.PlanHash = digestFixture("wrong") }},
		{"preview", func(x *UsefulnessInput) { x.Rating.PreviewHash = digestFixture("wrong") }},
		{"matrix", func(x *UsefulnessInput) { x.Rating.MatrixRevisionHash = digestFixture("wrong") }},
		{"manifest", func(x *UsefulnessInput) { x.Rating.ManifestHash = digestFixture("wrong") }},
		{"payload", func(x *UsefulnessInput) { x.Rating.PayloadHash = digestFixture("wrong") }},
		{"destination", func(x *UsefulnessInput) { x.Rating.DestinationHash = digestFixture("wrong") }},
		{"rating_hash", func(x *UsefulnessInput) { x.Rating.RatingHash = digestFixture("wrong") }},
		{"nonfinite_features", func(x *UsefulnessInput) { bad := math.NaN(); x.Prepared.Candidates[0].Features.Similarity = &bad }},
		{"capture_target", func(x *UsefulnessInput) { x.Prepared.Target = "other" }},
		{"capture_privacy", func(x *UsefulnessInput) { x.Prepared.PrivacyMode = "private" }},
		{"capture_retention", func(x *UsefulnessInput) { x.Prepared.Retention = "ephemeral" }},
		{"review_id", func(x *UsefulnessInput) {
			x.Delivery.Delivery.ReviewID = digestFixture("wrong")
			x.Delivery.ID, _ = x.Delivery.Digest()
		}},
		{"prepared_digest", func(x *UsefulnessInput) {
			x.Delivery.Delivery.PreparedDigest = digestFixture("wrong")
			x.Delivery.ID, _ = x.Delivery.Digest()
		}},
		{"payload_link", func(x *UsefulnessInput) {
			x.Delivery.Delivery.PayloadHash = digestFixture("wrong")
			x.Delivery.ID, _ = x.Delivery.Digest()
		}},
		{"route_link", func(x *UsefulnessInput) {
			x.Delivery.Delivery.DestinationRouteHash = digestFixture("wrong")
			x.Delivery.ID, _ = x.Delivery.Digest()
		}},
		{"selection", func(x *UsefulnessInput) {
			x.Delivery.Delivery.DeliveredCandidateIDs = []string{digestFixture("unselected")}
			x.Delivery.ID, _ = x.Delivery.Digest()
		}},
		{"start_clean", func(x *UsefulnessInput) {
			x.Review.Review.StartClean = true
			x.Review.Review.SelectedCandidateIDs = nil
			x.Review.Review.PayloadHash = ""
			x.Review.ID, _ = x.Review.Digest()
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Each case owns a deep copy and begins with a validated healthy fixture.
			healthy := usefulnessRequireRecord(t, valid)
			var in UsefulnessInput
			b, _ := json.Marshal(UsefulnessInput{Prepared: healthy.Prepared, Review: healthy.Review, Delivery: healthy.Delivery, Rating: valid.Rating, CurrentParticipationHash: valid.CurrentParticipationHash})
			if json.Unmarshal(b, &in) != nil {
				t.Fatal("literal copy invalid")
			}
			tc.change(&in)
			if _, err := NewUsefulnessRecord(in); err == nil {
				t.Error("mismatched evidence admitted")
			}
		})
	}
	original := usefulnessRequireRecord(t, valid)
	for _, change := range []func(*UsefulnessRecord){func(r *UsefulnessRecord) { r.Target = "other" }, func(r *UsefulnessRecord) { r.SchemaVersion++ }, func(r *UsefulnessRecord) { r.ID = digestFixture("wrong") }} {
		r := original
		change(&r)
		if r.Validate() == nil {
			t.Error("closed record identity/schema admitted")
		}
	}
}

func TestUsefulnessRecordPreservesNullableFrozenFeatures(t *testing.T) {
	_, in := usefulnessFixture(t)
	in.Prepared.Candidates[0].Features.Similarity = nil
	in.Prepared.Candidates[0].Features.SimilarityBasis = SimilarityUnavailable
	// Rebind actual fixture events after a deliberate pre-outcome feature change.
	digest, err := in.Prepared.Digest()
	if err != nil {
		t.Fatal("nullable prepared fixture invalid")
	}
	in.Review.Review.PreparedDigest = digest
	in.Review.ID, _ = in.Review.Digest()
	in.Delivery.Delivery.PreparedDigest = digest
	in.Delivery.Delivery.ReviewID = in.Review.ID
	in.Delivery.ID, _ = in.Delivery.Digest()
	r := usefulnessRequireRecord(t, in)
	encoded, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	var got UsefulnessRecord
	if json.Unmarshal(encoded, &got) != nil || got.Validate() != nil {
		t.Fatal("nullable round trip invalid")
	}
	if got.Prepared.Candidates[0].Features.Similarity != nil || !reflect.DeepEqual(r, got) {
		t.Error("unknown frozen feature changed")
	}
	known := in
	known.Prepared = cloneOpportunity(in.Prepared)
	zero := 0.0
	known.Prepared.Candidates[0].Features.Similarity = &zero
	known.Prepared.Candidates[0].Features.SimilarityBasis = SimilarityDeterministic
	changed, _ := known.Prepared.Digest()
	if changed == digest {
		t.Error("observer missed unknown/known-zero discriminator")
	}
}

func TestCaptureInspectSnapshotSharesReadOnlyQualifiedScan(t *testing.T) {
	s, p, v, d := validStoreFixture(t)
	for _, e := range []Event{p, v, d} {
		if s.Put(context.Background(), e) != nil {
			t.Fatal("capture fixture write failed")
		}
	}
	before := inspectionSnapshot(t, s.Root)
	observed := s.InspectSnapshot(context.Background())
	plain := s.Inspect(context.Background())
	if !reflect.DeepEqual(observed.Inspection, plain) || len(observed.Events) != 3 || observed.Inspection.LinkIntegrity.State != "evaluated" {
		t.Fatal("snapshot differs from existing coordinated inspector")
	}
	encoded, _ := json.Marshal(observed)
	for _, event := range observed.Events {
		if strings.Contains(string(encoded), event.ID) {
			t.Error("snapshot serialized event identities")
		}
	}
	if !reflect.DeepEqual(before, inspectionSnapshot(t, s.Root)) {
		t.Error("read-only snapshot mutated capture state")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if s.InspectSnapshot(ctx).Events != nil {
		t.Error("canceled snapshot exposed events")
	}
	// Existing unsupported/missing/unlocked states never release a partial view.
	if (Store{Root: s.Root + "-missing"}).InspectSnapshot(context.Background()).Events != nil {
		t.Error("absent snapshot exposed events")
	}
	if s.InspectSnapshot(nil).Events != nil {
		t.Error("nil-context snapshot exposed events")
	}
	if err := os.Remove(filepath.Join(s.Root, ".lock")); err != nil {
		t.Fatal(err)
	}
	before = inspectionSnapshot(t, s.Root)
	unlocked := s.InspectSnapshot(context.Background())
	if unlocked.Events != nil || unlocked.Inspection.SnapshotConsistency != "best_effort" {
		t.Error("uncoordinated snapshot exposed events")
	}
	if !reflect.DeepEqual(before, inspectionSnapshot(t, s.Root)) {
		t.Error("unlocked snapshot created lock/state")
	}
}

func TestCaptureInspectSnapshotIncompleteDoesNotReleasePartialEvents(t *testing.T) {
	s, p, v, d := validStoreFixture(t)
	for _, e := range []Event{p, v, d} {
		if s.Put(context.Background(), e) != nil {
			t.Fatal("capture fixture failed")
		}
	}
	for i := 0; i < MaxStoreRecords; i++ {
		if err := os.WriteFile(filepath.Join(s.Root, fmt.Sprintf(".pending-owned-%d", i)), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	before := inspectionSnapshot(t, s.Root)
	snapshot := s.InspectSnapshot(context.Background())
	if snapshot.Inspection.Complete || snapshot.Events != nil {
		t.Error("incomplete scan released a partial event projection")
	}
	if !reflect.DeepEqual(before, inspectionSnapshot(t, s.Root)) {
		t.Error("incomplete snapshot changed state")
	}
}
