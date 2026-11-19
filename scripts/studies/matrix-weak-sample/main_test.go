package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	core "github.com/CommandemAI/commandem/internal/matrixtraining"
	"github.com/CommandemAI/commandem/internal/matrixtraining/extract"
	"github.com/CommandemAI/commandem/internal/matrixtraining/report"
	"github.com/CommandemAI/commandem/internal/transitionplan"
)

func inputFixture(t *testing.T) frozenInput {
	t.Helper()
	data, err := os.ReadFile("../../../internal/matrixtraining/extract/testdata/frozen.json")
	if err != nil {
		t.Fatal(err)
	}
	var in frozenInput
	in.SchemaVersion = 1
	if err := json.Unmarshal(data, &in.Extraction); err != nil {
		t.Fatal(err)
	}
	for i, manifest := range in.Extraction.Manifests {
		for key, snapshot := range manifest.Candidates {
			snapshot.Features.Hash, err = core.FeatureDigest(snapshot.Features)
			if err != nil {
				t.Fatal(err)
			}
			in.Extraction.Manifests[i].Candidates[key] = snapshot
		}
	}
	in.Spec = core.RunSpec{
		Revision: "matrix-link-features-v1", EffectiveAt: time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC),
		Cutoff: time.Date(2026, 10, 16, 0, 0, 0, 0, time.UTC), Seed: "synthetic-41", Fold: "held-out-example",
		HeldOutProjects: []string{"HeldOut"}, Participation: map[string]bool{},
		W3JoinRule: in.Extraction.Join.Name,
	}
	in.Extraction.Inventory = append(in.Extraction.Inventory, core.Session{
		Provider: "codex", Account: "", NativeID: "held-out-native", Project: "HeldOut",
		StartedAt: in.Spec.EffectiveAt,
	})
	return in
}

func writeInput(t *testing.T, in frozenInput) string {
	t.Helper()
	data, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "frozen.json")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestOfflineDriverDeterministicPrivateMetadata(t *testing.T) {
	in := inputFixture(t)
	const privateMarker = "synthetic-private-content-never-export"
	in.Extraction.Manifests[0].Manifest.Entries[0].Content = privateMarker
	input := writeInput(t, in)
	var previous []byte
	for _, name := range []string{"one", "two"} {
		out := filepath.Join(t.TempDir(), name)
		var stdout bytes.Buffer
		if err := run([]string{"--input", input, "--output", out}, &stdout); err != nil {
			t.Fatal(err)
		}
		var summary map[string]any
		if err := json.Unmarshal(stdout.Bytes(), &summary); err != nil {
			t.Fatal(err)
		}
		if summary["extracted_candidates"] != float64(2) || summary["research_ready"] != false || summary["promotion_authorized"] != false {
			t.Fatalf("extraction was confused with promotion: %s", stdout.Bytes())
		}
		data, err := os.ReadFile(filepath.Join(out, "dataset.json"))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Contains(data, []byte(`"signal": "W1"`)) || bytes.Contains(data, []byte(privateMarker)) {
			t.Fatal("export omitted behavioral rows or included private content")
		}
		if previous != nil && !bytes.Equal(previous, data) {
			t.Fatal("identical frozen input produced different bytes")
		}
		previous = data
	}
}

func TestOfflineDriverRejectsUnknownOrTrailingInputWithoutEcho(t *testing.T) {
	for _, source := range []string{
		`{"schema_version":1,"synthetic-private-key":"synthetic-private-value"}`,
		`{"schema_version":1} {"extra":true}`,
		`null`,
	} {
		t.Run(source[:4], func(t *testing.T) {
			root := t.TempDir()
			input := filepath.Join(root, "frozen.json")
			output := filepath.Join(root, "output")
			if err := os.WriteFile(input, []byte(source), 0o600); err != nil {
				t.Fatal(err)
			}
			var stdout bytes.Buffer
			err := run([]string{"--input", input, "--output", output}, &stdout)
			if err == nil || strings.Contains(err.Error(), "synthetic-private") || stdout.Len() != 0 {
				t.Fatalf("unsafe malformed input handling: %v", err)
			}
			if _, err := os.Stat(output); !os.IsNotExist(err) {
				t.Fatalf("invalid input created output: %v", err)
			}
		})
	}
}

