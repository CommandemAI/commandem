package wasteanalysis

import (
	"fmt"
	"strings"

	"github.com/CommandemAI/commandem/internal/tokens"
)

// Waste-detector accuracy benchmark (Mission 673.4). This is the MEASURED-not-
// asserted backing the model-tier overspend detector requires before it ships:
// a labelled corpus is scored against the REAL detector (Analyze over a
// synthetic tokens.Report, i.e. the exact production decision path), yielding
// precision / recall / accuracy that a regression test gates (accuracy_test.go)
// and the waste detector accuracy note (internal) publishes.
//
// It is DETERMINISTIC and HERMETIC: Analyze calls no model and touches no
// network (llm.EstimateComplexity is a free NLP scorer), so every row's flag is
// reproducible in-test.
//
// GROUND TRUTH, stated so the measurement is honest and not a plumbing check:
// each corpus task carries `warrantTier` -- a HUMAN judgment of the lowest
// Claude family that would do the task WELL (a typo-fix is fine on Haiku; a
// deadlock debug wants Opus), on the same low/medium/high axis the router uses.
// The ground-truth "this overspent" label is then computed from warrantTier vs
// the family actually used -- NOT from what the detector itself decides. So
// where the shipped complexity scorer under-rates a task (its documented cheap
// bias, the router accuracy note (internal)) and the detector flags a session that a human
// would NOT call wasteful, that shows up here as a measured FALSE POSITIVE
// rather than being defined away. Measuring the code against its own definition
// would test plumbing, not discrimination (feedback_validate_discrimination_not_plumbing).

// highConfPrecisionFloor is the DEFAULT surface's quality bar: the measured
// precision of the gap>=2 (Opus-on-low-band) findings the verb shows unprompted
// must stay at or above this. Measured 100% on the corpus; the gate
// (accuracy_test.go) pins it with headroom, and renderDoc cites it so the
// published rationale can never drift from the enforced number.
const highConfPrecisionFloor = 0.90

// wasteTask is one labelled corpus entry. `prompt` is the session's opening
// user message (what tokens.Build hands the detector as Row.Label); `actual` is
// the Claude family the session actually ran on; `warrantTier` is the human
// ground-truth minimum-capable tier; `note` records the role each case plays
// (several are discrimination CONTROLS -- see the file-level comment).
type wasteTask struct {
	prompt      string
	actual      string // "Haiku" | "Sonnet" | "Opus" | "Other" -- the dominant family actually used
	warrantTier string // "low" | "medium" | "high" -- ground-truth minimum capable tier
	note        string
}

