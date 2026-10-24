package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/bridgefeedback"
	"github.com/CommandemAI/commandem/internal/contextmanifest"
	"github.com/CommandemAI/commandem/internal/matrixlearning"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/relationshipfeedback"
	"github.com/CommandemAI/commandem/internal/support"
)

// Existing APIs only: this baseline can compile before the new producer/store.
// All inputs are synthetic; no training or activation command is invoked.
type bundleUsefulnessBaselineChain struct {
	preview  transitionPreviewResult
	delivery transitionDeliveryResult
	manifest contextmanifest.Manifest
	prepared matrixlearning.Opportunity
}

func bundleUsefulnessBaselineNoTrainingState(t *testing.T) {
	t.Helper()
	for _, name := range []string{"matrix_feedback.jsonl", "matrix_link_model.json"} {
		if _, err := os.Lstat(support.Path(name)); !os.IsNotExist(err) {
			t.Fatal("INVALID_FIXTURE: pair-label/model absence witness failed")
		}
	}
}

func bundleUsefulnessBaselineDeliver(t *testing.T, optIn bool) bundleUsefulnessBaselineChain {
	t.Helper()
	p := matrixLearningFixture(t, optIn)
	bundleUsefulnessBaselineNoTrainingState(t)
	result := bundleUsefulnessBaselineChain{preview: p}
	if optIn {
		prepared, err := matrixLearningStore().ReadPrepared(context.Background(), matrixLearningOpportunityID(p.Plan, p.Preview))
		if err != nil || prepared.ID == "" {
			t.Fatal("INVALID_FIXTURE: retained prepared capture unavailable")
		}
		result.prepared = prepared
	}
	r := matrixLearningReviewFixture(t, p)
	input := matrixLearningDeliveryFixture(t, r)
	code, out := execVerb(t, "transition", "deliver", "--json", "--delivery-file", matrixLearningWriteJSON(t, "bundle-delivery.json", input))
	if code != 0 || json.Unmarshal([]byte(out), &result.delivery) != nil || result.delivery.ManifestID == "" {
		t.Fatal("INVALID_FIXTURE: actual transition delivery failed")
	}
	matrixLearningDrainForTest(t)
	m, _, err := contextmanifest.Read(result.delivery.OwnerID, result.delivery.TurnSequence)
	if err != nil || m.Transition == nil || m.Transition.TransitionID != p.Plan.TransitionID {
		t.Fatal("INVALID_FIXTURE: sealed actual manifest unavailable")
	}
	delivered := 0
	for _, entry := range m.Entries {
		if entry.Precedence == "matrix" && entry.State == "delivered" {
			if entry.Permission != "allowed" || strings.TrimSpace(entry.Exclusion) != "" || entry.Identity == "" {
				t.Fatal("INVALID_FIXTURE: actual delivered entry not admitted")
			}
			delivered++
		}
	}
	if delivered == 0 {
		t.Fatal("INVALID_FIXTURE: no actual delivered Matrix content")
	}
	result.manifest = m
	if optIn {
		for _, kind := range []string{"prepared", "reviewed", "delivered"} {
			if matrixLearningStageCount(t, kind) != 1 {
				t.Fatal("INVALID_FIXTURE: existing capture chain missing")
			}
		}
	}
	bundleUsefulnessBaselineNoTrainingState(t)
	return result
}

func bundleUsefulnessBaselineRate(t *testing.T, c bundleUsefulnessBaselineChain, candidate, flag, outcome string, wantCode int) {
	t.Helper()
	args := []string{"transition", "feedback", "--json", "--manifest-owner", c.delivery.OwnerID, "--manifest-turn", "1", flag, outcome}
	if candidate != "" {
		args = append(args, "--candidate", candidate)
	}
	code, out := execVerb(t, args...)
	if code != wantCode {
		t.Fatal("INVALID_FIXTURE: feedback command result changed")
	}
	if wantCode == 0 {
		var receipt struct {
			Recorded bool   `json:"recorded"`
			Training string `json:"relationship_training"`
		}
		if json.Unmarshal([]byte(out), &receipt) != nil || !receipt.Recorded || receipt.Training != "separate" {
			t.Fatal("INVALID_FIXTURE: old feedback receipt unavailable")
		}
	}
	matrixLearningDrainForTest(t)
	bundleUsefulnessBaselineNoTrainingState(t)
}

