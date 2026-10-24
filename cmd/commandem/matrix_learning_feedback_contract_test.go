package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/bridgefeedback"
	"github.com/CommandemAI/commandem/internal/contextmanifest"
	"github.com/CommandemAI/commandem/internal/matrixlearning"
	core "github.com/CommandemAI/commandem/internal/matrixtraining"
	"github.com/CommandemAI/commandem/internal/matrixtraining/extract"
	"github.com/CommandemAI/commandem/internal/relationshipfeedback"
	"github.com/CommandemAI/commandem/internal/support"
)

// This file instruments existing protocol boundaries. No runtime joiner,
// label producer, fitter or serving change is introduced or implied.
// Both exercised fixtures start without a pair corpus/model. This witness
// proves ABSENCE remains ABSENCE; it does not certify preserving an active model.
func feedbackContractPreserveAbsentModels(t *testing.T) func() {
	t.Helper()
	names := []string{"matrix_feedback.jsonl", "matrix_link_model.json"}
	for _, name := range names {
		if _, err := os.Stat(support.Path(name)); !os.IsNotExist(err) {
			t.Fatal("pair-label/model absence witness admission failed")
		}
	}
	return func() {
		t.Helper()
		for _, name := range names {
			if _, err := os.Stat(support.Path(name)); !os.IsNotExist(err) {
				t.Error("feedback contract created pair-label/model state")
			}
		}
	}
}

func feedbackContractReadEvent(t *testing.T, kind matrixlearning.EventKind) matrixlearning.Event {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(matrixLearningStore().Root, string(kind)+"-*.json"))
	if err != nil || len(paths) != 1 {
		t.Fatal("capture event count admission failed")
	}
	raw, err := os.ReadFile(paths[0])
	if err != nil {
		t.Fatal("capture event unavailable")
	}
	var event matrixlearning.Event
	if json.Unmarshal(raw, &event) != nil || event.Kind != kind || event.Validate() != nil {
		t.Fatal("capture event validation failed")
	}
	return event
}

func feedbackContractRun(t *testing.T, owner, candidate, flag, outcome string) {
	t.Helper()
	args := []string{"transition", "feedback", "--json", "--manifest-owner", owner, "--manifest-turn", "1", flag, outcome}
	if candidate != "" {
		args = append(args, "--candidate", candidate)
	}
	code, output := execVerb(t, args...)
	var receipt struct {
		Recorded bool   `json:"recorded"`
		Training string `json:"relationship_training"`
	}
	if code != 0 || json.Unmarshal([]byte(output), &receipt) != nil || !receipt.Recorded || receipt.Training != "separate" {
		t.Fatal("feedback command fixture admission failed")
	}
}

// Test-only observer: it names the representation conversions explicitly.
// It cannot be used as a production adapter and does not manufacture a label.
func feedbackContractJoin(delivery matrixlearning.Delivery, rating relationshipfeedback.Feedback) bool {
	if rating.CandidateID == "" || !matrixlearning.ValidDigest(rating.ManifestRevision) {
		return false
	}
	id := "manifest:" + strings.TrimPrefix(rating.ManifestRevision, "sha256:")
	manifestHash, err := matrixlearning.HashValue(id)
	if err != nil || manifestHash != delivery.ManifestHash {
		return false
	}
	candidateHash, err := matrixlearning.HashValue(rating.CandidateID)
	if err != nil {
		return false
	}
	for _, candidate := range delivery.DeliveredCandidateIDs {
		if candidate == candidateHash {
			return true
		}
	}
	return false
}