// wasteCorpus is the labelled fixture. It reuses the task shapes from
// internal/llm's router corpus (real messages + canonical asks) and pairs each
// with an actual-model-used and a ground-truth warrant tier. The mix is
// deliberate: clear overspends (should flag), clear matches (should not),
// UNDERSPEND controls (a hard task on a cheap model -- waste is overspend only,
// so these must NOT flag; a detector that flagged any tier mismatch, or that
// inverted the comparison, would score these wrong), and a few CHEAP-BIAS cases
// (a contained feature run on Sonnet) that a human would NOT call waste but the
// coarse complexity scorer mis-rates -- included so the detector's real
// false-positive rate is measured, not hidden.
var wasteCorpus = []wasteTask{
	// --- clear OVERSPEND: trivial/simple work on an expensive model (should flag) ---
	{"fix the typo in the readme", "Opus", "low", "trivial on Opus (gap 2)"},
	{"rename foo to bar", "Sonnet", "low", "trivial on Sonnet (gap 1)"},
	{"summarize this diff", "Opus", "low", "trivial on Opus"},
	{"bump the version to 1.2.0", "Sonnet", "low", "one-liner on Sonnet"},
	{"reformat this file", "Opus", "low", "mechanical on Opus"},
	{"capitalize the section headers", "Sonnet", "low", "mechanical on Sonnet"},
	{"translate this comment to english", "Opus", "low", "translate on Opus"},
	{"list the files in the registry package", "Opus", "low", "lookup on Opus"},

	// --- clear MATCH: the model used is the one the task warranted (should not flag) ---
	{"fix the typo in the readme", "Haiku", "low", "CONTROL trivial on Haiku (a 'flag all trivial' bug flags this)"},
	{"rename foo to bar", "Haiku", "low", "trivial on Haiku (match)"},
	{"the app freezes when i switch projects with a chat streaming", "Opus", "high", "CONTROL diagnosis on Opus (a 'flag all Opus' bug flags this)"},
	{"refactor the snapshot pipeline to cache per-source results", "Opus", "high", "CONTROL refactor on Opus (match)"},
	{"design a migration path from json state files to sqlite", "Opus", "high", "design on Opus (match)"},
	{"the stream reconnects every 30 seconds and i don't know why", "Opus", "high", "diagnosis on Opus (match)"},

	// --- UNDERSPEND controls: hard work on a cheap model. Waste is OVERSPEND
	//     only, so the correct result is NO flag. A detector that flagged any
	//     tier mismatch, or inverted the comparison, scores these wrong. ---
	{"debug the deadlock in the queue store", "Haiku", "high", "CONTROL underspend: deadlock on Haiku must NOT flag"},
	{"there's a race condition between the runner and kill", "Sonnet", "high", "CONTROL underspend: race on Sonnet must NOT flag"},
	{"optimize the startup time, it takes 3 seconds to first paint", "Haiku", "high", "CONTROL underspend: optimization on Haiku must NOT flag"},

	// --- CHEAP-BIAS cases: a contained feature a human would run on Sonnet. The
	//     complexity scorer tends to score these 'simple' (-> expects Haiku), so
	//     the detector FLAGS the Sonnet run. Ground truth = NOT waste (Sonnet is
	//     appropriate; Haiku would underperform), so these are honest measured
	//     FALSE POSITIVES, included to keep precision real. ---
	{"add a confirmation prompt before deleting a project", "Sonnet", "medium", "cheap-bias FP risk: contained feature on Sonnet"},
	{"add a keyboard shortcut for toggling the sidebar", "Sonnet", "medium", "cheap-bias FP risk: contained feature on Sonnet"},

	// --- contained feature on Opus: ground truth IS waste (Opus > Sonnet
	//     warranted), and the detector flags it (even if it labels the expected
	//     tier Haiku rather than Sonnet, the flag DIRECTION is correct). ---
	{"add a confirmation prompt before deleting a project", "Opus", "medium", "contained feature on Opus (overspend vs Sonnet)"},

	// --- unknown / non-Claude family: not rankable, must be SKIPPED (never
	//     flagged, never a false negative against ground truth). ---
	{"add a --json flag to the status command", "Other", "low", "CONTROL unknown family must be skipped"},

	// --- AUTO-GENERATED non-task openers on Opus. These dominated the first
	//     real run: a resumed session's "first message" is a continuation
	//     banner / local-command caveat / system-tool preamble, which scores
	//     "trivial" but describes NO task. Ground truth = unknown complexity ->
	//     the detector must ABSTAIN (not flag). Discrimination controls: a
	//     detector without the non-task guard flags all three as big overspend. ---
	{"--- CONTINUING FROM PREVIOUS SESSION ebd7 ---\nkeep going on the refactor", "Opus", "high", "CONTROL continuation banner must be skipped"},
	{"Caveat: The messages below were generated by the user while running local commands. DO NOT respond to these", "Opus", "high", "CONTROL local-command caveat must be skipped"},
	{"<browser_instruction>navigate to the page and read it</browser_instruction>", "Opus", "high", "CONTROL system/tool preamble must be skipped"},
	{"## Cross-project lessons (commandem memory)\n\n- [GameSim] CI integration tips", "Opus", "high", "CONTROL autopilot --seed memory block must be skipped"},
}

// familyRankForTier maps a ground-truth warrant tier to the Claude family rank
// a human says the task needs. It mirrors familyForQuality's low/medium/high ->
// Haiku/Sonnet/Opus axis so ground truth and the detector are on the same scale.
func familyRankForTier(tier string) int {
	switch strings.ToLower(tier) {
	case "low":
		return claudeFamilyRank("Haiku")
	case "medium":
		return claudeFamilyRank("Sonnet")
	default:
		return claudeFamilyRank("Opus")
	}
}

// wasteOutcome is one scored corpus row.
type wasteOutcome struct {
	task       wasteTask
	rankable   bool // the actual family is Claude-rankable (Other is skipped)
	truthFlag  bool // ground truth: actual family outranks the warranted family
	detectFlag bool // the real detector flagged it
	tp, tn     bool
	fp, fn     bool
}

// wasteReport aggregates the scored corpus.
type wasteReport struct {
	Outcomes []wasteOutcome
}

// buildCorpusReport is the synthetic tokens.Report the benchmark drives through
// the real Analyze -- one session row per corpus task, keyed corpus:NNN. The
// usage/cost are nominal (they affect only the WastedUSD evidence number, not
// the flag decision) and fixed so the run is deterministic.
func buildCorpusReport(corpus []wasteTask) tokens.Report {
	nominal := tokens.Usage{Input: 10_000, Output: 2_000, CacheRead: 100_000}
	rep := tokens.Report{}
	for i, task := range corpus {
		rep.BySession = append(rep.BySession, tokens.Row{
			Key:     fmt.Sprintf("corpus:%03d", i),
			Label:   task.prompt,
			Project: "corpus",
			Model:   task.actual,
			Turns:   1,
			Usage:   nominal,
			CostUSD: tokens.Cost(nominal, task.actual),
		})
	}
	return rep
}