func bundleUsefulnessBaselineRecords(t *testing.T) []json.RawMessage {
	t.Helper()
	root := support.Path("matrix_usefulness_v1")
	info, err := os.Lstat(root)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil || !info.IsDir() {
		t.Fatal("INVALID_FIXTURE: usefulness namespace is not an owned regular directory")
	}
	paths, err := filepath.Glob(filepath.Join(root, "usefulness-*.json"))
	if err != nil {
		t.Fatal("INVALID_FIXTURE: usefulness enumeration failed")
	}
	records := []json.RawMessage{}
	for _, path := range paths {
		entry, err := os.Lstat(path)
		if err != nil || !entry.Mode().IsRegular() {
			t.Fatal("INVALID_FIXTURE: usefulness record is not regular")
		}
		raw, err := os.ReadFile(path)
		if err != nil || !json.Valid(raw) {
			t.Fatal("INVALID_FIXTURE: usefulness record malformed")
		}
		records = append(records, raw)
	}
	return records
}

func bundleUsefulnessBaselineWhole(t *testing.T, outcome string) {
	t.Helper()
	c := bundleUsefulnessBaselineDeliver(t, true)
	bundleUsefulnessBaselineRate(t, c, "", "--rating", outcome, 0)
	ratings, count, err := bridgefeedback.Load()
	if err != nil || count != 1 || len(ratings) != 1 || ratings[0].CandidateID != "" || string(ratings[0].Outcome) != outcome {
		t.Fatal("INVALID_FIXTURE: exact whole-bridge feedback not delivered")
	}
	revision, err := contextmanifest.Revision(c.manifest)
	if err != nil || ratings[0].ManifestRevision != revision {
		t.Fatal("INVALID_FIXTURE: feedback manifest identity differs")
	}
	reviewEvent := feedbackContractReadEvent(t, matrixlearning.EventReviewed)
	deliveryEvent := feedbackContractReadEvent(t, matrixlearning.EventDelivered)
	records := bundleUsefulnessBaselineRecords(t)
	if len(records) != 1 {
		t.Errorf("BUNDLE_USEFULNESS_CONNECTION_MISSING: whole outcome=%s observations=%d want=1", outcome, len(records))
		return
	}
	var got struct {
		SchemaVersion            int                        `json:"schema_version"`
		Target                   string                     `json:"target"`
		ID                       string                     `json:"id"`
		CurrentParticipationHash string                     `json:"current_participation_hash"`
		Prepared                 matrixlearning.Opportunity `json:"prepared"`
		Review                   matrixlearning.Event       `json:"review"`
		Delivery                 matrixlearning.Event       `json:"delivery"`
		Rating                   struct {
			Outcome      string    `json:"outcome"`
			ScopeHash    string    `json:"scope_hash"`
			RatingHash   string    `json:"rating_hash"`
			ManifestHash string    `json:"manifest_hash"`
			RatedAt      time.Time `json:"rated_at"`
		} `json:"rating"`
	}
	if json.Unmarshal(records[0], &got) != nil || got.SchemaVersion != 1 || got.Target != "delivered_bridge_usefulness_v1" || !matrixlearning.ValidDigest(got.ID) || got.Prepared.ID != c.prepared.ID || !reflect.DeepEqual(got.Prepared, c.prepared) || !reflect.DeepEqual(got.Review, reviewEvent) || !reflect.DeepEqual(got.Delivery, deliveryEvent) || got.Review.OpportunityID != c.prepared.ID || got.Delivery.OpportunityID != c.prepared.ID || got.Review.ID != reviewEvent.ID || got.Delivery.ID != deliveryEvent.ID || got.Rating.Outcome != outcome || !matrixlearning.ValidDigest(got.Rating.ScopeHash) || !matrixlearning.ValidDigest(got.Rating.RatingHash) || !matrixlearning.ValidDigest(got.CurrentParticipationHash) || got.Rating.ManifestHash != matrixLearningHash(c.delivery.ManifestID) || !got.Rating.RatedAt.Equal(ratings[0].CreatedAt) {
		t.Error("BUNDLE_USEFULNESS_RECORD_CONTRACT: new observation does not preserve actual whole-bundle evidence")
	}
}