func TestMatrixFeedbackContractActualChainAndIdentity(t *testing.T) {
	preview := matrixLearningFixture(t, true)
	preserve := feedbackContractPreserveAbsentModels(t)
	defer preserve()
	prepared, err := matrixLearningStore().ReadPrepared(context.Background(), matrixLearningOpportunityID(preview.Plan, preview.Preview))
	if err != nil || len(prepared.Candidates) != 2 {
		t.Fatal("prepared-chain witness missing")
	}
	beforeDigest, err := prepared.Digest()
	if err != nil {
		t.Fatal("prepared digest unavailable")
	}
	// The self/source candidate has unknown semantic similarity in the actual
	// captured anchor. A fabricated known-zero value must change its digest.
	nullable := false
	for i, candidate := range prepared.Candidates {
		if candidate.Features.Similarity != nil {
			continue
		}
		nullable = true
		altered := prepared
		altered.Candidates = append([]matrixlearning.CandidateSnapshot(nil), prepared.Candidates...)
		zero := 0.0
		altered.Candidates[i].Features.Similarity = &zero
		altered.Candidates[i].Features.SimilarityBasis = matrixlearning.SimilarityDeterministic
		changedDigest, changedErr := altered.Digest()
		if changedErr != nil {
			t.Fatal("known-zero opposite was not a valid supplied observation")
		}
		if changedDigest == beforeDigest {
			t.Error("actual prepared observer missed unknown-to-zero coercion")
		}
		break
	}
	if !nullable {
		t.Fatal("actual nullable-feature witness unavailable")
	}
	review := matrixLearningReviewFixture(t, preview)
	input := matrixLearningDeliveryFixture(t, review)
	code, output := execVerb(t, "transition", "deliver", "--json", "--delivery-file", matrixLearningWriteJSON(t, "contract-delivery.json", input))
	var receipt transitionDeliveryResult
	if code != 0 || json.Unmarshal([]byte(output), &receipt) != nil || receipt.ManifestID == "" {
		t.Fatal("actual delivery admission failed")
	}
	matrixLearningDrainForTest(t)
	for _, kind := range []string{"prepared", "reviewed", "delivered"} {
		if matrixLearningStageCount(t, kind) != 1 {
			t.Fatal("actual chain stage count differs")
		}
	}
	manifest, _, err := contextmanifest.Read(receipt.OwnerID, receipt.TurnSequence)
	if err != nil {
		t.Fatal("sealed manifest unavailable")
	}
	revision, err := contextmanifest.Revision(manifest)
	if err != nil || receipt.ManifestID != "manifest:"+strings.TrimPrefix(revision, "sha256:") || receipt.ManifestID == revision {
		t.Fatal("manifest encodings do not share exactly the canonical JSON digest")
	}
	reviewEvent := feedbackContractReadEvent(t, matrixlearning.EventReviewed)
	deliveryEvent := feedbackContractReadEvent(t, matrixlearning.EventDelivered)
	if reviewEvent.Review == nil || deliveryEvent.Delivery == nil {
		t.Fatal("typed capture stages unavailable")
	}
	delivered := *deliveryEvent.Delivery
	if reviewEvent.OpportunityID != prepared.ID || reviewEvent.Review.OpportunityID != prepared.ID || reviewEvent.Review.PreparedDigest != beforeDigest ||
		deliveryEvent.OpportunityID != prepared.ID || delivered.OpportunityID != prepared.ID || delivered.PreparedDigest != beforeDigest || delivered.ReviewID != reviewEvent.ID ||
		delivered.PayloadHash != reviewEvent.Review.PayloadHash {
		t.Error("actual capture chain lost an exact prepared/review/delivery link")
	}
	// Independently derive the effective raw and hashed identity sets from the
	// actual sealed entries. RequireDeliveredBridge itself does not check all
	// these permission/exclusion conditions; these are fixture witnesses only.
	actualIDs, seen := []string{}, map[string]bool{}
	for _, entry := range manifest.Entries {
		if entry.Precedence != "matrix" || entry.State != "delivered" {
			continue
		}
		if entry.Identity == "" || seen[entry.Identity] || entry.Permission != "allowed" || strings.TrimSpace(entry.Exclusion) != "" {
			t.Fatal("actual delivered-entry witness invalid")
		}
		seen[entry.Identity] = true
		actualIDs = append(actualIDs, matrixLearningHash(entry.Identity))
	}
	sort.Strings(actualIDs)
	if len(actualIDs) == 0 || !reflect.DeepEqual(delivered.DeliveredCandidateIDs, actualIDs) || !reflect.DeepEqual(reviewEvent.Review.SelectedCandidateIDs, actualIDs) {
		t.Error("actual capture candidate sets differ from the sealed reviewed selection")
	}
	selectedIDs := []string{}
	if review.Reviewed.ManifestDraft == nil {
		t.Fatal("actual review manifest draft unavailable")
	}
	for _, entry := range review.Reviewed.ManifestDraft.Entries {
		if entry.State == "selected" && entry.Precedence == "matrix" && entry.Permission == "allowed" && strings.TrimSpace(entry.Exclusion) == "" {
			selectedIDs = append(selectedIDs, matrixLearningHash(entry.Identity))
		}
	}
	sort.Strings(selectedIDs)
	if !reflect.DeepEqual(selectedIDs, actualIDs) {
		t.Error("actual review selection changed by delivery")
	}
	candidate := preview.Preview.Items[1].CandidateID
	feedbackContractRun(t, receipt.OwnerID, candidate, "--relationship", "related")
	ratings, _, err := relationshipfeedback.Load()
	if err != nil || len(ratings) != 1 || !feedbackContractJoin(delivered, ratings[0]) {
		t.Fatal("exact manifest/candidate failed to join")
	}
	// Wrong joins are observer negatives, not claims of a runtime product bug.
	wrong := ratings[0]
	wrong.CandidateID = "synthetic-undelivered-candidate"
	if feedbackContractJoin(delivered, wrong) {
		t.Error("observer accepted opposite candidate")
	}
	changed := manifest
	changed.Project = "synthetic-changed-project"
	changedRevision, err := contextmanifest.Revision(changed)
	if err != nil || changedRevision == revision || changed.Transition.TransitionID != manifest.Transition.TransitionID {
		t.Fatal("changed-manifest opposite invalid")
	}
	wrong = ratings[0]
	wrong.ManifestRevision = changedRevision
	if feedbackContractJoin(delivered, wrong) {
		t.Error("observer joined changed manifest via reused transition")
	}
	rawHash := matrixlearning.HashBytes([]byte(receipt.ManifestID))
	if rawHash == delivered.ManifestHash || delivered.ManifestHash != matrixLearningHash(receipt.ManifestID) {
		t.Error("observer failed JSON-string hashing discriminator")
	}
	after, err := matrixLearningStore().ReadPrepared(context.Background(), prepared.ID)
	if err != nil {
		t.Fatal("prepared snapshot disappeared")
	}
	afterDigest, err := after.Digest()
	if err != nil || afterDigest != beforeDigest || !reflect.DeepEqual(prepared, after) {
		t.Error("later rating changed frozen prepared evidence")
	}
}