func TestOfflineDriverLaterReviewSupersedesAnEarlierResumeEvent(t *testing.T) {
	in := inputFixture(t)
	earlier := in.Extraction.Manifests[0]
	source := transitionplan.Identity{ProjectID: "Origin", Provider: "claude", Account: "default", Workspace: transitionplan.Workspace{Kind: "main", ID: "Origin"}, Session: transitionplan.SessionIdentity{Kind: "native", NativeSessionID: "source-native", MatrixNodeID: "matrix:source"}}
	destination := transitionplan.Identity{ProjectID: "Destination", Provider: "codex", Account: "work", Workspace: transitionplan.Workspace{Kind: "main", ID: "Destination"}, Session: transitionplan.SessionIdentity{Kind: "fresh"}}
	plan, err := transitionplan.Resolve(transitionplan.Request{SchemaVersion: 1, TransitionID: "transition:earlier-resume", Reason: transitionplan.ReasonProjectChange, Intent: transitionplan.IntentContinue, Source: &source, Destination: destination, Privacy: transitionplan.Privacy{Mode: "standard"}}, transitionplan.Snapshot{
		Now: earlier.Manifest.CapturedAt.Add(-time.Minute), MatrixRevision: "matrix-r1", MatrixState: "fresh",
		Capabilities: []transitionplan.Capability{{Provider: "codex", AcceptsBridge: true}},
		Profiles:     []transitionplan.ProviderProfile{{Provider: "claude", Account: "default"}, {Provider: "codex", Account: "work"}},
		Projects:     []transitionplan.ProjectRoute{{ProjectID: destination.ProjectID, Workspace: destination.Workspace}},
		Sessions:     []transitionplan.SessionRecord{{MatrixNodeID: "matrix:source", NativeSessionID: "source-native", ProjectID: source.ProjectID, Provider: source.Provider, Account: source.Account, Workspace: source.Workspace, Revision: "source-r1"}},
		Privacy:      transitionplan.PrivacyProof{Mode: "standard", Provider: "codex", Account: "work", PreflightRef: "fixture-privacy-proof", Decision: "allow"},
	})
	if err != nil || plan.Policy != transitionplan.PolicyMatrixBridge || plan.Status != "needs_review" {
		t.Fatalf("real continuation plan was not delivered: policy=%s status=%s error=%v", plan.Policy, plan.Status, err)
	}
	plan, err = transitionplan.AttachBridgeCandidates(plan, []transitionplan.Candidate{{ID: "offered-source", Kind: "session_summary", Source: *plan.Source, Revision: "source-r1", State: "selected", CurrentSource: true, Rank: 1, Confidence: "observed"}})
	if err != nil {
		t.Fatal(err)
	}
	earlier.Manifest.Transition.TransitionID = plan.TransitionID
	earlier.Manifest.Transition.PlanRevision = plan.PlanRevision
	in.Extraction.Transitions = []extract.TransitionEvidence{{ID: "earlier-explicit-resume", Manifest: earlier.Manifest, Plan: &plan, Snapshot: earlier.Candidates["offered-source"]}}

	// Decode a second, independent frozen manifest so mutating its retained
	// transition/entries cannot silently rewrite the earlier event fixture.
	later := inputFixture(t).Extraction.Manifests[0]
	later.ID = "later-reviewed-card"
	later.Manifest.CapturedAt = earlier.Manifest.CapturedAt.Add(time.Hour)
	later.Manifest.TurnID = "later-reviewed-turn"
	later.Manifest.TurnSeq++
	later.Manifest.Transition.TransitionID = "transition:later-review"
	later.Manifest.Entries[0].State = "considered"
	later.Manifest.Entries[0].Exclusion = "removed_by_review"
	later.Manifest.Entries[1].State = "delivered"
	later.Manifest.Entries[1].Exclusion = ""
	in.Extraction.Manifests = []extract.ManifestEvidence{later}

	var stdout bytes.Buffer
	out := filepath.Join(t.TempDir(), "export")
	if err := run([]string{"--input", writeInput(t, in), "--output", out}, &stdout); err != nil {
		t.Fatal(err)
	}
	var summary struct {
		ExtractedCandidates int `json:"extracted_candidates"`
		ExtractionDrops     int `json:"extraction_drops"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &summary); err != nil || summary.ExtractedCandidates != 3 || summary.ExtractionDrops != 0 {
		t.Fatalf("raw evidence did not reach extraction: %s error=%v", stdout.Bytes(), err)
	}
	data, err := os.ReadFile(filepath.Join(out, "dataset.json"))
	if err != nil {
		t.Fatal(err)
	}
	var exported report.Export
	if err := json.Unmarshal(data, &exported); err != nil {
		t.Fatal(err)
	}
	for name, dataset := range map[string]report.Dataset{"default": exported.DefaultWithW3, "without-W3": exported.WithoutW3} {
		if len(dataset.Rows) != 2 {
			t.Fatalf("%s dataset has %d pairs, want both observed pairs", name, len(dataset.Rows))
		}
		foundReview, foundAcceptedOther := false, false
		for _, row := range dataset.Rows {
			switch {
			case row.Pair.A.NativeID == "source-native" || row.Pair.B.NativeID == "source-native":
				if row.Signal != core.W1 || row.Related || !row.JudgmentAt.Equal(later.Manifest.CapturedAt) {
					t.Fatalf("%s kept an earlier resume instead of later independent review: signal=%s related=%v judgment=%s", name, row.Signal, row.Related, row.JudgmentAt)
				}
				foundReview = true
			case row.Pair.A.NativeID == "other-native" || row.Pair.B.NativeID == "other-native":
				if row.Signal != core.W1 || !row.Related {
					t.Fatalf("%s lost opposite accepted-candidate control", name)
				}
				foundAcceptedOther = true
			default:
				t.Fatalf("%s introduced an unobserved pair", name)
			}
			encoded, err := json.Marshal(row)
			if err != nil {
				t.Fatal(err)
			}
			var metadata map[string]any
			if err := json.Unmarshal(encoded, &metadata); err != nil || metadata["judgment_event_id"] == nil || metadata["judgment_event_id"] == "" {
				t.Fatalf("%s export omitted auditable judgment-event identity", name)
			}
		}
		if !foundReview || !foundAcceptedOther {
			t.Fatalf("%s did not preserve both negative and positive controls", name)
		}
	}
	if exported.ProviderCalls != 0 || exported.ResearchReady || exported.PromotionAuthorized || exported.TrainingExecuted || exported.EvaluationExecuted {
		t.Fatal("offline deduplication was confused with provider execution or promotion")
	}
}
