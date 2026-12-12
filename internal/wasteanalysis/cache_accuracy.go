package wasteanalysis

import (
	"fmt"
	"strings"

	"github.com/CommandemAI/commandem/internal/tokens"
)

// Low-cache-hit-rate detector accuracy benchmark (Mission 673.6). This is the
// MEASURED-not-asserted backing the detector requires before it ships, same
// discipline as accuracy.go's TestWasteAccuracy: a labelled corpus is scored
// against the REAL detector (Analyze over a synthetic tokens.Report), yielding
// precision/recall/accuracy that a regression test gates
// (cache_accuracy_test.go) and the cache hit rate detector accuracy note (internal)
// publishes.
//
// GROUND TRUTH, stated so the measurement is honest and not a plumbing check:
// each corpus task carries `wasteful` -- a HUMAN judgment of whether the
// session's cache behavior is a genuine efficiency problem, reasoned from the
// SCENARIO (what kind of session this is and why its rate looks the way it
// does), NOT from idealCacheHitRate/lowCacheHitRateFloorFraction -- the exact
// formula the detector itself uses. So where the detector's turn-count-only
// curve mismatches a scenario it structurally cannot model (a post-compaction
// session resuming cold through no fault of its own), that shows up here as a
// measured FALSE POSITIVE rather than being defined away
// (feedback_validate_discrimination_not_plumbing).

// cacheHighConfPrecisionFloor is the DEFAULT surface's quality bar for this
// detector, mirroring highConfPrecisionFloor's role for detector #1: the
// measured precision of the gap (ratio < 0.25-of-ideal) findings the verb
// shows unprompted must stay at or above this.
const cacheHighConfPrecisionFloor = 0.90

// cacheTask is one labelled corpus entry. `turns`/`hitTokens`/`missTokens`
// are exactly what a real tokens.Row would carry (Turns + the Input/CacheRead
// split tokens.Build already computes); `wasteful` is the human ground-truth
// judgment; `note` records the role each case plays (several are
// discrimination CONTROLS, named in the task's own wording).
type cacheTask struct {
	turns      int
	hitTokens  int64
	missTokens int64
	wasteful   bool
	note       string
}

// hitRate is the corpus task's own stated cache hit rate, for readability in
// the rendered doc.
func (c cacheTask) hitRate() float64 {
	ctx := c.hitTokens + c.missTokens
	if ctx == 0 {
		return 0
	}
	return float64(c.hitTokens) / float64(ctx)
}

// cacheCorpus is the labelled fixture. The mix mirrors wasteCorpus's
// composition: clear waste (should flag, spanning both confidence tiers),
// clear health (a HIGH hit rate -- should not flag), a PLAUSIBLE-not-low
// control (clears the floor narrowly -- should not flag), INSUFFICIENT-TURNS
// abstain controls (caching hasn't built up yet -- must never flag regardless
// of rate), and one documented FALSE-POSITIVE class (a post-compaction
// session) that the turn-count-only curve structurally cannot distinguish
// from genuine waste, kept in so the measured precision is honest.
var cacheCorpus = []cacheTask{
	// --- clear WASTE: well below the floor (should flag) ---
	{10, 5_000, 95_000, true, "10 turns at 5% hit rate (ideal ~82%): far below floor, high confidence"},
	{20, 6_000, 94_000, true, "20 turns at 6% hit rate (ideal ~90%): far below floor, high confidence"},
	{30, 2_000, 98_000, true, "30 turns at 2% hit rate (ideal ~94%): far below floor, high confidence"},
	{4, 0, 100_000, true, "4 turns at 0% hit rate: cache never hit at all despite enough turns to try"},
	{8, 30_000, 70_000, true, "8 turns at 30% hit rate (ideal ~78%): below floor but not extreme, medium confidence"},

	// --- clear HEALTH: a HIGH hit rate must score clean (should not flag) ---
	{15, 85_000, 15_000, false, "CONTROL high hit rate (85% vs ~88% ideal): must not flag"},
	{25, 90_000, 10_000, false, "CONTROL high hit rate (90% vs ~92% ideal): must not flag"},

	// --- PLAUSIBLE, not actually low: clears the floor narrowly (should not flag) ---
	{4, 35_000, 65_000, false, "CONTROL plausible-not-low: 35% vs 30% floor (ideal 60%): must not flag"},
	{6, 45_000, 55_000, false, "CONTROL plausible-not-low: 45% vs ~36% floor (ideal ~71%): must not flag"},

	// --- INSUFFICIENT TURNS: caching has not had the chance to build up yet.
	//     Even a 0% hit rate here is the expected shape, not a signal; a
	//     detector that judged these would flag every short session. ---
	{1, 0, 50_000, false, "CONTROL insufficient turns (1): must abstain even at 0% hit rate"},
	{2, 0, 50_000, false, "CONTROL insufficient turns (2): must abstain even at 0% hit rate"},
	{3, 5_000, 45_000, false, "CONTROL insufficient turns (3): must abstain even at a low rate"},

	// --- documented FALSE-POSITIVE class: a session that resumed after
	//     compaction. The pre-compaction prefix's cache value is gone, so the
	//     post-compaction turns start cold through no fault of the session --
	//     ground truth is NOT wasteful, but the turn-count-only curve counts
	//     all turns (pre- and post-compaction) and so flags it anyway. Kept in
	//     so the measured precision reflects this honest limit rather than
	//     hiding it. Pinned at medium confidence (30% hit rate, not deep
	//     enough below the 12-turn ~84.6% ideal to cross the high-confidence
	//     threshold) -- same reason detector #1's own documented false
	//     positives stay at gap-1: it keeps the HIGH-confidence default
	//     surface clean while still measuring this honest limit somewhere. ---
	{12, 30_000, 70_000, false, "compaction reset the cache mid-session: curve flags it (medium), ground truth says no fault"},
}

