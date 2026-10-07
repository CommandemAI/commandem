package wasteanalysis

import (
	"os"
	"path/filepath"
	"testing"
)

// Regression gates (MEASURED, then pinned -- not aspired to), mirroring
// accuracy_test.go's discipline. See docs/cache-hit-rate-detector-accuracy.md
// for the full table. Floors sit below the measured baseline with headroom so
// a benign shift does not flake; a real drop trips them.
const (
	// cacheAccuracyFloor: fraction of corpus rows classified correctly.
	// Measured 92.3%.
	cacheAccuracyFloor = 0.80

	// cachePrecisionFloor: OVERALL precision (both confidences). Measured
	// 83.3%; the one documented compaction false positive keeps it below
	// 1.0 on purpose.
	cachePrecisionFloor = 0.70

	// cacheRecallFloor: of real-waste sessions, the fraction caught.
	// Measured 100.0%.
	cacheRecallFloor = 0.80
)

// cacheHighConfPrecisionFloorGate is the package-level cacheHighConfPrecisionFloor
// (also cited by renderCacheDoc) so the gate, the shipped default, and the
// published rationale all reference one number.
const cacheHighConfPrecisionFloorGate = cacheHighConfPrecisionFloor

// TestCacheHitRateAccuracy is the Mission 673.6 benchmark: it drives the REAL,
// merged detector (Analyze over a synthetic tokens.Report) across the
// labelled corpus, computes precision/recall/accuracy against HUMAN ground
// truth, and gates them. It calls no model and touches no network. With
// COMMANDEM_UPDATE_CACHE_DOC=1 it regenerates
// docs/cache-hit-rate-detector-accuracy.md.
func TestCacheHitRateAccuracy(t *testing.T) {
	rep := runCacheBenchmark(cacheCorpus)

	// Determinism: the same corpus must always produce the same numbers.
	rep2 := runCacheBenchmark(cacheCorpus)
	if rep.Accuracy() != rep2.Accuracy() || rep.Precision() != rep2.Precision() || rep.Recall() != rep2.Recall() {
		t.Fatalf("non-deterministic benchmark: acc %.3f/%.3f prec %.3f/%.3f rec %.3f/%.3f",
			rep.Accuracy(), rep2.Accuracy(), rep.Precision(), rep2.Precision(), rep.Recall(), rep2.Recall())
	}

	// The corpus must actually exercise discrimination: real-waste cases (so
	// recall is meaningful), non-waste cases (so precision is), AND at least
	// two INSUFFICIENT-TURNS abstain controls (a session too short to judge,
	// which a detector lacking the abstain guard would flag at any hit rate) --
	// otherwise the abstain behavior is unfalsifiable.
	var truth, nonTruth, abstainControls int
	for _, o := range rep.Outcomes {
		if o.truthFlag {
			truth++
		} else {
			nonTruth++
		}
		if o.task.turns < minTurnsForCacheJudgment {
			abstainControls++
		}
	}
	if truth < 3 || nonTruth < 3 {
		t.Fatalf("corpus must span both classes; got %d waste, %d non-waste", truth, nonTruth)
	}
	if abstainControls < 2 {
		t.Fatalf("corpus must include insufficient-turns abstain controls; got %d", abstainControls)
	}

	hcp, hcn := rep.HighConfidencePrecision()
	tp, tn, fp, fn := rep.counts()
	t.Logf("MEASURED cache detector: accuracy=%.1f%% precision=%.1f%% recall=%.1f%% (TP=%d TN=%d FP=%d FN=%d)",
		rep.Accuracy()*100, rep.Precision()*100, rep.Recall()*100, tp, tn, fp, fn)
	t.Logf("HIGH-CONFIDENCE (<%.0f%% of ideal) precision=%.1f%% over %d finding(s)", lowCacheHitRateHighConfFraction*100, hcp*100, hcn)
	for _, o := range rep.Outcomes {
		if o.fp {
			t.Logf("  FALSE POSITIVE: turns=%d hitRate=%.1f%% -- %s", o.task.turns, o.task.hitRate()*100, o.task.note)
		}
		if o.fn {
			t.Logf("  FALSE NEGATIVE: turns=%d hitRate=%.1f%% -- %s", o.task.turns, o.task.hitRate()*100, o.task.note)
		}
	}

	// Regenerate the published doc on request (before the gates, so a failing
	// gate still refreshes the table for inspection).
	if os.Getenv("COMMANDEM_UPDATE_CACHE_DOC") == "1" {
		path := filepath.Join("..", "..", "docs", "cache-hit-rate-detector-accuracy.md")
		if err := os.WriteFile(path, []byte(renderCacheDoc(rep)), 0o644); err != nil {
			t.Fatalf("write doc: %v", err)
		}
		t.Logf("regenerated %s", path)
	}

	// --- regression gates ---
	if rep.Accuracy() < cacheAccuracyFloor {
		t.Errorf("accuracy %.3f below floor %.3f", rep.Accuracy(), cacheAccuracyFloor)
	}
	if rep.Precision() < cachePrecisionFloor {
		t.Errorf("precision %.3f below floor %.3f -- the detector is over-flagging", rep.Precision(), cachePrecisionFloor)
	}
	if rep.Recall() < cacheRecallFloor {
		t.Errorf("recall %.3f below floor %.3f -- the detector is missing real waste", rep.Recall(), cacheRecallFloor)
	}
	if hcn > 0 && hcp < cacheHighConfPrecisionFloorGate {
		t.Errorf("high-confidence precision %.3f below floor %.3f", hcp, cacheHighConfPrecisionFloorGate)
	}
}
