package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/bridgefeedback"
	"github.com/CommandemAI/commandem/internal/contextmanifest"
	"github.com/CommandemAI/commandem/internal/filelock"
	"github.com/CommandemAI/commandem/internal/matrixlearning"
	"github.com/CommandemAI/commandem/internal/support"
)

// These are matching-only controls for the new API/adapter. They are not
// unchanged-source REDs. The original actual-chain baseline remains frozen.
func bundleUsefulnessMatchingFeedbackArgs(c bundleUsefulnessBaselineChain) []string {
	return []string{"transition", "feedback", "--json", "--manifest-owner", c.delivery.OwnerID, "--manifest-turn", "1", "--rating", "useful"}
}

// Manual synthetic three-candidate capture is intentionally NOT evidence of
// cross-project discovery. It isolates the new adapter's full-offered-set and
// current-consent admission while executing the real feedback command.
func bundleUsefulnessManualQChain(t *testing.T) bundleUsefulnessBaselineChain {
	t.Helper()
	c := bundleUsefulnessBaselineDeliver(t, true)
	qroot := filepath.Join(os.Getenv("HOME"), "qrepo")
	if err := os.Mkdir(qroot, 0700); err != nil {
		t.Fatal("manual Q root admission failed")
	}
	if err := os.WriteFile(filepath.Join(qroot, "commandem.toml"), []byte("name = \"Q\"\n[matrix]\nparticipate = true\n"), 0600); err != nil {
		t.Fatal("manual Q opt-in admission failed")
	}
	qregistration := fmt.Sprintf("name = \"Q\"\nworking_dir = %q\n", qroot)
	if err := os.WriteFile(filepath.Join(support.InspectionPath("projects"), "Q.toml"), []byte(qregistration), 0600); err != nil {
		t.Fatal("manual Q registration admission failed")
	}
	configs, err := matrixCaptureInspectionInventory(support.InspectionPath("projects"))
	if err != nil {
		t.Fatal("manual P/Q inventory admission failed")
	}
	policy, included, err := matrixLearningParticipation(configs, []string{"P", "Q"})
	if err != nil || !included["P"] || !included["Q"] {
		t.Fatal("manual P/Q explicit participation admission failed")
	}
	raw, err := json.Marshal(c.manifest)
	if err != nil {
		t.Fatal("manual manifest copy failed")
	}
	var m contextmanifest.Manifest
	if json.Unmarshal(raw, &m) != nil {
		t.Fatal("manual manifest copy failed")
	}
	m.RunID, m.SessionID = "manual-q-owner", "manual-q-destination"
	m.Transition.TransitionID = "transition:manual-q-offer"
	m.Transition.PlanRevision = matrixLearningHash("manual-q-plan")
	m.Transition.PreviewRevision = matrixLearningHash("manual-q-preview")
	extra := contextmanifest.IdentityEntry("considered", "session", "candidate:manual-q", matrixLearningHash("manual-q-source"), "Q", "default", "allowed", "matrix", "removed_by_review", 0, nil, nil)
	extra.Provider, extra.NativeSessionID, extra.MatrixNodeID = "codex", "manual-q-source", "manual-q-node"
	m.Entries = append(m.Entries, extra)
	if _, err := contextmanifest.Write(m); err != nil {
		t.Fatal("manual sealed P/Q manifest write failed")
	}
	revision, err := contextmanifest.Revision(m)
	if err != nil {
		t.Fatal("manual sealed manifest revision unavailable")
	}
	op := c.prepared
	op.Candidates = append([]matrixlearning.CandidateSnapshot(nil), op.Candidates...)
	op.TransitionHash = matrixLearningHash(m.Transition.TransitionID)
	op.PlanHash = matrixLearningHash(m.Transition.PlanRevision)
	op.PreviewHash = matrixLearningHash(m.Transition.PreviewRevision)
	op.ID, err = matrixlearning.ComputeOpportunityID(op.TransitionHash, op.PlanHash, op.PreviewHash)
	if err != nil {
		t.Fatal("manual opportunity identity invalid")
	}
	op.ParticipationHash = policy
	op.Candidates = append(op.Candidates, matrixlearning.CandidateSnapshot{CandidateHash: matrixLearningHash(extra.Identity), IdentityHash: matrixLearningHash(struct{ Project, Session string }{"Q", "manual-q-source"}), SourceRevisionHash: matrixLearningHash(extra.Revision), Rank: len(op.Candidates) + 1, State: matrixlearning.CandidateEligible, Relation: matrixlearning.RelationSimilar, Features: matrixlearning.PairFeatures{SimilarityBasis: matrixlearning.SimilarityUnavailable}, ScoreProvenance: matrixlearning.ScoreUnavailable})
	prepared, err := matrixlearning.NewPreparedEvent(op)
	if err != nil {
		t.Fatal("manual prepared contract invalid")
	}
	digest, err := op.Digest()
	if err != nil {
		t.Fatal("manual prepared digest invalid")
	}
	oldReview := feedbackContractReadEvent(t, matrixlearning.EventReviewed)
	reviewValue := *oldReview.Review
	reviewValue.OpportunityID, reviewValue.PreparedDigest, reviewValue.ReviewHash = op.ID, digest, matrixLearningHash("manual-q-review")
	reviewed, err := matrixlearning.NewReviewEvent(reviewValue)
	if err != nil {
		t.Fatal("manual review contract invalid")
	}
	oldDelivery := feedbackContractReadEvent(t, matrixlearning.EventDelivered)
	deliveryValue := *oldDelivery.Delivery
	deliveryValue.OpportunityID, deliveryValue.PreparedDigest, deliveryValue.ReviewID = op.ID, digest, reviewed.ID
	deliveryValue.ManifestHash = matrixLearningHash("manifest:" + strings.TrimPrefix(revision, "sha256:"))
	deliveryValue.DestinationHash = matrixLearningHash(struct{ Provider, Account, Session string }{m.Agent, m.Account, m.SessionID})
	delivered, err := matrixlearning.NewDeliveryEvent(deliveryValue)
	if err != nil {
		t.Fatal("manual delivery contract invalid")
	}
	for _, event := range []matrixlearning.Event{prepared, reviewed, delivered} {
		if err := matrixLearningStore().Put(context.Background(), event); err != nil {
			t.Fatal("manual exact capture chain write failed")
		}
	}
	for _, id := range deliveryValue.DeliveredCandidateIDs {
		if id == matrixLearningHash(extra.Identity) {
			t.Fatal("manual Q opposite must remain unselected")
		}
	}
	c.prepared, c.manifest = op, m
	c.delivery.OwnerID, c.delivery.SessionID, c.delivery.TransitionID = m.RunID, m.SessionID, m.Transition.TransitionID
	c.delivery.ManifestID = "manifest:" + strings.TrimPrefix(revision, "sha256:")
	return c
}

