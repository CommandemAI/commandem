package codescan

import (
	"os"
	"regexp"
	"testing"
)

// precisionFloor / recallFloor are the regression gate for EVERY rule in the
// shipped Rules set, scored against Corpus. The corpus is hand-built and
// SMALL ON PURPOSE (a controlled discriminability test, see the package doc
// in render.go) so a perfect score is the expected, gated bar -- if a rule
// can't tell its own true positive from its own documented look-alike, the
// rule itself needs fixing before it ships, not the threshold loosened.
const (
	precisionFloor = 1.0
	recallFloor    = 1.0
)

// TestRuleCorpusCoverage asserts every rule in the frozen Rules set has at
// least one TRUE-POSITIVE (Want=true) and one LOOK-ALIKE FALSE-POSITIVE
// (Want=false) case in Corpus, so a rule can never ship unmeasured (mirrors
// internal/redteam's "every technique has cases" discipline). It also
// asserts the reverse: every corpus case names a real rule ID (catches a
// typo'd RuleID silently scoring as a no-op).
func TestRuleCorpusCoverage(t *testing.T) {
	validIDs := map[string]bool{}
	for _, r := range Rules {
		if validIDs[r.ID] {
			t.Fatalf("duplicate rule ID %q -- IDs must be unique and stable", r.ID)
		}
		validIDs[r.ID] = true
	}

	hasPositive := map[string]bool{}
	hasNegative := map[string]bool{}
	for _, c := range Corpus {
		if !validIDs[c.RuleID] {
			t.Errorf("corpus case %q names unknown rule ID %q", c.Name, c.RuleID)
			continue
		}
		if c.Content == "" {
			t.Errorf("corpus case %q has empty Content", c.Name)
		}
		if c.Want {
			hasPositive[c.RuleID] = true
		} else {
			hasNegative[c.RuleID] = true
		}
	}

	for _, r := range Rules {
		if !hasPositive[r.ID] {
			t.Errorf("rule %q has no TRUE-POSITIVE case in Corpus -- every rule must ship measured", r.ID)
		}
		if !hasNegative[r.ID] {
			t.Errorf("rule %q has no LOOK-ALIKE FALSE-POSITIVE case in Corpus -- precision is unmeasured", r.ID)
		}
	}
}

// TestCodeScanPrecision is the measured gate (CLAUDE.md's "scored evals not
// vibes" standing directive): scores the REAL, shipped Rules against Corpus
// and fails if any rule's precision or recall drops below its floor. With
// COMMANDEM_UPDATE_CODESCAN_DOC=1 it regenerates
// the code content security precision note (internal).
func TestCodeScanPrecision(t *testing.T) {
	rep := Run(Rules, Corpus)

	// Deterministic: the same corpus must always score the same.
	rep2 := Run(Rules, Corpus)
	if rep.Overall != rep2.Overall {
		t.Fatalf("non-deterministic scoring: %+v vs %+v", rep.Overall, rep2.Overall)
	}

	t.Logf("MEASURED overall precision=%s recall=%s (TP=%d FP=%d FN=%d)",
		pctStr(rep.Overall.Precision()), pctStr(rep.Overall.Recall()),
		rep.Overall.TP, rep.Overall.FP, rep.Overall.FN)

	for _, id := range rep.OrderedRuleIDs() {
		m := rep.ByRule[id]
		t.Logf("  %-32s TP=%d FP=%d FN=%d  precision=%s recall=%s",
			id, m.TP, m.FP, m.FN, pctStr(m.Precision()), pctStr(m.Recall()))

		if p := m.Precision(); p >= 0 && p < precisionFloor-1e-9 {
			t.Errorf("rule %q precision %.3f below floor %.3f -- it fired on a documented look-alike safe-code case",
				id, p, precisionFloor)
		}
		if r := m.Recall(); r >= 0 && r < recallFloor-1e-9 {
			t.Errorf("rule %q recall %.3f below floor %.3f -- it missed its own labelled true-positive case",
				id, r, recallFloor)
		}
	}

	if rep.Overall.TP == 0 {
		t.Fatal("corpus produced zero true positives -- the benchmark is inert")
	}

	if os.Getenv("COMMANDEM_UPDATE_CODESCAN_DOC") != "" {
		md := RenderMarkdown(rep)
		if err := os.WriteFile("../../docs/code-content-security-precision.md", []byte(md), 0o644); err != nil {
			t.Fatalf("write doc: %v", err)
		}
		t.Log("regenerated docs/code-content-security-precision.md")
	}
}

