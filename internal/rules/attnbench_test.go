package rules

import (
	"os"
	"testing"

	"github.com/CommandemAI/commandem/internal/project"
)

// reasonBaseline is the measured per-reason precision/recall floor the fixture
// establishes. It is the REGRESSION GATE: a rules.Bucket change that makes a
// reason NOISIER (precision drops) or BLINDER (recall drops) below its baseline
// fails this test, forcing a look. A -1 baseline means the metric is undefined
// on this fixture (no firings / nothing relevant) and is not gated.
//
// These numbers are measured, not aspirational -- regenerate the doc
// (COMMANDEM_UPDATE_ATTENTION_DOC=1) whenever the fixture or the policy moves,
// and update these floors DELIBERATELY (with the reason recorded), never to
// paper over a real regression.
type prBaseline struct{ precision, recall float64 }

var reasonBaseline = map[Reason]prBaseline{
	ReasonApprovals:     {1.0, 1.0},
	ReasonStalled:       {1.0, 1.0},
	ReasonMonitorDown:   {1.0, 1.0},
	ReasonVulnCritical:  {1.0, 1.0},
	ReasonCodeScan:      {1.0, 1.0},
	ReasonLinks:         {1.0, 1.0},
	ReasonInstructions:  {1.0, 1.0},
	ReasonAgentPlan:     {1.0, 1.0},
	ReasonKilled:        {1.0, 1.0},
	ReasonReview:        {1.0, 1.0},
	ReasonError:         {1.0, 1.0},
	ReasonFailingChecks: {1.0, 1.0},
	// finished-run intentionally mixes a relevant and a noise case, so its
	// precision is BELOW 1.0 by construction -- it is the policy's softest
	// reason (urgency 45). The gate pins that it does not get WORSE.
	ReasonFinishedRun: {0.5, 1.0},
	ReasonCustom:      {1.0, 1.0},
}

// overallPrecisionFloor / overallRecallFloor gate the reason-agnostic
// attention quality. Precision is < 1.0 because the fixture deliberately
// includes a noise finished-run; recall is 1.0 (every relevant item surfaces).
const (
	overallPrecisionFloor = 0.90
	overallRecallFloor    = 1.0
)