func TestMatrixBundleUsefulnessMatchingAllOfferedProjects(t *testing.T) {
	for _, mode := range []string{"all_opted_in", "unselected_Q_revoked", "omitted_offered_identity"} {
		t.Run(mode, func(t *testing.T) {
			c := bundleUsefulnessManualQChain(t)
			switch mode {
			case "unselected_Q_revoked":
				if err := os.WriteFile(filepath.Join(os.Getenv("HOME"), "qrepo", "commandem.toml"), []byte("name = \"Q\"\n[matrix]\nparticipate = false\n"), 0600); err != nil {
					t.Fatal("manual Q revocation not delivered")
				}
			case "omitted_offered_identity":
				// Re-seal a manifest omitting Q, with a matching delivery digest. The
				// prepared offered set still contains Q; exact full-set admission refuses.
				c.manifest.Entries = c.manifest.Entries[:len(c.manifest.Entries)-1]
				c.manifest.RunID = "manual-q-omitted-owner"
				if _, err := contextmanifest.Write(c.manifest); err != nil {
					t.Fatal("manual omitted manifest write failed")
				}
				revision, err := contextmanifest.Revision(c.manifest)
				if err != nil {
					t.Fatal("manual omitted manifest revision failed")
				}
				snapshot := matrixLearningStore().InspectSnapshot(context.Background())
				var prior *matrixlearning.Delivery
				for _, event := range snapshot.Events {
					if event.Delivery != nil && event.OpportunityID == c.prepared.ID {
						value := *event.Delivery
						prior = &value
					}
				}
				if prior == nil {
					t.Fatal("manual omitted opposite source delivery unavailable")
				}
				// Keep a unique manual opportunity for the omission opposite so an
				// immutable existing delivery is not replaced or ambiguously selected.
				c.manifest.Transition.TransitionID = "transition:manual-q-omitted"
				c.manifest.Transition.PlanRevision = matrixLearningHash("manual-q-omitted-plan")
				c.manifest.Transition.PreviewRevision = matrixLearningHash("manual-q-omitted-preview")
				op := c.prepared
				op.TransitionHash = matrixLearningHash(c.manifest.Transition.TransitionID)
				op.PlanHash = matrixLearningHash(c.manifest.Transition.PlanRevision)
				op.PreviewHash = matrixLearningHash(c.manifest.Transition.PreviewRevision)
				op.ID, err = matrixlearning.ComputeOpportunityID(op.TransitionHash, op.PlanHash, op.PreviewHash)
				if err != nil {
					t.Fatal("manual omitted opportunity invalid")
				}
				prepared, err := matrixlearning.NewPreparedEvent(op)
				if err != nil {
					t.Fatal("manual omitted prepared invalid")
				}
				digest, err := op.Digest()
				if err != nil {
					t.Fatal("manual omitted digest invalid")
				}
				review, err := matrixlearning.NewReviewEvent(matrixlearning.Review{OpportunityID: op.ID, PreparedDigest: digest, ReviewHash: matrixLearningHash("manual-omitted-review"), PayloadHash: prior.PayloadHash, SelectedCandidateIDs: append([]string(nil), prior.DeliveredCandidateIDs...)})
				if err != nil {
					t.Fatal("manual omitted review invalid")
				}
				if _, err := contextmanifest.Write(c.manifest); err != nil {
					t.Fatal("manual omitted re-seal failed")
				}
				revision, err = contextmanifest.Revision(c.manifest)
				if err != nil {
					t.Fatal("manual omitted final revision failed")
				}
				prior.OpportunityID, prior.PreparedDigest, prior.ReviewID = op.ID, digest, review.ID
				prior.ManifestHash = matrixLearningHash("manifest:" + strings.TrimPrefix(revision, "sha256:"))
				delivered, err := matrixlearning.NewDeliveryEvent(*prior)
				if err != nil {
					t.Fatal("manual omitted delivery invalid")
				}
				for _, event := range []matrixlearning.Event{prepared, review, delivered} {
					if err := matrixLearningStore().Put(context.Background(), event); err != nil {
						t.Fatal("manual omitted chain write failed")
					}
				}
				c.delivery.OwnerID, c.delivery.ManifestID = c.manifest.RunID, "manifest:"+strings.TrimPrefix(revision, "sha256:")
			}
			bundleUsefulnessBaselineRate(t, c, "", "--rating", "useful", 0)
			want := 0
			if mode == "all_opted_in" {
				want = 1
			}
			if len(bundleUsefulnessBaselineRecords(t)) != want {
				t.Error("all-offered-project current-consent/set admission differed")
			}
		})
	}
}

