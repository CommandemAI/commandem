package claudemdaudit

import (
	"fmt"
	"strings"
)

// RenderMarkdown regenerates the claudemd quality precision note (internal) from the
// corpus, mirroring internal/codescan's RenderMarkdown (the "measured, not
// stockpiled" doctrine: the published table is derived from the
// measurement, never hand-edited).
func RenderMarkdown(rep PrecisionReport) string {
	var b strings.Builder
	b.WriteString("# CLAUDE.md content-quality rubric: per-category precision/recall\n\n")
	b.WriteString("> Auto-generated from `internal/claudemdaudit` by `TestClaudemdQualityPrecision`.\n")
	b.WriteString("> Do not edit by hand -- run the test to regenerate\n")
	b.WriteString("> (`COMMANDEM_UPDATE_CLAUDEMD_PRECISION_DOC=1 go test ./internal/claudemdaudit/`).\n\n")

	b.WriteString("`commandem health`'s `claudemd_quality` check grades a project's ")
	b.WriteString("CLAUDE.md/AGENTS.md content outside the `commandem brief`-managed block. Three ")
	b.WriteString("of its seven rubric categories are FUZZY-MATCHING HEURISTICS rather than ")
	b.WriteString("deterministic structural checks: `stale_path` (does a backtick-quoted ")
	b.WriteString("token resolve to a real file), `dead_link` (does a markdown link target ")
	b.WriteString("exist), and `contradiction` (does a sentence's word-overlap with a managed ")
	b.WriteString("directive suggest it says the opposite). This benchmark measures each one's ")
	b.WriteString("PRECISION on content GROUNDED in real CLAUDE.md/AGENTS.md across the ")
	b.WriteString("registered fleet (20 genuinely distinct projects, deduped away from ~150 ")
	b.WriteString("near-identical git-worktree copies of one document) -- not a controlled, ")
	b.WriteString("synthetic-only corpus. See `internal/claudemdaudit/corpus.go`'s package doc ")
	b.WriteString("for exactly how each case was derived and anonymized.\n\n")

	b.WriteString("## Headline\n\n")
	op, orc := rep.Overall.Precision(), rep.Overall.Recall()
	fmt.Fprintf(&b, "- **Overall precision: %s** (TP=%d FP=%d)\n", pctStr(op), rep.Overall.TP, rep.Overall.FP)
	fmt.Fprintf(&b, "- **Overall recall: %s** (TP=%d FN=%d)\n", pctStr(orc), rep.Overall.TP, rep.Overall.FN)
	fmt.Fprintf(&b, "- Categories measured: **%d** of %d\n\n", len(rep.OrderedCategories()), len(categories))

	b.WriteString("## Per-category breakdown\n\n")
	b.WriteString("| Category | Scored in grade? | TP | FP | FN | Precision | Recall | Regression floor |\n")
	b.WriteString("|---|---|---:|---:|---:|---:|---:|---:|\n")
	for _, cat := range rep.OrderedCategories() {
		m := rep.ByCategory[cat]
		scored := "yes"
		if informationalCategories[cat] {
			scored = "no (Informational)"
		}
		fmt.Fprintf(&b, "| `%s` | %s | %d | %d | %d | %s | %s | %s |\n",
			cat, scored, m.TP, m.FP, m.FN, pctStr(m.Precision()), pctStr(m.Recall()), pctStr(precisionFloors[cat]))
	}
	b.WriteString("\n")

	b.WriteString("## Why all three are Informational, not tuned\n\n")
	b.WriteString("Per the project's standing directive (\"scored evals not vibes\"): when a ")
	b.WriteString("measured heuristic falls below its precision floor, the response is to demote ")
	b.WriteString("it -- not to loosen the matcher until the number looks better. All three ")
	b.WriteString("categories here measured below an 80% real-world precision floor, so none of ")
	b.WriteString("them move `commandem health`'s `claudemd_quality` Score/Grade. Each still ")
	b.WriteString("surfaces as a `Finding` (a genuine hit is still worth a human's attention), ")
	b.WriteString("marked `informational: true` in `--json` output and rendered with an ")
	b.WriteString("\"(informational, not scored)\" suffix in `commandem health`'s message.\n\n")

	b.WriteString("- `stale_path` and `dead_link` resolve ONE backtick span or markdown-link ")
	b.WriteString("target against the filesystem in isolation. Real prose constantly produces ")
	b.WriteString("shapes that pass the same `contains a '/' or '.'` filter without being a ")
	b.WriteString("path at all: Go/Swift/Python symbol references (`agents.RunTurn`), API ")
	b.WriteString("routes (`/api/chat`), absolute system paths (`~/.claude`), domains and ")
	b.WriteString("emails, glob/brace patterns, bare file extensions, and a bare filename whose ")
	b.WriteString("directory the surrounding PROSE established but the isolated span didn't.\n")
	b.WriteString("- `dead_link`'s one real, repeatedly-observed firing (a sibling-project link, ")
	b.WriteString("correct from a project's PRIMARY checkout) is a worktree-depth ARTIFACT: the ")
	b.WriteString("same content audited from a `commandem workbench` copy one directory deeper ")
	b.WriteString("no longer resolves the relative link -- a scan-location problem, not a ")
	b.WriteString("content defect.\n")
	b.WriteString("- `contradiction`'s 2-shared-word overlap trigger fires on sentences that ")
	b.WriteString("merely share common vocabulary (\"one\", \"only\") with an unrelated directive, ")
	b.WriteString("on prose that DESCRIBES compliance rather than violating the rule, and -- ")
	b.WriteString("because sentence-splitting treats every newline as a boundary -- on fenced ")
	b.WriteString("code blocks, where each shell-comment line becomes its own candidate ")
	b.WriteString("\"sentence\" with no semantic content to contradict anything.\n\n")

	b.WriteString("## Scope and honesty\n\n")
	b.WriteString("- This corpus measures PRECISION on content GROUNDED in a real fleet scan, ")
	b.WriteString("not a claim about arbitrary CLAUDE.md content everywhere -- a different ")
	b.WriteString("fleet's prose style could score differently.\n")
	b.WriteString("- The real-fleet scan that grounded this corpus found ZERO organic true ")
	b.WriteString("positives in any of the three categories; each category's Want=true case ")
	b.WriteString("here is a deliberate construction (so recall is still measurable and the ")
	b.WriteString("detection mechanism is proven to work at all), not a field-observed hit.\n")
	b.WriteString("- Four other rubric categories -- `commands`, `secrets`, `size_budget`, and ")
	b.WriteString("`missing_sections` -- are structural/deterministic rather than fuzzy pattern ")
	b.WriteString("matches and are out of scope for this benchmark; they stay scored.\n")
	return b.String()
}

func pctStr(v float64) string {
	if v < 0 {
		return "n/a"
	}
	return fmt.Sprintf("%.1f%%", v*100)
}