// TestAttentionPrecision computes per-reason precision/recall over the labelled
// fixture against the REAL rules.Bucket/AttentionReason, gates each against its
// measured baseline, and (with COMMANDEM_UPDATE_ATTENTION_DOC=1) regenerates
// the attention precision note (internal).
func TestAttentionPrecision(t *testing.T) {
	rep := ScoreAttention(AttnCorpus)

	// Deterministic: the same fixture must always produce the same scores.
	rep2 := ScoreAttention(AttnCorpus)
	if rep.Overall != rep2.Overall {
		t.Fatalf("non-deterministic overall metric: %+v vs %+v", rep.Overall, rep2.Overall)
	}

	t.Logf("overall precision=%.3f recall=%.3f  falseAttention=%d/%d truNeg  cases=%d",
		rep.Overall.Precision(), rep.Overall.Recall(), rep.FalseAttention, rep.TrueNegatives, rep.NumCases)
	for _, r := range rep.OrderedReasons() {
		m := rep.ByReason[r]
		t.Logf("  %-15s TP=%d FP=%d FN=%d  precision=%s recall=%s",
			r, m.TP, m.FP, m.FN, pct(m.Precision()), pct(m.Recall()))
	}

	// A no-firing FalseAttention is the strongest sanity floor: NONE of the
	// healthy/active/parked true negatives may enter attention. A regression
	// here means the policy started flagging quiet projects.
	if rep.FalseAttention != 0 {
		for _, c := range AttnCorpus {
			if c.WantReason == ReasonNone && AttentionReason(c.Project) != ReasonNone {
				t.Errorf("TRUE NEGATIVE flagged: %q entered attention as %q (%s)",
					c.Name, AttentionReason(c.Project), c.Note)
			}
		}
	}

	// Per-reason regression gate.
	for _, r := range reasonOrder {
		m := rep.ByReason[r]
		base, ok := reasonBaseline[r]
		if !ok {
			continue
		}
		if p := m.Precision(); p >= 0 && base.precision >= 0 && p < base.precision-1e-9 {
			t.Errorf("reason %q precision regressed: %.3f < baseline %.3f (Bucket got noisier for this reason)",
				r, p, base.precision)
		}
		if rc := m.Recall(); rc >= 0 && base.recall >= 0 && rc < base.recall-1e-9 {
			t.Errorf("reason %q recall regressed: %.3f < baseline %.3f (Bucket got blinder for this reason)",
				r, rc, base.recall)
		}
	}

	// Overall gate.
	if p := rep.Overall.Precision(); p < overallPrecisionFloor-1e-9 {
		t.Errorf("overall attention precision %.3f below floor %.3f", p, overallPrecisionFloor)
	}
	if rc := rep.Overall.Recall(); rc < overallRecallFloor-1e-9 {
		t.Errorf("overall attention recall %.3f below floor %.3f", rc, overallRecallFloor)
	}

	// The fixture must actually exercise each reason it claims to (no all-zero
	// gated row silently passing).
	for r, base := range reasonBaseline {
		if base.precision < 0 && base.recall < 0 {
			continue
		}
		m := rep.ByReason[r]
		if m.TP+m.FP+m.FN == 0 {
			t.Errorf("reason %q has a baseline but no fixture case exercises it", r)
		}
	}

	if os.Getenv("COMMANDEM_UPDATE_ATTENTION_DOC") != "" {
		md := RenderAttnMarkdown(rep, AttnCorpus)
		if err := os.WriteFile("../../docs/attention-precision.md", []byte(md), 0o644); err != nil {
			t.Fatalf("write doc: %v", err)
		}
		t.Log("regenerated docs/attention-precision.md")
	}
}

// TestPrecisionRecallMath pins the metric helpers on KNOWN inputs -> KNOWN
// scores, independent of the fixture (so a fixture change can't mask a broken
// metric).
func TestPrecisionRecallMath(t *testing.T) {
	// 3 TP, 1 FP, 2 FN => precision 3/4 = 0.75, recall 3/5 = 0.6.
	m := Metric{TP: 3, FP: 1, FN: 2}
	if got := m.Precision(); got != 0.75 {
		t.Errorf("precision: got %v want 0.75", got)
	}
	if got := m.Recall(); got != 0.6 {
		t.Errorf("recall: got %v want 0.6", got)
	}
	// No firings => precision undefined (-1); nothing relevant => recall
	// undefined (-1).
	if got := (Metric{TP: 0, FP: 0}).Precision(); got != -1 {
		t.Errorf("undefined precision: got %v want -1", got)
	}
	if got := (Metric{TP: 0, FN: 0}).Recall(); got != -1 {
		t.Errorf("undefined recall: got %v want -1", got)
	}
	// Perfect: 5 TP, 0 FP, 0 FN => 1.0 / 1.0.
	perfect := Metric{TP: 5}
	if perfect.Precision() != 1.0 || perfect.Recall() != 1.0 {
		t.Errorf("perfect metric: got p=%v r=%v want 1/1", perfect.Precision(), perfect.Recall())
	}
}

// TestAttentionReasonMatchesBucket pins that AttentionReason attributes a
// reason IFF Bucket says attention -- the benchmark's reason attribution can
// never drift from the real bucket decision.
func TestAttentionReasonMatchesBucket(t *testing.T) {
	for _, c := range AttnCorpus {
		inAttention := Bucket(c.Project) == BucketAttention
		hasReason := AttentionReason(c.Project) != ReasonNone
		if inAttention != hasReason {
			t.Errorf("%q: Bucket==attention is %v but AttentionReason non-empty is %v",
				c.Name, inAttention, hasReason)
		}
	}
	// A truly empty project is quiet with no reason.
	if AttentionReason(project.Project{Name: "empty"}) != ReasonNone {
		t.Error("an empty project must have no attention reason")
	}
}