func TestMatrixBundleUsefulnessMatchingRegistrationRefusal(t *testing.T) {
	for _, mode := range []string{"malformed", "oversize"} {
		t.Run(mode, func(t *testing.T) {
			c := bundleUsefulnessBaselineDeliver(t, true)
			beforeSnapshot := matrixLearningStore().InspectSnapshot(context.Background())
			if !beforeSnapshot.Inspection.Complete || beforeSnapshot.Inspection.State != "available" || beforeSnapshot.Inspection.SnapshotConsistency != "cooperating_lock" || beforeSnapshot.Inspection.LinkIntegrity.State != "evaluated" {
				t.Fatal("registration opposite did not admit its healthy capture chain")
			}
			beforeRevision, err := contextmanifest.Revision(c.manifest)
			if err != nil {
				t.Fatal("registration opposite healthy manifest invalid")
			}
			configs, err := matrixCaptureInspectionInventory(support.InspectionPath("projects"))
			if err != nil {
				t.Fatal("healthy bounded registration unavailable")
			}
			if _, included, err := matrixLearningParticipation(configs, []string{"P"}); err != nil || !included["P"] {
				t.Fatal("healthy P participation unavailable before corruption")
			}
			body := []byte("name = [invalid")
			if mode == "oversize" {
				body = []byte(strings.Repeat("#", matrixCaptureMaxRegistryFileBytes+1))
			}
			path := filepath.Join(support.InspectionPath("projects"), "P.toml")
			if info, err := os.Lstat(path); err != nil || !info.Mode().IsRegular() {
				t.Fatal("registration opposite path unsafe")
			}
			if err := os.WriteFile(path, body, 0600); err != nil {
				t.Fatal("registration opposite not delivered")
			}
			if _, err := matrixCaptureInspectionInventory(support.InspectionPath("projects")); err == nil {
				t.Fatal("bounded registration refusal opposite not delivered")
			}
			afterSnapshot := matrixLearningStore().InspectSnapshot(context.Background())
			if !afterSnapshot.Inspection.Complete || afterSnapshot.Inspection.State != "available" || afterSnapshot.Inspection.SnapshotConsistency != "cooperating_lock" || afterSnapshot.Inspection.LinkIntegrity.State != "evaluated" || !reflect.DeepEqual(beforeSnapshot.Events, afterSnapshot.Events) {
				t.Fatal("registration corruption changed or invalidated the retained capture chain")
			}
			sealed, _, err := contextmanifest.Read(c.delivery.OwnerID, c.delivery.TurnSequence)
			if err != nil {
				t.Fatal("registration corruption lost sealed manifest")
			}
			sealedRevision, err := contextmanifest.Revision(sealed)
			if err != nil || sealedRevision != beforeRevision {
				t.Fatal("registration corruption changed sealed manifest bytes")
			}
			bundleUsefulnessBaselineRate(t, c, "", "--rating", "useful", 0)
			ratings, count, err := bridgefeedback.Load()
			if err != nil || count != 1 || len(ratings) != 1 || ratings[0].ManifestRevision != beforeRevision || ratings[0].CandidateID != "" || ratings[0].Outcome != bridgefeedback.Useful {
				t.Fatal("registration opposite did not preserve the authoritative whole-bundle rating")
			}
			if len(bundleUsefulnessBaselineRecords(t)) != 0 {
				t.Error("refused bounded registration produced usefulness evidence")
			}
		})
	}
}