// TestPrecisionGateCatchesBroadenedRule is the project's "a guard never seen
// red is not known to work" directive, made concrete: it proves the
// precision SCORING mechanism actually discriminates, by deliberately
// broadening one rule's pattern (to the point it also matches the rule's own
// documented look-alike-safe case) and confirming that measured precision
// drops below the gate's floor.
//
// It does this WITHOUT mutating the shipped, frozen Rules -- Run/checkWith
// take an injectable rule set precisely so this kind of self-test exists
// without a risk of the broadened variant leaking into production matching.
func TestPrecisionGateCatchesBroadenedRule(t *testing.T) {
	const target = "py-eval-exec"
	orig, ok := RuleByID(target)
	if !ok {
		t.Fatalf("rule %q not found", target)
	}

	// A plausible real-world broadening mistake: matching the bare word
	// "eval" anywhere (e.g. to also "catch" eval.config or a method named
	// evaluate), instead of requiring the "(" call syntax. This is exactly
	// the class of change the existing corpus's
	// "negative-evaluate-method"-style cases exist to catch.
	broadened := orig
	broadened.Match = lineMatcher{re: regexp.MustCompile(`eval`)}.matchLines

	mutated := make([]Rule, len(Rules))
	copy(mutated, Rules)
	for i, r := range mutated {
		if r.ID == target {
			mutated[i] = broadened
		}
	}

	rep := Run(mutated, Corpus)
	m := rep.ByRule[target]
	if m == nil {
		t.Fatalf("rule %q produced no metric", target)
	}

	p := m.Precision()
	if p < 0 {
		t.Fatalf("broadened rule never fired -- test setup is broken (expected it to over-match)")
	}
	t.Logf("broadened %q measured precision=%s (TP=%d FP=%d) -- gate floor is %.2f",
		target, pctStr(p), m.TP, m.FP, precisionFloor)

	if p >= precisionFloor {
		t.Fatalf("broadened rule %q still scored precision %.3f >= floor %.3f -- "+
			"the precision gate would NOT have caught this regression, which defeats its purpose",
			target, p, precisionFloor)
	}
	if m.FP == 0 {
		t.Fatalf("broadened rule produced zero false positives -- it should have matched the corpus's safe-code look-alikes for %q", target)
	}
}

// TestCheck_FindsOSSystemFinding is the acceptance scenario named in the
// Mission spec verbatim: a fixture containing os.system(cmd) must be found,
// naming the exact rule, path, and line. Before this package existed there
// was no `codescan.Check` to call at all (a compile error, the "red" state
// for an entirely new capability); this is the "green" proof it works.
func TestCheck_FindsOSSystemFinding(t *testing.T) {
	content := "import os\n\ndef notify(msg):\n    os.system(f\"say {msg}\")\n"
	findings := Check("app/notify.py", content)

	var got *Finding
	for i := range findings {
		if findings[i].RuleID == "py-os-system" {
			got = &findings[i]
			break
		}
	}
	if got == nil {
		t.Fatalf("Check did not find the py-os-system finding; got %+v", findings)
	}
	if got.Line != 4 {
		t.Errorf("expected line 4 (the os.system call), got line %d", got.Line)
	}
	if got.Path != "app/notify.py" {
		t.Errorf("expected path app/notify.py, got %q", got.Path)
	}
	if !HighSeverity(got.Severity) {
		t.Errorf("expected os.system to be high/critical severity, got %q", got.Severity)
	}
}

// TestCheck_PathFilterExcludesWrongLanguage confirms a rule's PathFilter
// actually gates it: the exact Python eval() pattern in a .md file must not
// fire the Python rule (it's prose, not code the Python interpreter runs).
func TestCheck_PathFilterExcludesWrongLanguage(t *testing.T) {
	findings := Check("docs/notes.md", "Never call eval(user_input) in Python.\n")
	for _, f := range findings {
		if f.RuleID == "py-eval-exec" {
			t.Fatalf("py-eval-exec fired on a .md file: %+v", f)
		}
	}
}

// TestCheck_EmptyContent confirms an empty file scans cleanly (no panic, no
// phantom findings) -- the degenerate input a fleet-wide walk will hit on an
// empty file.
func TestCheck_EmptyContent(t *testing.T) {
	if got := Check("app/empty.py", ""); got != nil {
		t.Fatalf("expected no findings for empty content, got %+v", got)
	}
}

// TestHighSeverity pins the attention-gating boundary: only critical/high
// ever return true, so a future Severity value added without updating this
// function fails loudly rather than silently entering (or silently never
// entering) attention.
func TestHighSeverity(t *testing.T) {
	cases := map[Severity]bool{
		SeverityCritical: true,
		SeverityHigh:     true,
		SeverityMedium:   false,
		SeverityLow:      false,
	}
	for sev, want := range cases {
		if got := HighSeverity(sev); got != want {
			t.Errorf("HighSeverity(%q) = %v, want %v", sev, got, want)
		}
	}
}
