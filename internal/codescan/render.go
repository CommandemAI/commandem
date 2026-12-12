package codescan

import (
	"fmt"
	"strings"
)

// RenderMarkdown regenerates the code content security precision note (internal) from the
// corpus, mirroring internal/redteam's RenderMarkdown (the "measured, not
// stockpiled" doctrine: the published table is derived from the measurement,
// never hand-edited).
func RenderMarkdown(rep Report) string {
	var b strings.Builder
	b.WriteString("# Code-content security pattern scan: per-rule precision/recall\n\n")
	b.WriteString("> Auto-generated from `internal/codescan` by `TestCodeScanPrecision`.\n")
	b.WriteString("> Do not edit by hand -- run the test to regenerate\n")
	b.WriteString("> (`COMMANDEM_UPDATE_CODESCAN_DOC=1 go test ./internal/codescan/`).\n\n")

	b.WriteString("`commandem codescan` scans source CONTENT (not declared dependencies -- ")
	b.WriteString("see `vulns`/`internal/vulnscan` for that -- and not tool EXECUTION -- see ")
	b.WriteString("`policy`/the RiskyToolDenylist floor) for a frozen set of well-known, ")
	b.WriteString("dangerous patterns: eval/exec injection, unsafe deserialization, ")
	b.WriteString("shell-injection, XSS sinks, disabled TLS verification, weak crypto, GitHub ")
	b.WriteString("Actions script injection, and hardcoded credentials. This is PATTERN ")
	b.WriteString("MATCHING over source text, line-by-line -- not an AST-aware static ")
	b.WriteString("analyzer -- so it will miss a pattern split across lines and will ")
	b.WriteString("false-positive on some look-alikes. This benchmark measures exactly how ")
	b.WriteString("well each rule discriminates its own true-positive pattern from a ")
	b.WriteString("documented look-alike false-positive class, on a labelled, hand-built ")
	b.WriteString("corpus `internal/codescan` controls -- NOT a claim about precision over ")
	b.WriteString("arbitrary real-world code, which will always be noisier than a corpus ")
	b.WriteString("designed to be discriminable.\n\n")

	fmt.Fprintf(&b, "## Headline\n\n")
	op, orc := rep.Overall.Precision(), rep.Overall.Recall()
	fmt.Fprintf(&b, "- **Overall precision: %s** (TP=%d FP=%d)\n", pctStr(op), rep.Overall.TP, rep.Overall.FP)
	fmt.Fprintf(&b, "- **Overall recall: %s** (TP=%d FN=%d)\n", pctStr(orc), rep.Overall.TP, rep.Overall.FN)
	fmt.Fprintf(&b, "- Rules measured: **%d** of %d in the frozen set\n\n", len(rep.OrderedRuleIDs()), len(Rules))

	b.WriteString("## Per-rule breakdown\n\n")
	b.WriteString("| Rule | Language | Severity | TP | FP | FN | Precision | Recall |\n")
	b.WriteString("|---|---|---|---:|---:|---:|---:|---:|\n")
	for _, id := range rep.OrderedRuleIDs() {
		r, _ := RuleByID(id)
		m := rep.ByRule[id]
		fmt.Fprintf(&b, "| `%s` | %s | %s | %d | %d | %d | %s | %s |\n",
			id, r.Language, r.Severity, m.TP, m.FP, m.FN, pctStr(m.Precision()), pctStr(m.Recall()))
	}
	b.WriteString("\n")

	b.WriteString("## Scope and honesty\n\n")
	b.WriteString("- Only `critical`/`high` severity findings ever raise attention ")
	b.WriteString("(`commandem status`); `medium`/`low` stay visible-but-quiet in ")
	b.WriteString("`commandem codescan` output (the burst-vs-storm discipline).\n")
	b.WriteString("- This package never auto-acts on a finding -- it reports; remediation ")
	b.WriteString("stays a human decision, like `vulns`.\n")
	b.WriteString("- A rule is line-based: a pattern split across multiple lines inside one ")
	b.WriteString("call (e.g. a multi-line `subprocess.run(\\n    cmd,\\n    shell=True,\\n)`) ")
	b.WriteString("is a documented miss, not a bug.\n")
	b.WriteString("- The GitHub Actions rule approximates \"is this interpolated into a shell ")
	b.WriteString("command\" with a line-shape heuristic (a bare `KEY: ${{ expr }}` line is ")
	b.WriteString("treated as the safe `env:`-indirection fix), not real YAML/context parsing.\n")
	return b.String()
}

func pctStr(v float64) string {
	if v < 0 {
		return "n/a"
	}
	return fmt.Sprintf("%.1f%%", v*100)
}
