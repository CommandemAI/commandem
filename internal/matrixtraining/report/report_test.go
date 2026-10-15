package report

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"

	core "github.com/CommandemAI/commandem/internal/matrixtraining"
)

func testHash(value string) string { return "sha256:" + strings.Repeat(value, 64) }

func fixtureInput() Input {
	at := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	spec := core.RunSpec{Revision: "matrix-link-features-v1", EffectiveAt: at, Cutoff: at.Add(24 * time.Hour),
		Seed: "synthetic-seed", Fold: "synthetic-fold", FeatureHash: testHash("b"),
		InputHashes: map[string]string{"frozen_input": testHash("a")}, Participation: map[string]bool{"fixture": true}, W3JoinRule: "unique-before-after-v1"}
	rows := []core.AdmittedWeak{}
	for i, signal := range []string{core.W1, core.W1, core.W2, core.W2, core.W3, core.W3} {
		id := string(rune('a' + i))
		row := core.AdmittedWeak{WeakRow: core.WeakRow{ID: id, JudgmentEventID: "fixture-event-" + id, Signal: signal, Related: i%2 == 0,
			Confidence: 0.8, JudgmentAt: at.Add(time.Hour), Features: core.FeatureSnapshot{Revision: spec.Revision, Hash: spec.FeatureHash},
			BaselineAtOffer: &core.BaselineOffer{Score: float64(i%3) / 2, ScorerKind: core.DeterministicBaseline, Revision: spec.Revision,
				ObservedAt: at, FeatureSnapshotHash: spec.FeatureHash}},
			Pair: core.Pair{A: core.Session{Provider: "claude", Account: "fixture", NativeID: id, Project: "fixture"},
				B: core.Session{Provider: "codex", Account: "fixture", NativeID: id + "-other", Project: "fixture"}}}
		rows = append(rows, row)
	}
	return Input{Spec: spec, Admission: core.Admission{Spec: spec, Weak: rows, WithoutW3: rows[:4]},
		InputHash: testHash("a"), JoinRule: spec.W3JoinRule, JoinWindowSeconds: 3600}
}

func TestBuildBindsDeterministicExportAndMandatoryAblation(t *testing.T) {
	in := fixtureInput()
	one, err := Build(in)
	if err != nil {
		t.Fatal(err)
	}
	two, err := Build(in)
	if err != nil {
		t.Fatal(err)
	}
	a, _ := json.Marshal(one)
	b, _ := json.Marshal(two)
	if !bytes.Equal(a, b) {
		t.Fatal("identical frozen inputs changed export bytes")
	}
	if one.InputHash != in.InputHash || one.Frozen.FeatureHash != in.Spec.FeatureHash || one.Frozen.Cutoff != in.Spec.Cutoff {
		t.Fatal("export lost frozen dataset/feature/cutoff bindings")
	}
	if len(one.DefaultWithW3.Rows) != 6 || len(one.WithoutW3.Rows) != 4 || one.DefaultWithW3.Seed != one.WithoutW3.Seed || one.DefaultWithW3.Fold != one.WithoutW3.Fold {
		t.Fatal("mandatory W3 ablation missing or moved folds/seeds")
	}
	if one.ResearchReady || one.PromotionAuthorized || one.TrainingExecuted || one.EvaluationExecuted || one.Qualification.Verdict != Unknown {
		t.Fatal("metadata export without execution evidence claimed readiness or promotion")
	}
	in.Spec.Participation["fixture"] = false
	if !one.Frozen.Participation["fixture"] {
		t.Fatal("caller mutation changed frozen export")
	}
}

func TestBuildRejectsAblationOrRunBindingChanges(t *testing.T) {
	for _, kind := range []string{"ablation", "feature", "input", "join"} {
		t.Run(kind, func(t *testing.T) {
			in := fixtureInput()
			switch kind {
			case "ablation":
				in.Admission.WithoutW3 = nil
			case "feature":
				in.Spec.FeatureHash = testHash("f")
			case "input":
				in.InputHash = "not-a-hash"
			case "join":
				in.JoinRule = "unfrozen-join"
			}
			if _, err := Build(in); err == nil {
				t.Fatal("changed frozen run or missing ablation was accepted")
			}
		})
	}
}

func TestL1UsesOnlyBoundBaselineAtOfferAndMarksUnknown(t *testing.T) {
	in := fixtureInput()
	export, err := Build(in)
	if err != nil {
		t.Fatal(err)
	}
	if export.L1.Verdict != Pass || export.L1.Known != 6 || export.L1.Bands[0].Count != 2 || export.L1.Bands[5].Count != 2 || export.L1.Bands[9].Count != 2 {
		t.Fatal("baseline deciles did not retain exact finite boundary scores")
	}
	for _, kind := range []string{"absent", "learned", "future", "wrong-revision", "wrong-snapshot"} {
		t.Run(kind, func(t *testing.T) {
			in := fixtureInput()
			offer := in.Admission.Weak[0].BaselineAtOffer
			switch kind {
			case "absent":
				in.Admission.Weak[0].BaselineAtOffer = nil
			case "learned":
				offer.ScorerKind = "learned"
			case "future":
				offer.ObservedAt = in.Spec.Cutoff.Add(time.Hour)
			case "wrong-revision":
				offer.Revision = "future-revision"
			case "wrong-snapshot":
				offer.FeatureSnapshotHash = testHash("d")
			}
			// The ablation is the same underlying frozen row selection.
			in.Admission.WithoutW3 = in.Admission.Weak[:4]
			export, err := Build(in)
			if err != nil {
				t.Fatal(err)
			}
			if export.L1.Verdict != Unknown || export.L1.Unknown != 1 || export.L1.Known != 5 {
				t.Fatal("unknown/non-baseline offer was silently reconstructed")
			}
		})
	}
}