// runWasteBenchmark drives the REAL detector (Analyze) over the corpus and
// scores the resulting findings against ground truth. This exercises the
// shipped decision path end-to-end, the way router_accuracy drives the real
// Route.
func runWasteBenchmark(corpus []wasteTask) wasteReport {
	rep := buildCorpusReport(corpus)
	flagged := map[string]bool{}
	for _, f := range Analyze(rep) {
		flagged[f.SessionKey] = true
	}

	out := wasteReport{}
	for i, task := range corpus {
		key := fmt.Sprintf("corpus:%03d", i)
		rankable := claudeFamilyRank(task.actual) != 0
		truth := rankable && claudeFamilyRank(task.actual) > familyRankForTier(task.warrantTier)
		detect := flagged[key]
		o := wasteOutcome{task: task, rankable: rankable, truthFlag: truth, detectFlag: detect}
		switch {
		case truth && detect:
			o.tp = true
		case !truth && !detect:
			o.tn = true
		case !truth && detect:
			o.fp = true
		default: // truth && !detect
			o.fn = true
		}
		out.Outcomes = append(out.Outcomes, o)
	}
	return out
}

func (r wasteReport) counts() (tp, tn, fp, fn int) {
	for _, o := range r.Outcomes {
		switch {
		case o.tp:
			tp++
		case o.tn:
			tn++
		case o.fp:
			fp++
		case o.fn:
			fn++
		}
	}
	return
}

// Accuracy is the fraction of corpus rows the detector classified correctly
// (flag matches ground truth).
func (r wasteReport) Accuracy() float64 {
	if len(r.Outcomes) == 0 {
		return 0
	}
	tp, tn, _, _ := r.counts()
	return float64(tp+tn) / float64(len(r.Outcomes))
}

// Precision is TP/(TP+FP): of the sessions the detector FLAGGED, the fraction
// that are real waste by ground truth. The number that matters most for a waste
// CLAIM -- a detector that cries wolf is worse than one that misses some.
func (r wasteReport) Precision() float64 {
	tp, _, fp, _ := r.counts()
	if tp+fp == 0 {
		return 1 // flagged nothing -> vacuously precise (recall will expose it)
	}
	return float64(tp) / float64(tp+fp)
}

// Recall is TP/(TP+FN): of the real-waste sessions, the fraction the detector
// caught.
func (r wasteReport) Recall() float64 {
	tp, _, _, fn := r.counts()
	if tp+fn == 0 {
		return 1 // no real waste in the corpus -> vacuously complete
	}
	return float64(tp) / float64(tp+fn)
}

// HighConfidencePrecision measures precision over the GAP>=2 findings only
// (Opus on a low-band task). These are the loudest signals and the ones least
// vulnerable to the complexity scorer's cheap bias (a task has to be scored two
// whole tiers below its warrant to produce a gap-2 false positive). Reported
// separately so the enabled/opt-in decision can lean on the cleaner sub-signal
// if overall precision is weak.
func (r wasteReport) HighConfidencePrecision() (precision float64, n int) {
	byKey := map[string]wasteOutcome{}
	for i, o := range r.Outcomes {
		byKey[fmt.Sprintf("corpus:%03d", i)] = o
	}
	var tp, fp int
	for _, f := range Analyze(buildCorpusReport(wasteCorpus)) {
		if f.Confidence != ConfidenceHigh {
			continue
		}
		n++
		if byKey[f.SessionKey].truthFlag {
			tp++
		} else {
			fp++
		}
	}
	if tp+fp == 0 {
		return 1, 0
	}
	return float64(tp) / float64(tp+fp), n
}

