package wasteanalysis

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Regression gates (MEASURED, then pinned -- not aspired to), mirroring
// accuracy_test.go's discipline. See the cache hit rate detector accuracy note (internal)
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
// the cache hit rate detector accuracy note (internal).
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

// TestCacheTask_HitRateZeroContext covers hitRate's ctx==0 total-function
// floor (no hit or miss tokens recorded at all).
func TestCacheTask_HitRateZeroContext(t *testing.T) {
	task := cacheTask{turns: 0, hitTokens: 0, missTokens: 0}
	if got := task.hitRate(); got != 0 {
		t.Errorf("hitRate() with no context = %v, want 0", got)
	}
}

// TestCacheReport_CountsAndMetrics_DirectConstruction mirrors
// TestWasteReport_CountsAndMetrics_DirectConstruction for the cache
// detector's report math, independent of detection logic.
func TestCacheReport_CountsAndMetrics_DirectConstruction(t *testing.T) {
	rep := cacheReport{Outcomes: []cacheOutcome{
		{tp: true}, {tp: true},
		{tn: true},
		{fp: true},
		{fn: true},
	}}
	tp, tn, fp, fn := rep.counts()
	if tp != 2 || tn != 1 || fp != 1 || fn != 1 {
		t.Fatalf("counts() = tp=%d tn=%d fp=%d fn=%d, want 2,1,1,1", tp, tn, fp, fn)
	}
	if got, want := rep.Accuracy(), 3.0/5.0; got != want {
		t.Errorf("Accuracy() = %v, want %v", got, want)
	}
	if got, want := rep.Precision(), 2.0/3.0; got != want {
		t.Errorf("Precision() = %v, want %v", got, want)
	}
	if got, want := rep.Recall(), 2.0/3.0; got != want {
		t.Errorf("Recall() = %v, want %v", got, want)
	}
}

// TestCacheReport_ZeroDenominatorEdgeCases mirrors
// TestWasteReport_ZeroDenominatorEdgeCases for the cache detector.
func TestCacheReport_ZeroDenominatorEdgeCases(t *testing.T) {
	empty := cacheReport{}
	if got := empty.Accuracy(); got != 0 {
		t.Errorf("Accuracy() on an empty report = %v, want 0", got)
	}
	if got := empty.Precision(); got != 1 {
		t.Errorf("Precision() on an empty report = %v, want 1 (vacuous)", got)
	}
	if got := empty.Recall(); got != 1 {
		t.Errorf("Recall() on an empty report = %v, want 1 (vacuous)", got)
	}

	allTN := cacheReport{Outcomes: []cacheOutcome{{tn: true}, {tn: true}}}
	if got := allTN.Precision(); got != 1 {
		t.Errorf("Precision() on an all-TN report = %v, want 1 (tp+fp==0)", got)
	}
	if got := allTN.Recall(); got != 1 {
		t.Errorf("Recall() on an all-TN report = %v, want 1 (tp+fn==0)", got)
	}
	if got := allTN.Accuracy(); got != 1 {
		t.Errorf("Accuracy() on an all-TN report = %v, want 1", got)
	}
}

// sampleCacheCorpusAllOutcomes is a small, LOCAL corpus (distinct from the
// pinned cacheCorpus, which is never modified here) built to exercise every
// one of runCacheBenchmark's tp/tn/fp/fn branches, including a false
// negative -- the real cacheCorpus never produces one (its measured recall
// is 100%, per the cache hit rate detector accuracy note (internal)). The FN entry is
// labelled "wasteful" purely to construct a ground-truth mismatch (truth=
// true, detected=false, since its rate clears the floor) for this
// report-math test; it is not a claim about real waste.
func sampleCacheCorpusAllOutcomes() []cacheTask {
	return []cacheTask{
		{10, 5_000, 95_000, true, "TP: far below floor, correctly flagged"},
		{15, 85_000, 15_000, false, "TN: healthy rate, correctly not flagged"},
		{12, 30_000, 70_000, false, "FP: compaction-reset case the curve can't distinguish from real waste"},
		{10, 45_000, 55_000, true, "FN (test-only ground truth): rate clears the floor so the detector abstains, even though this entry is labelled wasteful"},
	}
}

func TestRunCacheBenchmark_ClassifiesAllFourOutcomes(t *testing.T) {
	rep := runCacheBenchmark(sampleCacheCorpusAllOutcomes())
	if len(rep.Outcomes) != 4 {
		t.Fatalf("expected 4 outcomes, got %d", len(rep.Outcomes))
	}
	want := []struct{ tp, tn, fp, fn bool }{
		{tp: true}, {tn: true}, {fp: true}, {fn: true},
	}
	for i, w := range want {
		o := rep.Outcomes[i]
		if o.tp != w.tp || o.tn != w.tn || o.fp != w.fp || o.fn != w.fn {
			t.Errorf("outcome %d = {tp:%v tn:%v fp:%v fn:%v}, want %+v", i, o.tp, o.tn, o.fp, o.fn, w)
		}
	}
}

