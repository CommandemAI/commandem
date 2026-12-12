package claudemdaudit

import (
	"os"
	"path/filepath"
)

// Case is one labelled precision-corpus entry (the "scored evals not
// vibes" doctrine, CLAUDE.md), mirroring internal/codescan's Corpus/Case
// shape. Category names the finding check it exercises ("stale_path",
// "dead_link", or "contradiction" -- the three fuzzy-matching heuristics
// Mission 840's follow-up asked to be measured; commands/secrets/
// size_budget/missing_sections are structural/deterministic, not in
// scope). Want is the ground truth: whether Audit(workingDir, Content)
// SHOULD produce a finding for Category. Files are written into a fresh
// temp dir before each case runs, so a stale_path/dead_link case can
// assert against a real (or deliberately absent) file.
type Case struct {
	Name     string
	Category string
	Want     bool
	Files    map[string]string
	Content  string
	Note     string
	// AuditDir, when set, is a subdirectory (relative to the case's temp
	// root, where Files are written) that Audit is actually run FROM --
	// distinct from where Files live. This represents a real, repeatedly
	// observed class: content correct relative to a project's PRIMARY
	// checkout, graded from a git-worktree copy living at a different
	// directory depth (see the dead_link/negative-worktree-depth case).
	AuditDir string
}

// Metric is precision/recall for one category (or the overall aggregate),
// mirroring internal/codescan's RuleMetric.
type Metric struct {
	Category       string
	TP, FP, FN, TN int
}

func (m Metric) Precision() float64 {
	d := m.TP + m.FP
	if d == 0 {
		return -1
	}
	return float64(m.TP) / float64(d)
}

func (m Metric) Recall() float64 {
	d := m.TP + m.FN
	if d == 0 {
		return -1
	}
	return float64(m.TP) / float64(d)
}

// Report is the whole-corpus scored result.
type PrecisionReport struct {
	ByCategory map[string]*Metric
	Overall    Metric
}

// categories is the fixed, ordered set this benchmark measures.
var categories = []string{"stale_path", "dead_link", "contradiction"}

// informationalCategories are the categories currently demoted from
// scoring in Audit (see its doc comment) because they measured below the
// precision floor. Kept here, not hardcoded in the render template, so
// the published doc and a future promotion-back-to-scored stay in lockstep
// with Audit's actual behavior rather than silently drifting apart.
var informationalCategories = map[string]bool{
	"stale_path":    true,
	"dead_link":     true,
	"contradiction": true,
}

// precisionFloors is the per-category regression gate (the codescan
// precedent, generalized to per-category floors since the categories here
// measure very differently -- set from each category's OWN measured
// baseline in the claudemd quality precision note (internal), never from a shared
// target). A floor protects against a FUTURE regression; it does not
// retroactively excuse today's number -- a category already below 80% and
// Informational still has its own floor, so a further drop is still
// caught and still visible in the published table.
// Measured baseline (see the claudemd quality precision note (internal),
// TestClaudemdQualityPrecision's -v output): stale_path 7.1% (TP=1 FP=13),
// dead_link 50.0% (TP=1 FP=1), contradiction 25.0% (TP=1 FP=3). Floors sit
// a small margin below each so float rounding never flakes the gate on an
// unchanged corpus, while a real further drop (e.g. a new FP class) still
// fails it.
var precisionFloors = map[string]float64{
	"stale_path":    0.05,
	"dead_link":     0.45,
	"contradiction": 0.20,
}

// RunCorpus scores cases against the REAL, shipped Audit (unlike
// codescan's injectable rule set, there is nothing to mutate here --
// Audit's heuristics are fixed functions, not data -- so this always
// measures the shipped behavior). Each case gets its own temp dir so
// stale_path/dead_link existence checks run against real files.
func RunCorpus(cases []Case) (PrecisionReport, error) {
	rep := PrecisionReport{ByCategory: map[string]*Metric{}}
	for _, cat := range categories {
		rep.ByCategory[cat] = &Metric{Category: cat}
	}
	for _, c := range cases {
		dir, err := os.MkdirTemp("", "claudemdaudit-corpus-*")
		if err != nil {
			return rep, err
		}
		for rel, content := range c.Files {
			full := filepath.Join(dir, rel)
			if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
				os.RemoveAll(dir)
				return rep, err
			}
			if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
				os.RemoveAll(dir)
				return rep, err
			}
		}
		auditDir := dir
		if c.AuditDir != "" {
			auditDir = filepath.Join(dir, c.AuditDir)
		}
		report := Audit(auditDir, c.Content)
		os.RemoveAll(dir)

		got := false
		for _, f := range report.Findings {
			if f.Check == c.Category {
				got = true
				break
			}
		}
		m := rep.ByCategory[c.Category]
		if m == nil {
			continue // a case naming an unknown category; coverage test catches this
		}
		switch {
		case c.Want && got:
			m.TP++
			rep.Overall.TP++
		case c.Want && !got:
			m.FN++
			rep.Overall.FN++
		case !c.Want && got:
			m.FP++
			rep.Overall.FP++
		default:
			m.TN++
			rep.Overall.TN++
		}
	}
	return rep, nil
}

// OrderedCategories returns categories in Categories order, skipping one
// the corpus never exercised.
func (rep PrecisionReport) OrderedCategories() []string {
	var out []string
	for _, cat := range categories {
		m := rep.ByCategory[cat]
		if m == nil || m.TP+m.FP+m.FN+m.TN == 0 {
			continue
		}
		out = append(out, cat)
	}
	return out
}
