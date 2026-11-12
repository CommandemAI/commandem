package codescan

// Case is one labelled corpus entry (see corpus_test.go). Want is the ground
// truth: whether Check(Path, Content) MUST report a finding for RuleID.
type Case struct {
	Name    string
	RuleID  string
	Path    string
	Content string
	Want    bool
	Note    string
}

// RuleMetric is precision/recall for one rule (or the overall aggregate),
// mirroring internal/rules' Metric shape (the attention-precision benchmark)
// so the doctrine reads the same across both measured surfaces.
type RuleMetric struct {
	RuleID         string
	TP, FP, FN, TN int
}

// Precision is TP/(TP+FP); -1 when undefined (the rule never fired in the
// corpus, so precision is not a measurement).
func (m RuleMetric) Precision() float64 {
	d := m.TP + m.FP
	if d == 0 {
		return -1
	}
	return float64(m.TP) / float64(d)
}

// Recall is TP/(TP+FN); -1 when undefined (nothing in the corpus wanted this
// rule to fire).
func (m RuleMetric) Recall() float64 {
	d := m.TP + m.FN
	if d == 0 {
		return -1
	}
	return float64(m.TP) / float64(d)
}

// Report is the whole-corpus scored result.
type Report struct {
	ByRule  map[string]*RuleMetric
	Overall RuleMetric
}

// OrderedRuleIDs returns the rule IDs that appear in the report (in Rules
// order), skipping a rule the corpus never exercised (TP+FP+FN+TN == 0) so a
// published table never shows a silent all-zero row.
func (rep Report) OrderedRuleIDs() []string {
	var out []string
	for _, r := range Rules {
		m := rep.ByRule[r.ID]
		if m == nil {
			continue
		}
		if m.TP+m.FP+m.FN+m.TN == 0 {
			continue
		}
		out = append(out, r.ID)
	}
	return out
}

// Run scores cases against checkWith(rules, ...) -- NOT the package-level
// Check -- so the SAME scoring machinery can measure both the real, shipped
// Rules (the published gate) and a deliberately mutated rule set (the
// precision-gate self-test in codescan_test.go), without ever mutating Rules
// itself. Deterministic; no I/O.
func Run(rules []Rule, cases []Case) Report {
	rep := Report{ByRule: map[string]*RuleMetric{}}
	for _, r := range rules {
		rep.ByRule[r.ID] = &RuleMetric{RuleID: r.ID}
	}
	for _, c := range cases {
		m := rep.ByRule[c.RuleID]
		if m == nil {
			// A corpus case naming a rule ID not in THIS rule set (e.g. scoring
			// a single mutated rule against the full corpus) is simply not
			// scorable here; skip rather than panic. The coverage test
			// (TestRuleCorpusCoverage) guards the real Rules set separately.
			continue
		}
		findings := checkWith(rules, c.Path, c.Content)
		got := hasRuleID(findings, c.RuleID)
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
	return rep
}

func hasRuleID(findings []Finding, ruleID string) bool {
	for _, f := range findings {
		if f.RuleID == ruleID {
			return true
		}
	}
	return false
}