func feedbackContractManifest(t *testing.T) contextmanifest.Manifest {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	m := contextmanifest.New("contract-owner", "destination-session", 1, "codex", "synthetic-model", "high", "Synthetic", "work", 128)
	m.Transition = &contextmanifest.TransitionRef{TransitionID: "transition:contract", PlanRevision: "sha256:plan", PreviewRevision: "sha256:preview", PayloadRevision: "sha256:payload", MatrixRevision: "sha256:matrix"}
	for _, candidate := range []string{"candidate:a", "candidate:b"} {
		entry := contextmanifest.IdentityEntry("delivered", "session", candidate, "sha256:source", "Synthetic", "work", "allowed", "matrix", "", 42, nil, nil)
		entry.Provider, entry.Account, entry.NativeSessionID = "claude", "default", candidate+":native"
		m.Entries = append(m.Entries, entry)
	}
	if _, _, err := contextmanifest.RequireDeliveredBridge(m, "candidate:a"); err != nil {
		t.Fatal("two-candidate sealed-manifest admission failed")
	}
	if _, err := contextmanifest.Write(m); err != nil {
		t.Fatal("synthetic manifest write failed")
	}
	return m
}

func TestMatrixFeedbackContractScopesAndAbstention(t *testing.T) {
	m := feedbackContractManifest(t)
	preserve := feedbackContractPreserveAbsentModels(t)
	defer preserve()
	feedbackContractRun(t, m.RunID, "candidate:a", "--relationship", "related")
	feedbackContractRun(t, m.RunID, "candidate:b", "--relationship", "unrelated")
	feedbackContractRun(t, m.RunID, "", "--relationship", "unsure")
	feedbackContractRun(t, m.RunID, "", "--rating", "useful")
	before, count, err := relationshipfeedback.Load()
	if err != nil || count != 3 || len(before) != 3 {
		t.Fatal("scoped rating fixture not delivered")
	}
	outcomes := make(map[string]relationshipfeedback.Outcome)
	for _, rating := range before {
		outcomes[rating.CandidateID] = rating.Outcome
	}
	if outcomes["candidate:a"] != relationshipfeedback.Related || outcomes["candidate:b"] != relationshipfeedback.Unrelated || outcomes[""] != relationshipfeedback.Unsure {
		t.Error("distinct candidate/aggregate outcomes collapsed")
	}
	feedbackContractRun(t, m.RunID, "candidate:a", "--relationship", "unrelated")
	after, count, err := relationshipfeedback.Load()
	if err != nil || count != 4 || len(after) != 3 {
		t.Fatal("exact re-rating fixture failed")
	}
	for _, rating := range after {
		if rating.CandidateID == "candidate:a" && rating.Outcome != relationshipfeedback.Unrelated {
			t.Error("candidate re-rating did not replace exact scope")
		}
		if rating.CandidateID != "candidate:a" {
			same := false
			for _, prior := range before {
				if reflect.DeepEqual(prior, rating) {
					same = true
				}
			}
			if !same {
				t.Error("candidate re-rating changed another scope")
			}
		}
	}
	code, _ := execVerb(t, "transition", "feedback", "--json", "--manifest-owner", m.RunID, "--manifest-turn", "1", "--candidate", "candidate:not-delivered", "--relationship", "related")
	if code != 1 {
		t.Error("non-delivered candidate feedback admitted")
	}
	stable, stableCount, err := relationshipfeedback.Load()
	if err != nil || stableCount != count || !reflect.DeepEqual(after, stable) {
		t.Error("refused rating changed ledger")
	}
	revision, err := contextmanifest.Revision(m)
	if err != nil {
		t.Fatal("manual manifest revision unavailable")
	}
	d := matrixlearning.Delivery{ManifestHash: matrixLearningHash("manifest:" + strings.TrimPrefix(revision, "sha256:")), DeliveredCandidateIDs: []string{matrixLearningHash("candidate:a")}}
	for _, rating := range before {
		if rating.CandidateID == "" && feedbackContractJoin(d, rating) {
			t.Error("observer broadcast aggregate unsure into candidate scope")
		}
	}
	// Identity membership remains true for a candidate-specific unsure rating.
	// This does not invent a label classifier or equate unsure with unrelated.
	feedbackContractRun(t, m.RunID, "candidate:a", "--relationship", "unsure")
	unsureRows, unsureCount, err := relationshipfeedback.Load()
	if err != nil || unsureCount != 5 || len(unsureRows) != 3 {
		t.Fatal("candidate unsure fixture admission failed")
	}
	candidateUnsure := false
	for _, rating := range unsureRows {
		if rating.CandidateID == "candidate:a" {
			candidateUnsure = rating.Outcome == relationshipfeedback.Unsure && feedbackContractJoin(d, rating)
		} else {
			unchanged := false
			for _, prior := range after {
				if reflect.DeepEqual(prior, rating) {
					unchanged = true
				}
			}
			if !unchanged {
				t.Error("candidate unsure changed another rating scope")
			}
		}
	}
	if !candidateUnsure {
		t.Error("candidate unsure lost its identity or distinct outcome")
	}
	feedbackContractRun(t, m.RunID, "candidate:a", "--rating", "stale")
	usefulness, total, err := bridgefeedback.Load()
	if err != nil || total != 2 || len(usefulness) != 2 {
		t.Fatal("aggregate/candidate usefulness fixture failed")
	}
	usefulWhole, staleCandidate := false, false
	for _, rating := range usefulness {
		if rating.CandidateID == "" && rating.Outcome == bridgefeedback.Useful {
			usefulWhole = true
		}
		if rating.CandidateID == "candidate:a" && rating.Outcome == bridgefeedback.Stale {
			staleCandidate = true
		}
	}
	if !usefulWhole || !staleCandidate {
		t.Error("whole-bridge useful and candidate stale targets collapsed")
	}
	relationshipUnchanged, relationshipCount, err := relationshipfeedback.Load()
	if err != nil || relationshipCount != unsureCount || !reflect.DeepEqual(relationshipUnchanged, unsureRows) {
		t.Error("usefulness rating changed relationship outcomes")
	}

}

