package wasteanalysis

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Regression gates (MEASURED, then pinned -- not aspired to). See
// the waste detector accuracy note (internal) for the full table + interpretation. The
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
// regenerates the waste detector accuracy note (internal).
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

// TestWasteReport_CountsAndMetrics_DirectConstruction exercises counts()/
// Accuracy()/Precision()/Recall() directly against known TP/TN/FP/FN values,
// independent of the detector -- this is REPORT MATH, not detection logic
// (detection logic is TestWasteAccuracy's job). Hand-computed expectations:
// 5 outcomes, 2 TP + 1 TN correct => accuracy 3/5; precision TP/(TP+FP) =
// 2/3; recall TP/(TP+FN) = 2/3.
func TestWasteReport_CountsAndMetrics_DirectConstruction(t *testing.T) {
	rep := wasteReport{Outcomes: []wasteOutcome{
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

// TestWasteReport_ZeroDenominatorEdgeCases covers Accuracy/Precision/Recall's
// vacuous-truth branches: an empty report, and a report with no flagged and
// no real-waste outcomes at all.
func TestWasteReport_ZeroDenominatorEdgeCases(t *testing.T) {
	empty := wasteReport{}
	if got := empty.Accuracy(); got != 0 {
		t.Errorf("Accuracy() on an empty report = %v, want 0", got)
	}
	if got := empty.Precision(); got != 1 {
		t.Errorf("Precision() on an empty report = %v, want 1 (vacuous)", got)
	}
	if got := empty.Recall(); got != 1 {
		t.Errorf("Recall() on an empty report = %v, want 1 (vacuous)", got)
	}

	allTN := wasteReport{Outcomes: []wasteOutcome{{tn: true}, {tn: true}}}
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

// sampleWasteCorpusAllOutcomes is a small, LOCAL corpus (distinct from the
// pinned wasteCorpus, which is never modified here) built to exercise every
// one of runWasteBenchmark's tp/tn/fp/fn classification branches, including
// a false negative -- the real wasteCorpus never produces one (its measured
// recall is 100%, per the waste detector accuracy note (internal)). The FN entry
// deliberately mislabels the SAME hard-task prompt used for the TN entry
// with a contrived "low" warrant, purely to construct a ground-truth
// mismatch (truth=true, detected=false) for this report-math test; it is
// not a claim about real waste.
func sampleWasteCorpusAllOutcomes() []wasteTask {
	return []wasteTask{
		{"fix the typo in the readme", "Opus", "low", "TP: real overspend, correctly flagged"},
		{"refactor the snapshot pipeline to cache per-source results", "Opus", "high", "TN: matches, correctly not flagged"},
		{"add a confirmation prompt before deleting a project", "Sonnet", "medium", "FP: cheap-bias scorer flags an appropriate Sonnet run"},
		{"refactor the snapshot pipeline to cache per-source results", "Opus", "low", "FN (test-only ground truth): the task reads as hard so the detector does not flag it, even though this entry's contrived warrant calls it overspend"},
	}
}

func TestRunWasteBenchmark_ClassifiesAllFourOutcomes(t *testing.T) {
	rep := runWasteBenchmark(sampleWasteCorpusAllOutcomes())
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

// TestHighConfidencePrecision_OutcomesNotCoveringCorpusCountsAsMisses
// documents a real coupling in HighConfidencePrecision: it always rescans
// the PRODUCTION wasteCorpus via Analyze, and only uses its receiver's
// Outcomes to look up ground truth BY POSITION. The one production call
// site (TestWasteAccuracy, via runWasteBenchmark(wasteCorpus)) always keeps
// those positions aligned, so this is not a live bug -- but an empty report
// has no byKey entries, so every real gap>=2 finding looks up as a miss and
// is counted a false positive.
func TestHighConfidencePrecision_OutcomesNotCoveringCorpusCountsAsMisses(t *testing.T) {
	p, n := (wasteReport{}).HighConfidencePrecision()
	if n == 0 {
		t.Fatal("expected the production corpus to contain gap>=2 findings")
	}
	if p != 0 {
		t.Errorf("expected precision 0 when every lookup misses, got %v", p)
	}
}

// TestHighConfidencePrecision_NoGapTwoFindingsInCorpus covers the vacuous
// n==0 branch. Reaching it requires the PRODUCTION wasteCorpus itself to
// have zero gap>=2 findings, which the pinned corpus (by design) never does
// -- so this swaps the package-level wasteCorpus for the duration of the
// test (restored via t.Cleanup; no other test runs concurrently with this
// one, none here use t.Parallel) rather than ever touching the pinned data.
func TestHighConfidencePrecision_NoGapTwoFindingsInCorpus(t *testing.T) {
	saved := wasteCorpus
	t.Cleanup(func() { wasteCorpus = saved })
	wasteCorpus = []wasteTask{
		{"add a confirmation prompt before deleting a project", "Sonnet", "medium", "gap-1 only: no gap>=2 findings in this corpus"},
	}
	p, n := runWasteBenchmark(wasteCorpus).HighConfidencePrecision()
	if n != 0 {
		t.Fatalf("expected no gap>=2 findings, got n=%d", n)
	}
	if p != 1 {
		t.Errorf("expected vacuous precision 1 when n=0, got %v", p)
	}
}

func TestRenderDoc_OutputShape(t *testing.T) {
	rep := runWasteBenchmark(wasteCorpus)
	doc := renderDoc(rep)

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
		t.Fatal("expected the production corpus to have gap>=2 findings for this assertion")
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
	// A prompt over 56 chars is truncated to its first 53 chars plus "...".
	long := "Caveat: The messages below were generated by the user while running local commands. DO NOT respond to these"
	truncated := long[:53] + "..."
	if !strings.Contains(doc, truncated) {
		t.Error("doc did not truncate the long corpus prompt as expected")
	}
	if strings.Contains(doc, long) {
		t.Error("doc contains the full, untruncated long prompt")
	}
}

// TestRenderDoc_NoHighConfidenceFindings covers the "no gap-2 findings"
// else-branch. Like TestHighConfidencePrecision_NoGapTwoFindingsInCorpus,
// reaching it requires swapping the package-level wasteCorpus (restored via
// t.Cleanup), since renderDoc's HighConfidencePrecision call always rescans
// that global regardless of which report is passed in.
func TestRenderDoc_NoHighConfidenceFindings(t *testing.T) {
	saved := wasteCorpus
	t.Cleanup(func() { wasteCorpus = saved })
	wasteCorpus = []wasteTask{
		{"add a confirmation prompt before deleting a project", "Sonnet", "medium", "gap-1 only"},
	}
	doc := renderDoc(runWasteBenchmark(wasteCorpus))
	if !strings.Contains(doc, "no gap-2 findings in the corpus") {
		t.Error("doc missing the no-gap-2-findings message")
	}
}

// TestRenderDoc_IncludesFalseNegativeMarker covers the per-case table's
// "**FN**" switch arm, which the real wasteCorpus never exercises (its
// measured recall is 100%, so it has no FN rows).
func TestRenderDoc_IncludesFalseNegativeMarker(t *testing.T) {
	doc := renderDoc(runWasteBenchmark(sampleWasteCorpusAllOutcomes()))
	if !strings.Contains(doc, "**FN**") {
		t.Error("doc missing a FN row in the per-case table")
	}
}