func TestMatrixBundleUsefulnessActualFeedbackOutputPrecedesSlowRecorder(t *testing.T) {
	c := bundleUsefulnessBaselineDeliver(t, true)
	matrixLearningDrainForTest(t)
	oldBudget, oldRun := matrixLearningWaitBudget, matrixLearningRunRecord
	matrixLearningWaitBudget = matrixLearningDeliveryBudget
	if matrixLearningWaitBudget != 20*time.Millisecond {
		t.Fatal("responsiveness control must use production20ms budget")
	}
	oldOut := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	release := make(chan struct{})
	finished := make(chan struct{})
	observed := make(chan bool, 1)
	var workers atomic.Int32
	released := false
	t.Cleanup(func() {
		os.Stdout = oldOut
		_ = w.Close()
		_ = r.Close()
		if !released {
			close(release)
		}
		matrixLearningDrainForTest(t)
		matrixLearningWaitBudget, matrixLearningRunRecord = oldBudget, oldRun
	})
	matrixLearningRunRecord = func(ctx context.Context, record func(context.Context)) {
		workers.Add(1)
		defer close(finished)
		var receipt struct {
			Recorded bool `json:"recorded"`
		}
		err := json.NewDecoder(r).Decode(&receipt)
		observed <- err == nil && receipt.Recorded
		<-release
		record(ctx)
	}
	start := time.Now()
	command := newRootCmd()
	command.SetArgs(bundleUsefulnessMatchingFeedbackArgs(c))
	runErr := command.Execute()
	if runErr != nil || time.Since(start) > time.Second {
		t.Error("blocked optional recorder changed/delayed actual feedback result")
	}
	select {
	case ok := <-observed:
		if !ok {
			t.Error("actual feedback stdout was unavailable to the recorder")
		}
	case <-time.After(time.Second):
		t.Fatal("actual feedback recorder was not admitted")
	}
	select {
	case <-finished:
		t.Fatal("slow recorder was not held through caller return")
	default:
	}
	second := newRootCmd()
	second.SetArgs(bundleUsefulnessMatchingFeedbackArgs(c))
	if second.Execute() != nil {
		t.Error("second feedback command changed while recorder busy")
	}
	var secondReceipt struct {
		Recorded bool `json:"recorded"`
	}
	if json.NewDecoder(r).Decode(&secondReceipt) != nil || !secondReceipt.Recorded {
		t.Error("second feedback result unavailable")
	}
	if workers.Load() != 1 {
		t.Error("second feedback command started another recorder")
	}
	if len(bundleUsefulnessBaselineRecords(t)) != 0 {
		t.Error("blocked recorder wrote before release")
	}
	close(release)
	released = true
	select {
	case <-finished:
	case <-time.After(5 * time.Second):
		t.Fatal("owned recorder did not finish after release")
	}
	matrixLearningDrainForTest(t)
	if len(bundleUsefulnessBaselineRecords(t)) != 0 {
		t.Error("canceled recorder continued after release")
	}
}