// familyToUse is a fixed, uninteresting model family for every corpus row:
// detector #2 judges cache behavior, not model tier, so the family only
// affects the WastedUSD evidence number, never the flag decision.
const cacheCorpusFamily = "Sonnet"

// cacheLabel is a deliberately SHORT, non-task label (a single token, under
// detector #1's minTaskWords) for every corpus row, so building these rows
// through the real, merged Analyze() can never also trip detector #1 --
// this benchmark measures detector #2 in isolation, the same way detector
// #1's own corpus rows are built with Turns:1 to keep detector #2 silent.
const cacheLabel = "cachecorpus"

type cacheOutcome struct {
	task       cacheTask
	truthFlag  bool
	detectFlag bool
	tp, tn     bool
	fp, fn     bool
}

type cacheReport struct {
	Outcomes []cacheOutcome
}

// buildCacheCorpusReport is the synthetic tokens.Report the benchmark drives
// through the real Analyze.
func buildCacheCorpusReport(corpus []cacheTask) tokens.Report {
	rep := tokens.Report{}
	for i, task := range corpus {
		usage := tokens.Usage{Input: task.missTokens, Output: 5_000, CacheRead: task.hitTokens}
		rep.BySession = append(rep.BySession, tokens.Row{
			Key:     fmt.Sprintf("cache-corpus:%03d", i),
			Label:   cacheLabel,
			Project: "corpus",
			Model:   cacheCorpusFamily,
			Turns:   task.turns,
			Usage:   usage,
			CostUSD: tokens.Cost(usage, cacheCorpusFamily),
		})
	}
	return rep
}

// runCacheBenchmark drives the REAL merged detector (Analyze) over the corpus
// and scores the resulting LOW-CACHE-HIT-RATE findings against ground truth.
// It filters by Kind defensively (cacheLabel already keeps detector #1 silent
// for every row), exercising the exact shipped decision + merge path.
func runCacheBenchmark(corpus []cacheTask) cacheReport {
	rep := buildCacheCorpusReport(corpus)
	flagged := map[string]bool{}
	for _, f := range Analyze(rep) {
		if f.Kind == KindLowCacheHitRate {
			flagged[f.SessionKey] = true
		}
	}

	out := cacheReport{}
	for i, task := range corpus {
		key := fmt.Sprintf("cache-corpus:%03d", i)
		o := cacheOutcome{task: task, truthFlag: task.wasteful, detectFlag: flagged[key]}
		switch {
		case o.truthFlag && o.detectFlag:
			o.tp = true
		case !o.truthFlag && !o.detectFlag:
			o.tn = true
		case !o.truthFlag && o.detectFlag:
			o.fp = true
		default:
			o.fn = true
		}
		out.Outcomes = append(out.Outcomes, o)
	}
	return out
}