func TestL1DegenerateSignalDoesNotBecomeResearchReady(t *testing.T) {
	in := fixtureInput()
	for i := range in.Admission.Weak {
		in.Admission.Weak[i].Related = true
	}
	in.Admission.WithoutW3 = in.Admission.Weak[:4]
	export, err := Build(in)
	if err != nil {
		t.Fatal(err)
	}
	if export.L1.Verdict != Fail || !export.L1.Degenerate || export.ResearchReady {
		t.Fatal("near-constant labels passed the discrimination floor")
	}
}

func qualifiedEvidence() EvaluationEvidence {
	binding := Binding{InputHash: testHash("a"), FeatureHash: testHash("b"), GoldHash: testHash("c"),
		Revision: "matrix-link-features-v1", Seed: "fixture-seed", Fold: "fixture-fold"}
	good := Metrics{BaselineLogLoss: 0.6, CandidateLogLoss: 0.5, BaselineAccuracy: 0.6, CandidateAccuracy: 0.7,
		ProjectFolds: 8, ImprovedFolds: 6, CrossProviderBaselineLogLoss: 0.6, CrossProviderCandidateLogLoss: 0.61}
	shuffle := good
	sampled, ablation := good, good
	shuffle.CandidateLogLoss, shuffle.CandidateAccuracy = 0.7, 0.5
	return EvaluationEvidence{Expected: binding,
		Training: &TrainingEvidence{Binding: binding, ReceiptHash: testHash("d")},
		Evaluation: &EvaluationRun{Binding: binding, ReceiptHash: testHash("e"), Set: "gold",
			Combined: &good, Sampled: &sampled, WithoutW3: &ablation,
			KnownRelated: &ControlScores{Baseline: 0.8, Candidate: 0.9}, KnownUnrelated: &ControlScores{Baseline: 0.1, Candidate: 0.2}},
		ShuffledTraining:   &TrainingEvidence{Binding: binding, ReceiptHash: testHash("f")},
		ShuffledEvaluation: &EvaluationRun{Binding: binding, ReceiptHash: testHash("1"), Set: "gold", Combined: &shuffle}}
}

func TestWithoutW3KeepsAnOlderNonHandoffForTheSamePair(t *testing.T) {
	in := fixtureInput()
	row := in.Admission.Weak[4]
	row.ID = "older-non-handoff-" + row.ID
	row.JudgmentEventID = "fixture-older-event"
	row.Signal = core.W1
	row.JudgmentAt = row.JudgmentAt.Add(-time.Minute)
	in.Admission.WithoutW3 = append(append([]core.AdmittedWeak{}, in.Admission.WithoutW3...), row)
	if _, err := Build(in); err != nil {
		t.Fatal("independent ablation lost its legitimate older same-pair observation: ", err)
	}
}

func TestRealAdmissionConflictCanLeaveOnlyWithoutW3Pair(t *testing.T) {
	in := fixtureInput()
	left := core.Session{Provider: "claude", Account: "fixture", NativeID: "source", Project: "fixture", StartedAt: in.Spec.EffectiveAt}
	right := core.Session{Provider: "codex", Account: "fixture", NativeID: "target", Project: "fixture", StartedAt: in.Spec.EffectiveAt.Add(time.Hour)}
	features := core.FeatureSnapshot{Revision: in.Spec.Revision, Values: map[string]float64{"similarity": 0.5, "shared_file": 0, "shared_mission": 0, "same_model": 0, "cross_provider": 1, "time_proximity": 0}}
	var err error
	features.Hash, err = core.FeatureDigest(features)
	if err != nil {
		t.Fatal(err)
	}
	w1 := core.WeakRow{ID: "fixture-w1", JudgmentEventID: "fixture-conflicting-event", Signal: core.W1, Related: false, Confidence: 0.5,
		JudgmentAt: in.Spec.EffectiveAt.Add(time.Hour), Features: features,
		Left:  core.SessionRef{Provider: left.Provider, Account: left.Account, NativeID: left.NativeID},
		Right: core.SessionRef{Provider: right.Provider, Account: right.Account, NativeID: right.NativeID},
		Reads: []core.ReadField{{Source: "contextmanifest.Manifest", Field: "entries.state"}}}
	w3 := w1
	w3.ID, w3.Signal, w3.Related = "fixture-w3", core.W3, true
	w3.Reads = []core.ReadField{{Source: "handoff.Briefing", Field: "origin"}, {Source: "handoff.Briefing", Field: "target"},
		{Source: "handoff.Briefing", Field: "generated_at"}, {Source: "joinrule", Field: "name"}, {Source: "joinrule", Field: "window_seconds"},
		{Source: "extract.HandoffEvidence", Field: "broadcast"}}
	in.Admission, err = core.Admit(in.Spec, []core.Session{left, right}, []core.WeakRow{w1, w3}, nil)
	if err != nil {
		t.Fatal(err)
	}
	in.Spec = in.Admission.Spec
	if len(in.Admission.Weak) != 0 || len(in.Admission.WithoutW3) != 1 || in.Admission.WithoutW3[0].Signal != core.W1 {
		t.Fatalf("real core conflict treatment was not delivered: default=%d without=%d", len(in.Admission.Weak), len(in.Admission.WithoutW3))
	}
	got, err := Build(in)
	if err != nil {
		t.Fatal("legitimate independent ablation was rejected: ", err)
	}
	if len(got.DefaultWithW3.Rows) != 0 || len(got.WithoutW3.Rows) != 1 {
		t.Fatal("export lost the actual independent ablation")
	}
}