func TestMatrixBundleUsefulnessBaselineWholeUseful(t *testing.T) {
	bundleUsefulnessBaselineWhole(t, "useful")
}
func TestMatrixBundleUsefulnessBaselineWholeDistracting(t *testing.T) {
	bundleUsefulnessBaselineWhole(t, "distracting")
}
func TestMatrixBundleUsefulnessBaselineWholeStale(t *testing.T) {
	bundleUsefulnessBaselineWhole(t, "stale")
}

func TestMatrixBundleUsefulnessBaselineAbstentionOpposites(t *testing.T) {
	cases := []string{"candidate_scope", "relationship_only", "no_opt_in", "revoked_participation", "missing_prepared", "invalid_rating"}
	for _, mode := range cases {
		t.Run(mode, func(t *testing.T) {
			c := bundleUsefulnessBaselineDeliver(t, mode != "no_opt_in")
			candidate, flag, outcome, wantCode := "", "--rating", "useful", 0
			switch mode {
			case "candidate_scope":
				candidate = c.preview.Preview.Items[1].CandidateID
			case "relationship_only":
				flag, outcome = "--relationship", "related"
			case "revoked_participation":
				// Resolve the same owned synthetic project from the registered fixture.
				configs, err := registry.Load()
				if err != nil {
					t.Fatal("INVALID_FIXTURE: private project registration unavailable")
				}
				root := ""
				for _, cfg := range configs {
					if cfg.Name == "P" {
						root = cfg.WorkingDir
					}
				}
				if root == "" || !strings.HasPrefix(root, os.Getenv("HOME")+string(os.PathSeparator)) {
					t.Fatal("INVALID_FIXTURE: project root is not owned by this private fixture")
				}
				path := filepath.Join(root, "commandem.toml")
				info, err := os.Lstat(path)
				if err != nil || !info.Mode().IsRegular() {
					t.Fatal("INVALID_FIXTURE: opt-in fixture manifest unsafe")
				}
				if err := os.WriteFile(path, []byte("name = \"P\"\n[matrix]\nparticipate = false\n"), 0600); err != nil {
					t.Fatal("INVALID_FIXTURE: participation revocation not delivered")
				}
			case "missing_prepared":
				path := filepath.Join(matrixLearningStore().Root, "prepared-"+strings.TrimPrefix(c.prepared.ID, "sha256:")+".json")
				info, err := os.Lstat(path)
				if err != nil || !info.Mode().IsRegular() {
					t.Fatal("INVALID_FIXTURE: prepared fixture path unsafe")
				}
				if err := os.Remove(path); err != nil {
					t.Fatal("INVALID_FIXTURE: prepared fixture removal failed")
				}
			case "invalid_rating":
				outcome, wantCode = "unrelated", 2
			}
			bundleUsefulnessBaselineRate(t, c, candidate, flag, outcome, wantCode)
			usefulness, usefulnessEvents, useErr := bridgefeedback.Load()
			relationships, relationshipEvents, relErr := relationshipfeedback.Load()
			if useErr != nil || relErr != nil {
				t.Fatal("INVALID_FIXTURE: old feedback ledger readback failed")
			}
			switch mode {
			case "relationship_only":
				if usefulnessEvents != 0 || len(usefulness) != 0 || relationshipEvents != 1 || len(relationships) != 1 || relationships[0].CandidateID != "" || relationships[0].Outcome != relationshipfeedback.Related {
					t.Fatal("INVALID_FIXTURE: actual relationship-only opposite not delivered")
				}
			case "invalid_rating":
				if usefulnessEvents != 0 || len(usefulness) != 0 || relationshipEvents != 0 || len(relationships) != 0 {
					t.Fatal("INVALID_FIXTURE: invalid-rating refusal changed old ledgers")
				}
			default:
				if usefulnessEvents != 1 || len(usefulness) != 1 || usefulness[0].CandidateID != candidate || usefulness[0].Outcome != bridgefeedback.Useful || relationshipEvents != 0 || len(relationships) != 0 {
					t.Fatal("INVALID_FIXTURE: actual usefulness scope opposite not delivered")
				}
			}
			if got := len(bundleUsefulnessBaselineRecords(t)); got != 0 {
				t.Error("whole-bundle evidence was created for an abstention/refusal opposite")
			}
		})
	}
}
