package claudemdaudit

import (
	"fmt"
	"os"
	"testing"
)

// TestCorpusCoverage asserts every category has at least one Want=true and
// one Want=false case (mirrors internal/codescan's TestRuleCorpusCoverage):
// a category can't ship measured on only one side of the question.
func TestCorpusCoverage(t *testing.T) {
	validCats := map[string]bool{}
	for _, c := range categories {
		validCats[c] = true
	}
	hasPositive := map[string]bool{}
	hasNegative := map[string]bool{}
	for _, c := range Corpus {
		if !validCats[c.Category] {
			t.Errorf("corpus case %q names unknown category %q", c.Name, c.Category)
			continue
		}
		if c.Content == "" {
			t.Errorf("corpus case %q has empty Content", c.Name)
		}
		if c.Note == "" {
			t.Errorf("corpus case %q has no Note (every case must state the criterion it represents)", c.Name)
		}
		if c.Want {
			hasPositive[c.Category] = true
		} else {
			hasNegative[c.Category] = true
		}
	}
	for _, cat := range categories {
		if !hasPositive[cat] {
			t.Errorf("category %q has no TRUE-POSITIVE case in Corpus -- recall is unmeasured", cat)
		}
		if !hasNegative[cat] {
			t.Errorf("category %q has no FALSE-POSITIVE case in Corpus -- precision is unmeasured", cat)
		}
	}
}

// checkCategoryGate is the pure decision TestClaudemdQualityPrecision
// applies per category: does precision clear its own regression floor,
// and -- the owner's "demote rather than tune to pass" rule -- if
// precision is below 80%, is the category actually marked Informational
// (excluded from Score/Grade)? Returns a non-empty failure reason, or ""
// when the category is in good standing. Extracted to a pure function so
// TestPrecisionGateCatchesRegression can drive it directly with synthetic
// inputs, without needing a real precision regression to exist.
func checkCategoryGate(category string, precision, floor float64, informational bool) string {
	if precision >= 0 && precision < floor-1e-9 {
		return fmt.Sprintf("category %q precision %.3f below its own regression floor %.3f", category, precision, floor)
	}
	if precision >= 0 && precision < 0.80-1e-9 && !informational {
		return fmt.Sprintf("category %q measures %.1f%% precision (< 80%%) but is NOT marked Informational -- demote it in Audit rather than let it count toward Grade", category, precision*100)
	}
	return ""
}

// TestClaudemdQualityPrecision is the measured gate (CLAUDE.md's "scored
// evals not vibes" standing directive): scores the real, shipped Audit
// against Corpus and fails if any category's precision drops below its
// floor, or if a sub-80%-precision category isn't marked Informational.
// With COMMANDEM_UPDATE_CLAUDEMD_PRECISION_DOC=1 it regenerates
// docs/claudemd-quality-precision.md.
func TestClaudemdQualityPrecision(t *testing.T) {
	rep, err := RunCorpus(Corpus)
	if err != nil {
		t.Fatalf("RunCorpus: %v", err)
	}

	t.Logf("MEASURED overall precision=%s recall=%s (TP=%d FP=%d FN=%d)",
		pctStr(rep.Overall.Precision()), pctStr(rep.Overall.Recall()),
		rep.Overall.TP, rep.Overall.FP, rep.Overall.FN)

	for _, cat := range rep.OrderedCategories() {
		m := rep.ByCategory[cat]
		t.Logf("  %-14s TP=%d FP=%d FN=%d  precision=%s recall=%s  informational=%v",
			cat, m.TP, m.FP, m.FN, pctStr(m.Precision()), pctStr(m.Recall()), informationalCategories[cat])

		floor, ok := precisionFloors[cat]
		if !ok {
			t.Errorf("category %q has no entry in precisionFloors", cat)
			continue
		}
		if reason := checkCategoryGate(cat, m.Precision(), floor, informationalCategories[cat]); reason != "" {
			t.Error(reason)
		}
	}

	if rep.Overall.TP == 0 {
		t.Fatal("corpus produced zero true positives -- the benchmark is inert")
	}

	if os.Getenv("COMMANDEM_UPDATE_CLAUDEMD_PRECISION_DOC") != "" {
		md := RenderMarkdown(rep)
		if err := os.WriteFile("../../docs/claudemd-quality-precision.md", []byte(md), 0o644); err != nil {
			t.Fatalf("write doc: %v", err)
		}
		t.Log("regenerated docs/claudemd-quality-precision.md")
	}
}

// TestPrecisionGateCatchesRegression is the project's "a guard never seen
// red is not known to work" directive, made concrete for checkCategoryGate
// (the pure decision the real gate applies): a precision drop below a
// category's own floor must fail, and a sub-80% category left marked
// scored (not Informational) must ALSO fail -- the exact mistake the
// owner's "demote rather than tune to pass" instruction guards against.
func TestPrecisionGateCatchesRegression(t *testing.T) {
	cases := []struct {
		name          string
		precision     float64
		floor         float64
		informational bool
		wantFail      bool
	}{
		{"healthy informational category", 0.10, 0.0, true, false},
		{"healthy scored category above 80%", 0.95, 0.90, false, false},
		{"regression below its own floor", 0.05, 0.15, true, true},
		{"sub-80% left scored instead of demoted", 0.60, 0.0, false, true},
		{"undefined precision (never fired) is not a failure", -1, 0.0, false, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			reason := checkCategoryGate("test_category", c.precision, c.floor, c.informational)
			if c.wantFail && reason == "" {
				t.Error("expected checkCategoryGate to fail, got no reason")
			}
			if !c.wantFail && reason != "" {
				t.Errorf("expected checkCategoryGate to pass, got reason: %s", reason)
			}
		})
	}
}
