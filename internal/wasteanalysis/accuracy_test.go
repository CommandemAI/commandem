package wasteanalysis

import (
	"os"
	"path/filepath"
	"testing"
)

// Regression gates (MEASURED, then pinned -- not aspired to). See
// docs/waste-detector-accuracy.md for the full table + interpretation. The
// floors sit below the measured baseline with headroom so a benign shift does
// not flake; a real DROP (the detector getting noisier or blinder) trips them.
//
// THE HEADLINE FINDING, recorded honestly: on this corpus the detector's
// OVERALL precision is only ~69% -- it over-flags where the shipped complexity
// scorer under-rates a task (two single-symptom diagnoses it tiers "moderate",
// plus the documented cheap-bias contained-feature cases). But its
// HIGH-CONFIDENCE subset (gap>=2, i.e. Opus on a low-band task) is 100% precise.
// That measured split is WHY `commandem waste` surfaces only high-confidence
// findings by default and gates the medium-confidence ones behind `--all` with
// a caveat -- the measurement drove the shipped default, per the task's "ship
// opt-in if it doesn't clear a sane floor" instruction.
const (
	// wasteAccuracyFloor: fraction of corpus rows classified correctly.
	// Measured 81.0%.
	wasteAccuracyFloor = 0.75

	// wastePrecisionFloor: OVERALL precision (both confidences) -- a worsening
	// guard on the known-noisy full surface, NOT the default surface's bar.
	// Measured 69.2%; the cheap-bias / scorer-coarseness false positives keep it
	// well below 1.0 on purpose, and the floor guards against it getting worse.
	wastePrecisionFloor = 0.60

	// wasteRecallFloor: of real-waste sessions, the fraction caught. Measured
	// 100%.
	wasteRecallFloor = 0.85
)

// wasteHighConfPrecisionFloor is the DEFAULT surface's quality bar. It is the
// package-level highConfPrecisionFloor (also cited by renderDoc) so the gate,
// the shipped default, and the published rationale all reference one number.
const wasteHighConfPrecisionFloor = highConfPrecisionFloor

// TestWasteAccuracy is the Mission 673.4 benchmark: it drives the REAL detector
// (Analyze over a synthetic tokens.Report) across the labelled corpus, computes
// precision/recall/accuracy against HUMAN ground truth, and gates them. It
// calls no model and touches no network. With COMMANDEM_UPDATE_WASTE_DOC=1 it
// regenerates docs/waste-detector-accuracy.md.
func TestWasteAccuracy(t *testing.T) {
	rep := runWasteBenchmark(wasteCorpus)

	// Determinism: the same corpus must always produce the same numbers.
	rep2 := runWasteBenchmark(wasteCorpus)
	if rep.Accuracy() != rep2.Accuracy() || rep.Precision() != rep2.Precision() || rep.Recall() != rep2.Recall() {
		t.Fatalf("non-deterministic benchmark: acc %.3f/%.3f prec %.3f/%.3f rec %.3f/%.3f",
			rep.Accuracy(), rep2.Accuracy(), rep.Precision(), rep2.Precision(), rep.Recall(), rep2.Recall())
	}

	// The corpus must actually exercise discrimination: it needs real-waste
	// cases (so recall is meaningful), non-waste cases (so precision is), AND
	// at least one UNDERSPEND control (hard work on a cheap model) that MUST NOT
	// flag -- otherwise the regret number is unfalsifiable.
	var truth, nonTruth, underspendControls int
	for _, o := range rep.Outcomes {
		if o.truthFlag {
			truth++
		} else {
			nonTruth++
		}
		// An underspend case: rankable, not ground-truth waste, and the actual
		// family is BELOW the warranted one.
		if o.rankable && !o.truthFlag && claudeFamilyRank(o.task.actual) < familyRankForTier(o.task.warrantTier) {
			underspendControls++
		}
	}
	if truth < 3 || nonTruth < 3 {
		t.Fatalf("corpus must span both classes; got %d waste, %d non-waste", truth, nonTruth)
	}
	if underspendControls < 2 {
		t.Fatalf("corpus must include underspend discrimination controls; got %d", underspendControls)
	}

	hcp, hcn := rep.HighConfidencePrecision()
	tp, tn, fp, fn := rep.counts()
	t.Logf("MEASURED waste detector: accuracy=%.1f%% precision=%.1f%% recall=%.1f%% (TP=%d TN=%d FP=%d FN=%d)",
		rep.Accuracy()*100, rep.Precision()*100, rep.Recall()*100, tp, tn, fp, fn)
	t.Logf("HIGH-CONFIDENCE (gap>=2) precision=%.1f%% over %d finding(s)", hcp*100, hcn)
	for _, o := range rep.Outcomes {
		if o.fp {
			t.Logf("  FALSE POSITIVE: %q (actual=%s warrant=%s) -- %s", o.task.prompt, o.task.actual, o.task.warrantTier, o.task.note)
		}
		if o.fn {
			t.Logf("  FALSE NEGATIVE: %q (actual=%s warrant=%s) -- %s", o.task.prompt, o.task.actual, o.task.warrantTier, o.task.note)
		}
	}

	// Regenerate the published doc on request (before the gates, so a failing
	// gate still refreshes the table for inspection).
	if os.Getenv("COMMANDEM_UPDATE_WASTE_DOC") == "1" {
		path := filepath.Join("..", "..", "docs", "waste-detector-accuracy.md")
		if err := os.WriteFile(path, []byte(renderDoc(rep)), 0o644); err != nil {
			t.Fatalf("write doc: %v", err)
		}
		t.Logf("regenerated %s", path)
	}

	// --- regression gates ---
	if rep.Accuracy() < wasteAccuracyFloor {
		t.Errorf("accuracy %.3f below floor %.3f", rep.Accuracy(), wasteAccuracyFloor)
	}
	if rep.Precision() < wastePrecisionFloor {
		t.Errorf("precision %.3f below floor %.3f -- the detector is over-flagging", rep.Precision(), wastePrecisionFloor)
	}
	if rep.Recall() < wasteRecallFloor {
		t.Errorf("recall %.3f below floor %.3f -- the detector is missing real waste", rep.Recall(), wasteRecallFloor)
	}
	if hcn > 0 && hcp < wasteHighConfPrecisionFloor {
		t.Errorf("high-confidence precision %.3f below floor %.3f", hcp, wasteHighConfPrecisionFloor)
	}
}