func TestMatrixBundleUsefulnessActualFeedbackRefusesLockedStores(t *testing.T) {
	for _, which := range []string{"capture", "usefulness"} {
		t.Run(which, func(t *testing.T) {
			c := bundleUsefulnessBaselineDeliver(t, true)
			matrixLearningDrainForTest(t)
			oldBudget := matrixLearningWaitBudget
			matrixLearningWaitBudget = matrixLearningDeliveryBudget
			t.Cleanup(func() { matrixLearningDrainForTest(t); matrixLearningWaitBudget = oldBudget })
			root := matrixLearningStore().Root
			if which == "usefulness" {
				root = matrixUsefulnessStore().Root
				if err := os.Mkdir(root, 0700); err != nil {
					t.Fatal("private usefulness root creation failed")
				}
			}
			lock, err := os.OpenFile(filepath.Join(root, ".lock"), os.O_CREATE|os.O_RDWR, 0600)
			if err != nil {
				t.Fatal(err)
			}
			defer lock.Close()
			locked, err := filelock.TryLock(lock)
			if err != nil || !locked {
				t.Fatal("held-lock opposite not delivered")
			}
			defer filelock.Unlock(lock)
			start := time.Now()
			bundleUsefulnessBaselineRate(t, c, "", "--rating", "useful", 0)
			if time.Since(start) > time.Second {
				t.Error("held metadata store delayed actual feedback")
			}
			matrixLearningDrainForTest(t)
			if len(bundleUsefulnessBaselineRecords(t)) != 0 {
				t.Error("held metadata lock admitted observation")
			}
			if err := filelock.Unlock(lock); err != nil {
				t.Fatal(err)
			}
			matrixLearningDrainForTest(t)
			if len(bundleUsefulnessBaselineRecords(t)) != 0 {
				t.Error("recorder continued after later unlock")
			}
		})
	}
}