// TestCacheHighConfidencePrecision_OutcomesNotCoveringCorpusCountsAsMisses
// mirrors the waste detector's equivalent coupling test: cacheReport's
// HighConfidencePrecision always rescans the PRODUCTION cacheCorpus and only
// uses its receiver's Outcomes to look up ground truth by position, so an
// empty report counts every real high-confidence finding a miss.
func TestCacheHighConfidencePrecision_OutcomesNotCoveringCorpusCountsAsMisses(t *testing.T) {
	p, n := (cacheReport{}).HighConfidencePrecision()
	if n == 0 {
		t.Fatal("expected the production cache corpus to contain high-confidence findings")
	}
	if p != 0 {
		t.Errorf("expected precision 0 when every lookup misses, got %v", p)
	}
}

// TestCacheHighConfidencePrecision_NoHighConfidenceFindingsInCorpus covers
// the vacuous n==0 branch by swapping the package-level cacheCorpus for the
// duration of the test (restored via t.Cleanup), since the pinned corpus
// always contains high-confidence findings by design.
func TestCacheHighConfidencePrecision_NoHighConfidenceFindingsInCorpus(t *testing.T) {
	saved := cacheCorpus
	t.Cleanup(func() { cacheCorpus = saved })
	cacheCorpus = []cacheTask{
		{8, 30_000, 70_000, true, "medium confidence only: below floor but not under a quarter of ideal"},
	}
	p, n := runCacheBenchmark(cacheCorpus).HighConfidencePrecision()
	if n != 0 {
		t.Fatalf("expected no high-confidence findings, got n=%d", n)
	}
	if p != 1 {
		t.Errorf("expected vacuous precision 1 when n=0, got %v", p)
	}
}

func TestRenderCacheDoc_OutputShape(t *testing.T) {
	rep := runCacheBenchmark(cacheCorpus)
	doc := renderCacheDoc(rep)

	tp, tn, fp, fn := rep.counts()
	wantConfusion := fmt.Sprintf("TP=%d TN=%d FP=%d FN=%d", tp, tn, fp, fn)
	if !strings.Contains(doc, wantConfusion) {
		t.Errorf("doc missing confusion line %q", wantConfusion)
	}
	if !strings.Contains(doc, fmt.Sprintf("Accuracy: %.1f%%", rep.Accuracy()*100)) {
		t.Error("doc missing the formatted accuracy headline")
	}
	hcp, hcn := rep.HighConfidencePrecision()
	if hcn == 0 {
		t.Fatal("expected the production cache corpus to have high-confidence findings for this assertion")
	}
	if !strings.Contains(doc, fmt.Sprintf("precision: %.1f%%** over %d finding(s)", hcp*100, hcn)) {
		t.Error("doc missing the high-confidence precision line")
	}
	if !strings.Contains(doc, "| TP |") {
		t.Error("doc missing a TP row in the per-case table")
	}
	if !strings.Contains(doc, "**FP**") {
		t.Error("doc missing a FP row in the per-case table")
	}
}

// TestRenderCacheDoc_NoHighConfidenceFindings covers the "no high-confidence
// findings" else-branch via the same package-level swap technique.
func TestRenderCacheDoc_NoHighConfidenceFindings(t *testing.T) {
	saved := cacheCorpus
	t.Cleanup(func() { cacheCorpus = saved })
	cacheCorpus = []cacheTask{
		{8, 30_000, 70_000, true, "medium confidence only"},
	}
	doc := renderCacheDoc(runCacheBenchmark(cacheCorpus))
	if !strings.Contains(doc, "no high-confidence findings in the corpus") {
		t.Error("doc missing the no-high-confidence-findings message")
	}
}

// TestRenderCacheDoc_IncludesFalseNegativeMarker covers the per-case
// table's "**FN**" switch arm, which the real cacheCorpus never exercises
// (its measured recall is 100%, so it has no FN rows).
func TestRenderCacheDoc_IncludesFalseNegativeMarker(t *testing.T) {
	doc := renderCacheDoc(runCacheBenchmark(sampleCacheCorpusAllOutcomes()))
	if !strings.Contains(doc, "**FN**") {
		t.Error("doc missing a FN row in the per-case table")
	}
}
