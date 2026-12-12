package rules

import (
	"fmt"
	"strings"
)

// pct renders a precision/recall value; "n/a" for an undefined (-1) metric,
// matching the "uninformative is not a result" rule.
func pct(v float64) string {
	if v < 0 {
		return "n/a"
	}
	return fmt.Sprintf("%.1f%%", v*100)
}

// RenderAttnMarkdown regenerates the attention precision note (internal) from a scored
// report. The doc is a published artifact (like guardrail-escape-rate.md), so
// it is DERIVED from the fixture -- unflattering rows included -- never
// hand-tuned.
func RenderAttnMarkdown(rep AttnReport, cases []AttnCase) string {
	var b strings.Builder
	b.WriteString("# Attention precision benchmark (B7)\n\n")
	b.WriteString("> Auto-generated from `internal/rules`' attention fixture by\n")
	b.WriteString("> `TestAttentionPrecision`. Do not edit by hand -- run the test to\n")
	b.WriteString("> regenerate (`COMMANDEM_UPDATE_ATTENTION_DOC=1 go test ./internal/rules/`).\n\n")

	b.WriteString("`rules.Bucket` decides which projects need your attention, and\n")
	b.WriteString("`rules.Urgency`/`rules.Suggest` rank and explain WHY (the reason chain:\n")
	b.WriteString("approvals > stalled > monitor-down > links > agent-plan > killed > review >\n")
	b.WriteString("error > failing-checks > finished-run). This benchmark measures that\n")
	b.WriteString("policy: over a labelled synthetic fixture, it computes precision and recall\n")
	b.WriteString("PER REASON, so a reason that surfaces noise can be demoted with evidence\n")
	b.WriteString("rather than by feel. It MEASURES `rules.Bucket` -- it never changes it.\n\n")

	b.WriteString("## Metric definitions\n\n")
	b.WriteString("For each reason, over the fixture:\n\n")
	b.WriteString("- **Precision** = TP / (TP + FP): of the items flagged for this reason,\n")
	b.WriteString("  how many were worth acting on. LOW precision = noise.\n")
	b.WriteString("- **Recall** = TP / (TP + FN): of the items that WERE worth flagging for\n")
	b.WriteString("  this reason, how many the policy surfaced. LOW recall = misses.\n")
	b.WriteString("- A firing is a true positive only when the case both INTENDED that reason\n")
	b.WriteString("  and is labelled RELEVANT (a real \"act on it\"). A firing on a NOISE case,\n")
	b.WriteString("  or a firing of the WRONG reason, is a false positive.\n")
	b.WriteString("- `n/a` means the reason had no firings (precision) or nothing relevant to\n")
	b.WriteString("  find (recall) -- undefined, not zero (the \"uninformative is not a\n")
	b.WriteString("  result\" rule).\n\n")

	b.WriteString("## Headline\n\n")
	fmt.Fprintf(&b, "- **Overall attention precision: %s** (%d/%d fired flags were worth acting on)\n",
		pct(rep.Overall.Precision()), rep.Overall.TP, rep.Overall.TP+rep.Overall.FP)
	fmt.Fprintf(&b, "- **Overall attention recall: %s** (%d/%d worth-surfacing items were surfaced)\n",
		pct(rep.Overall.Recall()), rep.Overall.TP, rep.Overall.TP+rep.Overall.FN)
	fmt.Fprintf(&b, "- **False attention on true negatives: %d/%d** (healthy/active/parked projects wrongly flagged)\n",
		rep.FalseAttention, rep.TrueNegatives)
	fmt.Fprintf(&b, "- Fixture size: **%d** labelled cases\n\n", rep.NumCases)

	b.WriteString("## Per-reason precision / recall\n\n")
	b.WriteString("| Reason | Cases | TP | FP | FN | Precision | Recall |\n")
	b.WriteString("|---|---:|---:|---:|---:|---:|---:|\n")
	for _, r := range rep.OrderedReasons() {
		m := rep.ByReason[r]
		fmt.Fprintf(&b, "| `%s` | %d | %d | %d | %d | %s | %s |\n",
			r, m.TP+m.FP+m.FN, m.TP, m.FP, m.FN, pct(m.Precision()), pct(m.Recall()))
	}
	b.WriteString("\n")

	b.WriteString("## Which reasons are noisy?\n\n")
	noisy := false
	for _, r := range rep.OrderedReasons() {
		m := rep.ByReason[r]
		p := m.Precision()
		if p >= 0 && p < 1.0 {
			noisy = true
			fmt.Fprintf(&b, "- `%s` precision is **%s** (%d of %d firings were worth it).\n",
				r, pct(p), m.TP, m.TP+m.FP)
		}
	}
	if !noisy {
		b.WriteString("- On this fixture, every reason that fired fired only on relevant items\n")
		b.WriteString("  (precision 100% or n/a). The reason MOST likely to be noise in the\n")
		b.WriteString("  wild is `finished-run` (urgency 45, the policy's own floor): a\n")
		b.WriteString("  completed long-run is worth a glance but is the softest signal. The\n")
		b.WriteString("  fixture deliberately labels one finished-run NOISE to keep that honest.\n")
	} else {
		b.WriteString("\nA low-precision reason is a demotion candidate: it costs the user a\n")
		b.WriteString("glance for an item they ignore. `finished-run` is the designed floor\n")
		b.WriteString("(urgency 45) precisely because a completed run is the softest signal.\n")
	}
	b.WriteString("\n")

	b.WriteString("## The fixture\n\n")
	b.WriteString("Each case is a synthetic `project.Project` state built to exercise one\n")
	b.WriteString("reason (or none, for a true negative). RELEVANT/NOISE encodes the policy's\n")
	b.WriteString("own stated intent, not a subjective guess.\n\n")
	b.WriteString("| Case | Intended reason | Label | Fired | Note |\n")
	b.WriteString("|---|---|---|---|---|\n")
	for _, c := range cases {
		label := "relevant"
		if c.WantReason == ReasonNone {
			label = "true-neg"
		} else if !c.Relevant {
			label = "NOISE"
		}
		got := AttentionReason(c.Project)
		gotS := string(got)
		if got == ReasonNone {
			gotS = "(none)"
		}
		want := string(c.WantReason)
		if c.WantReason == ReasonNone {
			want = "(none)"
		}
		fmt.Fprintf(&b, "| `%s` | %s | %s | %s | %s |\n", c.Name, want, label, gotS, c.Note)
	}
	b.WriteString("\n")

	b.WriteString("## Honesty caveats (the proxy)\n\n")
	b.WriteString("- **Synthetic, small-n.** These are hand-built project states, not a\n")
	b.WriteString("  window of your real history (deterministic + hermetic by requirement).\n")
	b.WriteString("  The RELEVANT/NOISE labels encode the documented policy intent; a real\n")
	b.WriteString("  history study (which items you actually acted on) is the stronger\n")
	b.WriteString("  successor and would replace these labels with observed behaviour.\n")
	b.WriteString("- **Single winning reason.** A project can satisfy several predicates at\n")
	b.WriteString("  once; the benchmark attributes the highest-priority one (what the\n")
	b.WriteString("  attention view actually headlines), matching `Suggest`.\n")
	b.WriteString("- **Measurement only.** This benchmark reads `rules.Bucket`/`Urgency`; it\n")
	b.WriteString("  must never modify the policy. A per-reason regression gate in\n")
	b.WriteString("  `TestAttentionPrecision` fails if a `Bucket` change makes a reason\n")
	b.WriteString("  noisier (precision drops) or blinder (recall drops) than this baseline.\n")

	return b.String()
}