func TestMatrixBundleUsefulnessStatusNoWrite(t *testing.T) {
	for _, mode := range []string{"absent", "retained_history", "locked"} {
		t.Run(mode, func(t *testing.T) {
			var f *matrixLearningReadinessFixture
			if mode == "absent" {
				f = newMatrixLearningReadinessFixture(t)
			} else {
				c := bundleUsefulnessBaselineDeliver(t, true)
				bundleUsefulnessBaselineRate(t, c, "", "--rating", "useful", 0)
				bundleUsefulnessBaselineRate(t, c, "", "--rating", "stale", 0)
				if len(bundleUsefulnessBaselineRecords(t)) != 2 {
					t.Fatal("retained-history opposite not delivered")
				}
				f = &matrixLearningReadinessFixture{home: os.Getenv("HOME"), support: filepath.Dir(matrixLearningStore().Root)}
			}
			var lock *os.File
			if mode == "locked" {
				var err error
				lock, err = os.OpenFile(filepath.Join(matrixUsefulnessStore().Root, ".lock"), os.O_RDWR, 0)
				if err != nil {
					t.Fatal(err)
				}
				defer lock.Close()
				locked, err := filelock.TryLock(lock)
				if err != nil || !locked {
					t.Fatal("status held-lock opposite unavailable")
				}
				defer filelock.Unlock(lock)
			}
			forbidden := []string{"PRIVATE_BUNDLE_STATUS_CONTENT_CANARY", "private-bundle-status-canary.txt", "synthetic-destination-owner", "fresh-synthetic-destination"}
			if mode != "absent" {
				for _, raw := range bundleUsefulnessBaselineRecords(t) {
					var record matrixlearning.UsefulnessRecord
					if json.Unmarshal(raw, &record) != nil || record.Validate() != nil {
						t.Fatal("status identity witness record invalid")
					}
					forbidden = append(forbidden, record.ID, record.Prepared.ID, record.Prepared.SourceAnchorHash, record.Prepared.ParticipationHash, record.Review.ID, record.Delivery.ID, record.Rating.ScopeHash, record.Rating.RatingHash, record.CurrentParticipationHash)
					for _, candidate := range record.Prepared.Candidates {
						forbidden = append(forbidden, candidate.CandidateHash, candidate.IdentityHash, candidate.SourceRevisionHash)
					}
				}
				canary, err := os.OpenFile(filepath.Join(matrixUsefulnessStore().Root, "private-bundle-status-canary.txt"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
				if err != nil {
					t.Fatal("private status canary admission failed")
				}
				_, writeErr := canary.WriteString("PRIVATE_BUNDLE_STATUS_CONTENT_CANARY")
				closeErr := canary.Close()
				if writeErr != nil || closeErr != nil {
					t.Fatal("private status canary publication failed")
				}
			}
			before := f.inventory(t)
			code, out := execVerb(t, "sessions", "--learning-status", "--json")
			if code != 0 {
				t.Fatal("existing learning status command failed")
			}
			for _, value := range forbidden {
				if value != "" && strings.Contains(out, value) {
					t.Error("learning status JSON exposed a raw identity/hash/canary")
				}
			}
			var status struct {
				Bundle   matrixlearning.UsefulnessInspection `json:"bundle_usefulness"`
				Pipeline struct {
					State     string `json:"state"`
					Producer  string `json:"capture_connected_label_producer"`
					Target    string `json:"capture_connected_target"`
					Fit       string `json:"capture_connected_candidate_fit"`
					Promotion string `json:"automatic_promotion"`
				} `json:"ordinary_use_pipeline"`
			}
			if json.Unmarshal([]byte(out), &status) != nil {
				t.Fatal("bundle status JSON unavailable")
			}
			if status.Bundle.Target != matrixlearning.TargetBridgeUsefulness || !status.Bundle.ObservationOnly || !status.Bundle.NonexhaustiveHistory || status.Bundle.TrainingDataset || status.Bundle.CurrentRatingState {
				t.Error("status implied latest labels or training readiness")
			}
			switch mode {
			case "absent":
				if status.Bundle.State != "absent" || !status.Bundle.Complete || status.Bundle.Counts != nil {
					t.Error("absent status fabricated retained counts")
				}
			case "locked":
				if status.Bundle.Complete || status.Bundle.Counts != nil {
					t.Error("held-lock status published unqualified counts")
				}
			case "retained_history":
				if status.Bundle.State != "available" || !status.Bundle.Complete || status.Bundle.Counts == nil {
					t.Error("qualified retained counts missing")
				} else {
					c := status.Bundle.Counts
					if c.RetainedObservations != 2 || c.Useful != 1 || c.Stale != 1 || c.DistinctScopes != 1 || c.ReratedScopes != 1 {
						t.Error("retained history/re-rating counts lost declared semantics")
					}
				}
			}
			if status.Pipeline.State != "not_connected" || status.Pipeline.Producer != "implemented_explicit_bundle_usefulness_evidence_only" || status.Pipeline.Target != matrixlearning.TargetBridgeUsefulness || status.Pipeline.Fit != "not_implemented" || status.Pipeline.Promotion != "not_implemented" {
				t.Error("source capability overclaimed fitting/promotion")
			}
			code, human := execVerb(t, "sessions", "--learning-status")
			if code != 0 || !strings.Contains(human, "Bundle usefulness evidence:") || !strings.Contains(human, "not a training dataset") {
				t.Error("human evidence limits not disclosed")
			}
			for _, value := range forbidden {
				if value != "" && strings.Contains(human, value) {
					t.Error("human learning status exposed a raw identity/hash/canary")
				}
			}
			if after := f.inventory(t); !reflect.DeepEqual(before, after) {
				t.Error("read-only status mutated private evidence state")
			}
		})
	}
}

// The real command already calls FromManifest on the exact value. This
// helper-level matching opposite protects that binding if callers evolve;
// it is not an observed owner incident or an unchanged-source baseline.
func TestMatrixBundleUsefulnessMatchingExactManifestBinding(t *testing.T) {
	for _, mode := range []string{"exact", "changed_content_same_route"} {
		t.Run(mode, func(t *testing.T) {
			c := bundleUsefulnessBaselineDeliver(t, true)
			rating, err := bridgefeedback.FromManifest(c.manifest, "", bridgefeedback.Useful, time.Now().UTC())
			if err != nil {
				t.Fatal("exact-manifest feedback admission failed")
			}
			if err := bridgefeedback.Record(rating); err != nil {
				t.Fatal("exact-manifest authoritative private rating failed")
			}
			supplied := c.manifest
			if mode == "changed_content_same_route" {
				supplied.Entries = append([]contextmanifest.Entry(nil), c.manifest.Entries...)
				supplied.Entries[0].Content += " synthetic changed manifest content"
				changed, err := contextmanifest.Revision(supplied)
				if err != nil || changed == rating.ManifestRevision {
					t.Fatal("changed-manifest opposite not delivered")
				}
			}
			matrixUsefulnessAfterFeedback(supplied, rating)
			matrixLearningDrainForTest(t)
			want := 1
			if mode != "exact" {
				want = 0
			}
			if len(bundleUsefulnessBaselineRecords(t)) != want {
				t.Error("canonical manifest/feedback binding changed")
			}
		})
	}
}

// An unrelated registry addition changes the current participation digest but
// does not revoke P's explicit opt-in. This actual-command control prevents
// accidental historical-policy-hash equality from dropping useful evidence.
func TestMatrixBundleUsefulnessMatchingUnrelatedPolicyChange(t *testing.T) {
	c := bundleUsefulnessBaselineDeliver(t, true)
	oldSnapshot := matrixLearningStore().InspectSnapshot(context.Background())
	if !oldSnapshot.Inspection.Complete || oldSnapshot.Inspection.SnapshotConsistency != "cooperating_lock" {
		t.Fatal("unrelated-policy healthy capture admission failed")
	}
	unrelatedRoot := filepath.Join(os.Getenv("HOME"), "unrelated-policy-project")
	if err := os.Mkdir(unrelatedRoot, 0700); err != nil {
		t.Fatal("unrelated private project root unavailable")
	}
	registration := fmt.Sprintf("name = \"UnrelatedPolicy\"\nworking_dir = %q\n", unrelatedRoot)
	path := filepath.Join(support.InspectionPath("projects"), "UnrelatedPolicy.toml")
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		t.Fatal("unrelated private registration unavailable")
	}
	_, writeErr := file.WriteString(registration)
	closeErr := file.Close()
	if writeErr != nil || closeErr != nil {
		t.Fatal("unrelated registration publication failed")
	}
	configs, err := matrixCaptureInspectionInventory(support.InspectionPath("projects"))
	if err != nil {
		t.Fatal("changed bounded inventory unavailable")
	}
	currentHash, included, err := matrixLearningParticipation(configs, []string{"P"})
	if err != nil || !included["P"] || currentHash == c.prepared.ParticipationHash {
		t.Fatal("unrelated change did not deliver a distinct still-admitted current policy")
	}
	bundleUsefulnessBaselineRate(t, c, "", "--rating", "useful", 0)
	records := bundleUsefulnessBaselineRecords(t)
	if len(records) != 1 {
		t.Fatal("current opt-in was lost after an unrelated policy change")
	}
	var record matrixlearning.UsefulnessRecord
	if json.Unmarshal(records[0], &record) != nil || record.Validate() != nil {
		t.Fatal("changed-policy retained record unavailable")
	}
	if record.CurrentParticipationHash != currentHash || !reflect.DeepEqual(record.Prepared, c.prepared) || record.Prepared.ParticipationHash != c.prepared.ParticipationHash {
		t.Error("current policy or frozen historical prepared evidence was misrepresented")
	}
	after := matrixLearningStore().InspectSnapshot(context.Background())
	if !after.Inspection.Complete || !reflect.DeepEqual(oldSnapshot.Events, after.Events) {
		t.Error("unrelated-policy admission rewrote historical captures")
	}
}

// One healthy actual feedback sample must be useful under the production
// caller budget too. Semantic one-second fixtures alone cannot qualify a
// recorder that universally times out. No retry or timing widening here.
func TestMatrixBundleUsefulnessActualFeedbackProductionBudgetHealthy(t *testing.T) {
	if os.Getenv("COMMANDEM_MATRIX_USEFULNESS_BUDGET_SAMPLE") != "1" {
		t.Skip("opt-in one healthy production-budget sample; not a latency or delivery SLA")
	}
	c := bundleUsefulnessBaselineDeliver(t, true)
	matrixLearningDrainForTest(t)
	if len(bundleUsefulnessBaselineRecords(t)) != 0 {
		t.Fatal("healthy production-budget baseline already contained an observation")
	}
	oldBudget := matrixLearningWaitBudget
	matrixLearningWaitBudget = matrixLearningDeliveryBudget
	if matrixLearningWaitBudget != 20*time.Millisecond {
		t.Fatal("healthy sample must use production20ms budget")
	}
	t.Cleanup(func() { matrixLearningDrainForTest(t); matrixLearningWaitBudget = oldBudget })
	bundleUsefulnessBaselineRate(t, c, "", "--rating", "useful", 0)
	records := bundleUsefulnessBaselineRecords(t)
	if len(records) != 1 {
		t.Fatal("healthy actual feedback did not retain evidence under production budget")
	}
	var record matrixlearning.UsefulnessRecord
	if json.Unmarshal(records[0], &record) != nil || record.Validate() != nil || record.Rating.Outcome != matrixlearning.UsefulnessUseful || record.Prepared.ID != c.prepared.ID {
		t.Error("healthy production-budget observation lost its admitted evidence")
	}
	ratings, count, err := bridgefeedback.Load()
	if err != nil || count != 1 || len(ratings) != 1 || ratings[0].Outcome != bridgefeedback.Useful || ratings[0].CandidateID != "" {
		t.Error("healthy production-budget sample changed authoritative feedback")
	}
}