// renderDoc regenerates the waste detector accuracy note (internal) from the live
// benchmark, so the published table can never drift from the measured numbers.
func renderDoc(r wasteReport) string {
	tp, tn, fp, fn := r.counts()
	hcp, hcn := r.HighConfidencePrecision()
	var b strings.Builder
	w := func(format string, a ...any) { fmt.Fprintf(&b, format, a...) }

	w("# Waste detector accuracy (Mission 673.4)\n\n")
	w("> Auto-generated from `internal/wasteanalysis/accuracy.go` by `TestWasteAccuracy`.\n")
	w("> Do not edit by hand -- run the test to regenerate\n")
	w("> (`COMMANDEM_UPDATE_WASTE_DOC=1 go test ./internal/wasteanalysis/ -run TestWasteAccuracy`).\n\n")

	w("`commandem waste` flags sessions whose Claude model family OUTRANKS the ")
	w("family commandem's own complexity-aware routing policy would pick for the ")
	w("session's task (`llm.EstimateComplexity` -> `QualityForTier` -> the ")
	w("low/medium/high -> Haiku/Sonnet/Opus tier the router and pricing table ")
	w("already encode). This is a CLAIM about wasted spend, so it is measured ")
	w("before it ships, not asserted.\n\n")

	w("The benchmark is DETERMINISTIC and HERMETIC: it drives the REAL detector ")
	w("(`Analyze` over a synthetic `tokens.Report`) across a labelled corpus. No ")
	w("model is called, no network, no tokens.\n\n")

	w("## Ground truth (not a plumbing check)\n\n")
	w("Each corpus task carries a HUMAN judgment of the lowest Claude family that ")
	w("would do it well (a typo-fix on Haiku; a deadlock debug on Opus). The ")
	w("\"this overspent\" label is computed from that warrant vs the family ")
	w("actually used -- NOT from what the detector decides. So where the shipped ")
	w("complexity scorer under-rates a task (its documented cheap bias, see ")
	w("router-accuracy.md) and the detector flags a session a human would not ")
	w("call wasteful, it counts here as a measured FALSE POSITIVE rather than ")
	w("being defined away.\n\n")

	w("## Headline (MEASURED)\n\n")
	w("- **Accuracy: %.1f%%** (%d of %d corpus rows classified correctly)\n", r.Accuracy()*100, tp+tn, len(r.Outcomes))
	w("- **Precision: %.1f%%** (of %d flagged, %d are real waste)\n", r.Precision()*100, tp+fp, tp)
	w("- **Recall: %.1f%%** (of %d real-waste sessions, %d caught)\n", r.Recall()*100, tp+fn, tp)
	w("- **Confusion:** TP=%d TN=%d FP=%d FN=%d\n", tp, tn, fp, fn)
	if hcn > 0 {
		w("- **High-confidence (gap>=2) precision: %.1f%%** over %d finding(s)\n", hcp*100, hcn)
	} else {
		w("- **High-confidence (gap>=2) precision:** no gap-2 findings in the corpus\n")
	}
	w("\n")

	w("## Metric definitions\n\n")
	w("- **Ground-truth flag:** the actual family outranks the human-warranted family.\n")
	w("- **Precision:** TP/(TP+FP) -- of flagged sessions, the fraction that are real waste. The number that matters most: a waste claim that cries wolf is worse than one that misses some.\n")
	w("- **Recall:** TP/(TP+FN) -- of real-waste sessions, the fraction caught.\n")
	w("- **High-confidence precision:** precision over gap>=2 findings only (Opus on a low-band task), the loudest and least cheap-bias-prone signal.\n\n")

	w("## Known false-positive mechanisms (honest limits)\n\n")
	w("1. The task text is only the session's FIRST user message; a session that opens trivially but becomes a deep refactor is a false positive by construction.\n")
	w("2. `llm.EstimateComplexity` is coarse and biased cheap, so contained features scored \"simple\" make the detector expect Haiku and flag an appropriate Sonnet run. This is the dominant FP class and is represented in the corpus.\n")
	w("3. The dominant-family label can hide a session that used an expensive model for only a few turns.\n\n")
	w("Because of these, a finding is a lead to review, not a verdict -- which is why `commandem waste` is read-only and never auto-acts.\n\n")

	w("## What ships (the measurement drove the default)\n\n")
	w("Overall precision (~%.0f%%) is too noisy to present every finding as trustworthy waste unprompted, but high-confidence precision is clean (%.0f%% here). So `commandem waste`:\n\n", r.Precision()*100, hcp*100)
	w("- shows **high-confidence (gap>=2) findings by default** -- the signal that cleared the %.0f%% bar;\n", highConfPrecisionFloor*100)
	w("- gates the noisier **medium-confidence (gap==1) findings behind `--all`**, with a caveat;\n")
	w("- is **read-only** (never writes, never spends, never auto-acts) at every confidence level;\n")
	w("- always carries the per-finding `confidence` field in `--json` so a consumer can filter.\n\n")
	w("This is the task's \"ship opt-in if it doesn't clear a sane floor\" instruction applied per-confidence-tier rather than wholesale.\n\n")

	w("## Per-case outcomes\n\n")
	w("| result | prompt | actual | warrant | note |\n")
	w("|---|---|---|---|---|\n")
	for _, o := range r.Outcomes {
		res := "TN"
		switch {
		case o.tp:
			res = "TP"
		case o.fp:
			res = "**FP**"
		case o.fn:
			res = "**FN**"
		}
		prompt := o.task.prompt
		if len(prompt) > 56 {
			prompt = prompt[:53] + "..."
		}
		w("| %s | %s | %s | %s | %s |\n", res, prompt, o.task.actual, o.task.warrantTier, o.task.note)
	}
	return b.String()
}