func TestMatrixFeedbackContractPairAnchorUsesActualExtractor(t *testing.T) {
	m := feedbackContractManifest(t)
	preserve := feedbackContractPreserveAbsentModels(t)
	defer preserve()
	m.Entries = m.Entries[:1]
	source := core.SessionRef{Provider: "claude", Account: "default", NativeID: "old-source"}
	candidate := core.SessionRef{Provider: "claude", Account: "default", NativeID: "candidate:a:native"}
	destination := core.SessionRef{Provider: m.Agent, Account: m.Account, NativeID: m.SessionID}
	inventory := []core.Session{
		{Provider: source.Provider, Account: source.Account, NativeID: source.NativeID, Project: "Synthetic"},
		{Provider: candidate.Provider, Account: candidate.Account, NativeID: candidate.NativeID, Project: "Synthetic"},
		{Provider: destination.Provider, Account: destination.Account, NativeID: destination.NativeID, Project: "Synthetic"},
	}
	features := core.FeatureSnapshot{Revision: "synthetic-v1", Values: map[string]float64{"similarity": .25}}
	digest, err := core.FeatureDigest(features)
	if err != nil {
		t.Fatal("feature digest admission failed")
	}
	features.Hash = digest
	snapshot := extract.Snapshot{Left: source, Right: candidate, Features: features}
	in := extract.Input{Inventory: inventory, Manifests: []extract.ManifestEvidence{{ID: "synthetic-sealed-evidence", Manifest: m, Candidates: map[string]extract.Snapshot{"candidate:a": snapshot}}}}
	bad := extract.Extract(in)
	if len(bad.Weak) != 0 || len(bad.Drops) != 1 || bad.Drops[0].Reason != "missing_or_mismatched_snapshot_pair" {
		t.Error("actual extractor did not refuse old-source pair for destination outcome")
	}
	snapshot.Left = destination
	in.Manifests[0].Candidates["candidate:a"] = snapshot
	good := extract.Extract(in)
	if len(good.Drops) != 0 || len(good.Weak) != 1 || good.Weak[0].Left.NativeID != m.SessionID || good.Weak[0].Right.NativeID != candidate.NativeID || !reflect.DeepEqual(good.Weak[0].Features, features) {
		t.Error("correct destination-pair opposite failed actual extractor")
	}
}