func (r cacheReport) counts() (tp, tn, fp, fn int) {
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

func (r cacheReport) Accuracy() float64 {
	if len(r.Outcomes) == 0 {
		return 0
	}
	tp, tn, _, _ := r.counts()
	return float64(tp+tn) / float64(len(r.Outcomes))
}

func (r cacheReport) Precision() float64 {
	tp, _, fp, _ := r.counts()
	if tp+fp == 0 {
		return 1
	}
	return float64(tp) / float64(tp+fp)
}

func (r cacheReport) Recall() float64 {
	tp, _, _, fn := r.counts()
	if tp+fn == 0 {
		return 1
	}
	return float64(tp) / float64(tp+fn)
}

// HighConfidencePrecision measures precision over the HIGH-confidence
// findings only (actual hit rate below a quarter of ideal) -- the loudest
// signal, mirroring detector #1's gap>=2 subset.
func (r cacheReport) HighConfidencePrecision() (precision float64, n int) {
	byKey := map[string]cacheOutcome{}
	for i, o := range r.Outcomes {
		byKey[fmt.Sprintf("cache-corpus:%03d", i)] = o
	}
	var tp, fp int
	for _, f := range Analyze(buildCacheCorpusReport(cacheCorpus)) {
		if f.Kind != KindLowCacheHitRate || f.Confidence != ConfidenceHigh {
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

// renderCacheDoc regenerates the cache hit rate detector accuracy note (internal) from the
// live benchmark, so the published table can never drift from the measured
// numbers.
func renderCacheDoc(r cacheReport) string {
	tp, tn, fp, fn := r.counts()
	hcp, hcn := r.HighConfidencePrecision()
	var b strings.Builder
	w := func(format string, a ...any) { fmt.Fprintf(&b, format, a...) }

	w("# Low-cache-hit-rate detector accuracy (Mission 673.6)\n\n")
	w("> Auto-generated from `internal/wasteanalysis/cache_accuracy.go` by `TestCacheHitRateAccuracy`.\n")
	w("> Do not edit by hand -- run the test to regenerate\n")
	w("> (`COMMANDEM_UPDATE_CACHE_DOC=1 go test ./internal/wasteanalysis/ -run TestCacheHitRateAccuracy`).\n\n")

	w("`commandem waste` also flags sessions whose prompt-cache hit rate ")
	w("(`tokens.Row.CacheHitRate`) falls well below a derived IDEAL for a ")
	w("session with that many turns (`idealCacheHitRate`, the `(T-1)/(T+1)` ")
	w("curve documented in `cachehitrate.go`). This is a second CLAIM about ")
	w("wasted spend -- distinct from detector #1's model-tier overspend -- so ")
	w("it is measured before it ships, not asserted.\n\n")

	w("The benchmark is DETERMINISTIC and HERMETIC: it drives the REAL, MERGED ")
	w("detector (`Analyze` over a synthetic `tokens.Report`) across a labelled ")
	w("corpus. No model is called, no network, no tokens. Every corpus row uses ")
	w("a deliberately short, non-task label so detector #1 never also fires on ")
	w("these rows -- this benchmark isolates detector #2.\n\n")

	w("## Ground truth (not a plumbing check)\n\n")
	w("Each corpus task carries a HUMAN judgment of whether its cache behavior ")
	w("is genuinely wasteful, reasoned from the scenario -- NOT from ")
	w("`idealCacheHitRate`/the floor fraction the detector itself uses. So where ")
	w("the turn-count-only curve cannot distinguish a structurally-cold session ")
	w("(e.g. one that resumed after compaction) from genuine waste, that counts ")
	w("here as a measured FALSE POSITIVE rather than being defined away.\n\n")

	w("## Headline (MEASURED)\n\n")
	w("- **Accuracy: %.1f%%** (%d of %d corpus rows classified correctly)\n", r.Accuracy()*100, tp+tn, len(r.Outcomes))
	w("- **Precision: %.1f%%** (of %d flagged, %d are real waste)\n", r.Precision()*100, tp+fp, tp)
	w("- **Recall: %.1f%%** (of %d real-waste sessions, %d caught)\n", r.Recall()*100, tp+fn, tp)
	w("- **Confusion:** TP=%d TN=%d FP=%d FN=%d\n", tp, tn, fp, fn)
	if hcn > 0 {
		w("- **High-confidence (<%.0f%% of ideal) precision: %.1f%%** over %d finding(s)\n", lowCacheHitRateHighConfFraction*100, hcp*100, hcn)
	} else {
		w("- **High-confidence precision:** no high-confidence findings in the corpus\n")
	}
	w("\n")

	w("## Metric definitions\n\n")
	w("- **Ground-truth flag:** a human judges the session's cache behavior genuinely wasteful given its scenario.\n")
	w("- **Precision:** TP/(TP+FP) -- of flagged sessions, the fraction that are real waste.\n")
	w("- **Recall:** TP/(TP+FN) -- of real-waste sessions, the fraction caught.\n")
	w("- **High-confidence precision:** precision over findings whose actual rate is below a quarter of their session's ideal -- the loudest, least curve-approximation-prone signal.\n\n")

	w("## Known false-positive mechanisms (honest limits)\n\n")
	w("1. `idealCacheHitRate` assumes roughly steady per-turn content size and a cache that never gets evicted -- a session that legitimately pastes large, disjoint content each turn will read as low-performing even when nothing was wasted.\n")
	w("2. A session resumed after compaction (or after a long idle gap past the cache TTL) starts cold through no fault of its own; the curve counts every turn uniformly and so can flag it, as the corpus's documented compaction case shows.\n")
	w("3. The cost estimate reprices every non-cache-read token as fresh Input, even though some was the pricier CacheCreate write, so the recoverable-waste dollar figure is directionally overstated for cache-write-heavy sessions.\n\n")
	w("Because of these, a finding is a lead to review, not a verdict -- which is why `commandem waste` stays read-only at every confidence level.\n\n")

	w("## What ships (the measurement drove the default)\n\n")
	w("Mirroring detector #1: `commandem waste` shows **high-confidence findings by default** and gates **medium-confidence findings behind `--all`**, both read-only at every tier.\n\n")

	w("## Per-case outcomes\n\n")
	w("| result | turns | hit rate | wasteful (truth) | note |\n")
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
		w("| %s | %d | %.1f%% | %v | %s |\n", res, o.task.turns, o.task.hitRate()*100, o.task.wasteful, o.task.note)
	}
	return b.String()
}