func TestL1StrictNinetyFivePercentBoundary(t *testing.T) {
	in := fixtureInput()
	base := in.Admission.Weak[0]
	in.Admission.Weak = nil
	for i := 0; i < 20; i++ {
		row := base
		row.ID = strconv.Itoa(i)
		row.JudgmentEventID = "fixture-boundary-event-" + row.ID
		row.Pair.A.NativeID = row.ID
		row.Pair.B.NativeID = row.ID + "-other"
		row.Related = i != 0
		in.Admission.Weak = append(in.Admission.Weak, row)
	}
	in.Admission.WithoutW3 = in.Admission.Weak
	got, err := Build(in)
	if err != nil {
		t.Fatal(err)
	}
	if got.L1.Degenerate || got.L1.Verdict != Pass {
		t.Fatal("exactly95 percent was incorrectly classed as greaterthan95 percent")
	}
	in.Admission.Weak[0].Related = true
	got, err = Build(in)
	if err != nil {
		t.Fatal(err)
	}
	if !got.L1.Degenerate || got.L1.Verdict != Fail {
		t.Fatal("singleclass signal passed")
	}
}

func TestAblationPerformanceIsMandatoryDisclosureNotASecondGate(t *testing.T) {
	evidence := qualifiedEvidence()
	evidence.Evaluation.WithoutW3.CandidateLogLoss = 0.9
	if got := Qualify(evidence); got.Verdict != Pass {
		t.Fatal("withoutW3 performance changed the gate's pass verdict")
	}
	evidence.Evaluation.WithoutW3 = nil
	if got := Qualify(evidence); got.Verdict != Unknown {
		t.Fatal("missing withoutW3 computation was silently accepted")
	}
}

func TestQualificationSeparatesMissingExecutionFromSuppliedEvidence(t *testing.T) {
	if got := Qualify(EvaluationEvidence{}); got.Verdict != Unknown {
		t.Fatal("missing evidence passed or asserted a scientific failure")
	}
	got := Qualify(qualifiedEvidence())
	if got.Verdict != Pass || got.ExecutionVerified || !got.SuppliedEvidenceOnly || got.PromotionAuthorized {
		t.Fatal("qualified supplied evidence was confused with verified execution or promotion")
	}
}

func TestQualificationEngineeredLeakyAndMisclassifiedControlsRefuse(t *testing.T) {
	for _, kind := range []string{"shuffled-loss", "shuffled-accuracy", "known-related", "known-unrelated", "subset-reversal", "fold-rebinding", "missing-ablation", "weak-grading"} {
		t.Run(kind, func(t *testing.T) {
			evidence := qualifiedEvidence()
			want := Fail
			switch kind {
			case "shuffled-loss":
				evidence.ShuffledEvaluation.Combined.CandidateLogLoss = 0.4
			case "shuffled-accuracy":
				evidence.ShuffledEvaluation.Combined.CandidateAccuracy = 0.9
			case "known-related":
				evidence.Evaluation.KnownRelated.Candidate = 0.1
			case "known-unrelated":
				evidence.Evaluation.KnownUnrelated.Baseline = 0.9
			case "subset-reversal":
				evidence.Evaluation.Sampled = &Metrics{BaselineLogLoss: 0.5, CandidateLogLoss: 0.7, BaselineAccuracy: 0.6, CandidateAccuracy: 0.6, ProjectFolds: 8, ImprovedFolds: 3}
			case "fold-rebinding":
				evidence.ShuffledEvaluation.Binding.Fold = "wrong-fold"
			case "missing-ablation":
				evidence.Evaluation.WithoutW3 = nil
				want = Unknown
			case "weak-grading":
				evidence.ShuffledEvaluation.Set = "weak"
			}
			got := Qualify(evidence)
			if got.Verdict != want || got.PromotionAuthorized {
				t.Fatalf("engineered %s control verdict=%s want=%s", kind, got.Verdict, want)
			}
		})
	}
}