func TestMatrixFeedbackContractUnknownAndFrozenObservations(t *testing.T) {
	// Synthetic supplied observation only: preserve unknown and known-false
	// distinctly; no conversion into the current nonnullable scorer features.
	observed := matrixlearning.PairFeatures{SimilarityBasis: matrixlearning.SimilarityUnavailable}
	frozen := struct {
		Features matrixlearning.PairFeatures
		At       time.Time
	}{observed, time.Date(2026, 10, 24, 0, 0, 0, 0, time.UTC)}
	raw, err := json.Marshal(frozen)
	if err != nil {
		t.Fatal("nullable observation encoding failed")
	}
	var decoded struct {
		Features matrixlearning.PairFeatures
		At       time.Time
	}
	if json.Unmarshal(raw, &decoded) != nil || !reflect.DeepEqual(frozen, decoded) {
		t.Error("unknown observation was not preserved")
	}
	coerced := decoded
	zero := 0.0
	no := false
	coerced.Features.Similarity, coerced.Features.SharedFile = &zero, &no
	if reflect.DeepEqual(frozen, coerced) {
		t.Error("observer failed nil-to-zero/false discriminator")
	}
	later := decoded
	later.At = later.At.Add(time.Second)
	if reflect.DeepEqual(frozen, later) {
		t.Error("observer failed pre-outcome timestamp discriminator")
	}
}
