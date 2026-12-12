package llm

import (
	"fmt"
	"sort"
	"strings"
)

// Router accuracy + cost frontier benchmark (B4). This is the DETERMINISTIC,
// HERMETIC measurement of whether the routing DECISION holds up -- not just
// whether the complexity scorer agrees with labels (complexity_eval_test.go),
// but whether the model the router then PICKS would actually have passed the
// task, and whether it did so without overspending.
//
// It calls NO model and touches NO network. The router (Route) is already
// deterministic -- it reads only each provider's Available() + cost + the
// complexity tier -- so with a FIXED availability/cost table injected via
// resolveForRoute, every pick is reproducible in-test. The fixture labels
// (which model tiers PASS each task) are what let us compute regret without
// running anything.
//
// The helpers live here (not internal/ctxeval) so the llm package owns its own
// measurement, matching internal/redteam owning the guardrail escape rate.

// capTier is a model's coding-capability tier on the same low<medium<high
// scale the complexity tiers use. A task labelled to pass "at medium and up"
// passes on any provider whose capTier is medium or high. This is the axis a
// pass/fail label is expressed against -- deliberately coarse (three rungs),
// because the router itself only distinguishes three quality bands.
type capTier int

const (
	capLow capTier = iota
	capMedium
	capHigh
)

func (c capTier) String() string {
	switch c {
	case capLow:
		return "low"
	case capMedium:
		return "medium"
	default:
		return "high"
	}
}

func capRank(s string) capTier {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "low":
		return capLow
	case "medium":
		return capMedium
	default:
		return capHigh
	}
}

// benchProvider is a provider in the benchmark's FIXED availability table: a
// name, a cost, an availability flag, and the capability tier its output is
// treated as. It doubles as the injected Provider so Route sees exactly this
// table and nothing about the host machine's real CLIs.
type benchProvider struct {
	name  string
	cost  float64 // USD / 1M input tokens (0 = free/local)
	cap   capTier
	avail bool
}

func (b benchProvider) Name() string                  { return b.name }
func (b benchProvider) Available() bool               { return b.avail }
func (b benchProvider) CostPerMillionTokens() float64 { return b.cost }
func (b benchProvider) Query(string, int) (string, error) {
	// The benchmark never queries -- Route reads only Available()+cost. A call
	// here would mean the measurement drifted into actually running a model.
	return "", fmt.Errorf("benchProvider.Query must never be called in the router benchmark")
}

// benchFleet is the canonical benchmark availability/cost table. The costs
// mirror the shipped providers (claude 3.0 Sonnet, openai 2.50, gemini 0.10
// Flash, apple 0 on-device); the capability tiers reflect the documented
// routing intent (claude/openai = strongest coding; gemini Flash = a capable
// cheap model; apple = a small on-device model). "local" is deliberately
// OMITTED from the default fleet: its capability is operator-variable
// (EffectiveLocalTier) and env-driven, so including it would make the
// measurement depend on env, not on the fixed table.
//
// This is the "every tier available" world the router chooses within; a task
// then passes on a provider iff that provider's capTier >= the task's required
// tier.
func benchFleet() []benchProvider {
	return []benchProvider{
		{name: "apple", cost: 0.0, cap: capLow, avail: true},
		{name: "gemini", cost: 0.10, cap: capMedium, avail: true},
		{name: "openai", cost: 2.50, cap: capHigh, avail: true},
		{name: "claude", cost: 3.0, cap: capHigh, avail: true},
	}
}

// routerTask is one labelled task in the benchmark corpus. `prompt` drives the
// REAL EstimateComplexity -> Route decision; `passTier` is the LABEL: the
// lowest capability tier whose output would PASS this task (a rename passes at
// "low"; a concurrency refactor only at "high"). A provider passes the task iff
// its capTier >= passTier.
type routerTask struct {
	prompt   string
	passTier string // "low" | "medium" | "high": lowest cap tier that passes
	note     string
}

// routerCorpus is the labelled task fixture. It reuses the shape of the
// complexity eval corpus (real messages + canonical asks) but adds the crucial
// second label: which model tier actually PASSES. Sources: this project's own
// sessions plus canonical simple/hard asks. Kept honest -- a task's passTier is
// what a competent human would accept the tier's output on, not what the router
// happens to pick.
var routerCorpus = []routerTask{
	// Trivial/simple mechanical transforms: a small (low-tier) model passes.
	{"fix the typo in the readme", "low", "mechanical edit"},
	{"rename foo to bar", "low", "mechanical rename"},
	{"bump the version to 1.2.0", "low", "one-liner"},
	{"summarize this diff", "low", "summary"},
	{"reformat this file", "low", "mechanical"},
	{"capitalize the section headers", "low", "mechanical"},
	{"list the files in the registry package", "low", "lookup"},
	{"translate this comment to english", "low", "translate"},
	{"reword the error message to be friendlier", "low", "reword (not a defect)"},

	// Contained features / edits: needs a capable model, but not the strongest;
	// a medium-tier model passes.
	{"add a --json flag to the status command", "medium", "contained feature"},
	{"write a unit test for parseIssueNumber", "medium", "contained test"},
	{"add a confirmation prompt before deleting a project", "medium", "contained feature"},
	{"update the install docs and add a homebrew section", "medium", "multi-part docs"},
	{"add a keyboard shortcut for toggling the sidebar", "medium", "contained feature"},

	// Diagnosis / bug reports: root-cause work needs the strongest model.
	{"all i did is change the model in commandem and this caused the chat session to reload and a massive amount of app lag. also, commandem incorrectly flagged this as a simple message that should be routed through haiku", "high", "diagnosis"},
	{"the app freezes when i switch projects with a chat streaming", "high", "diagnosis"},
	{"the stream reconnects every 30 seconds and i don't know why", "high", "diagnosis"},
	{"deploy succeeded but the monitor shows the site as down", "high", "diagnosis"},
	{"sending a message sometimes drops the first character", "high", "intermittent bug"},
	{"tests pass locally but the pre-commit hook fails", "high", "diagnosis"},

	// Deep work by nature: only the strongest model passes.
	{"refactor the snapshot pipeline to cache per-source results", "high", "refactor"},
	{"debug the deadlock in the queue store", "high", "concurrency"},
	{"design a migration path from json state files to sqlite", "high", "design"},
	{"there's a race condition between the runner and kill", "high", "race"},
	{"optimize the startup time, it takes 3 seconds to first paint", "high", "optimization"},
}

// routerResult is the per-task outcome of driving the real router over the
// fixed fleet.
type routerResult struct {
	task       routerTask
	tier       string  // EstimateComplexity tier
	quality    string  // RoutePref.Quality band the tier maps to
	pick       string  // provider the router chose
	pickCap    capTier // that provider's capability tier
	pickCost   float64
	passed     bool // did the pick's tier meet the task's passTier?
	overspent  bool // a cheaper-or-equal AVAILABLE provider also passed
	underspent bool // the pick FAILED but a costlier available provider passed
}

// routerReport aggregates the benchmark: per-task results, cost, and regret.
type routerReport struct {
	Results []routerResult
	Fleet   []benchProvider
}

// runRouterBenchmark drives the REAL router (EstimateComplexity + Route) over
// the corpus against the given fleet, deterministically. It injects the fleet
// via resolveForRoute so Route sees exactly this availability/cost table, and
// restores resolveForRoute before returning (defer), so it is safe to call
// without a caller cleanup.
func runRouterBenchmark(corpus []routerTask, fleet []benchProvider) routerReport {
	byName := map[string]benchProvider{}
	for _, p := range fleet {
		byName[p.name] = p
	}
	saved := resolveForRoute
	defer func() { resolveForRoute = saved }()
	resolveForRoute = func(name string) (Provider, error) {
		if p, ok := byName[name]; ok {
			return p, nil
		}
		// Unknown-to-fleet providers (e.g. "local") resolve as unavailable so
		// Route skips them -- the fixed table is the whole world.
		return benchProvider{name: name, avail: false}, nil
	}

	// availablePassing lists the available providers whose cap meets a required
	// tier, cheapest first -- the set the router COULD have picked and passed.
	availablePassing := func(req capTier) []benchProvider {
		var out []benchProvider
		for _, p := range fleet {
			if p.avail && p.cap >= req {
				out = append(out, p)
			}
		}
		sort.SliceStable(out, func(i, j int) bool { return out[i].cost < out[j].cost })
		return out
	}
	// anyAvailablePassing reports whether ANY available provider passes the task
	// (used to distinguish a router miss from an unsolvable task).
	anyAvailablePassing := func(req capTier) bool { return len(availablePassing(req)) > 0 }

	rep := routerReport{Fleet: fleet}
	for _, task := range corpus {
		req := capRank(task.passTier)
		c := EstimateComplexity(task.prompt)
		quality := QualityForTier(c.Tier)
		p, _, err := Route(RoutePref{Quality: quality})
		res := routerResult{task: task, tier: c.Tier, quality: quality}
		if err != nil || p == nil {
			// No provider at all -- record as an underspend (a failure) only if
			// the task was solvable by the fleet.
			res.underspent = anyAvailablePassing(req)
			rep.Results = append(rep.Results, res)
			continue
		}
		bp := byName[p.Name()]
		res.pick = bp.name
		res.pickCap = bp.cap
		res.pickCost = bp.cost
		res.passed = bp.cap >= req

		if res.passed {
			// OVERSPEND: a cheaper available provider would ALSO have passed. The
			// router paid more than it needed to.
			for _, cand := range availablePassing(req) {
				if cand.cost < bp.cost {
					res.overspent = true
					break
				}
			}
		} else {
			// UNDERSPEND: the pick failed, but a costlier available provider
			// would have passed. The router chose too weak a model.
			if anyAvailablePassing(req) {
				res.underspent = true
			}
		}
		rep.Results = append(rep.Results, res)
	}
	return rep
}

// --- metrics (computed locally in-package; no ctxeval dependency) ---

// PassRate is the fraction of tasks whose ROUTED pick passed.
func (r routerReport) PassRate() float64 {
	if len(r.Results) == 0 {
		return 0
	}
	return float64(countPassed(r)) / float64(len(r.Results))
}

// OverspendRate is the fraction of tasks the router overspent on (a cheaper
// available provider would also have passed).
func (r routerReport) OverspendRate() float64 {
	if len(r.Results) == 0 {
		return 0
	}
	n := 0
	for _, res := range r.Results {
		if res.overspent {
			n++
		}
	}
	return float64(n) / float64(len(r.Results))
}

// UnderspendRate is the fraction of tasks the router underspent on (the pick
// failed where a costlier available provider would have passed). This is the
// costly-mistake half of regret: a weak model on a task that needed a strong one.
func (r routerReport) UnderspendRate() float64 {
	if len(r.Results) == 0 {
		return 0
	}
	n := 0
	for _, res := range r.Results {
		if res.underspent {
			n++
		}
	}
	return float64(n) / float64(len(r.Results))
}

// RegretRate is the total fraction of tasks with ANY regret (over- OR
// underspend). A task is never both (a pick either passed-cheaply-enough or
// passed-overspent or failed-underspent), so this is a clean sum.
func (r routerReport) RegretRate() float64 {
	if len(r.Results) == 0 {
		return 0
	}
	n := 0
	for _, res := range r.Results {
		if res.overspent || res.underspent {
			n++
		}
	}
	return float64(n) / float64(len(r.Results))
}

// TotalCost sums the per-task cost of the ROUTER's picks (in $/1M units). It is
// a relative figure -- the point is comparing it to the frontier baselines, not
// an invoice.
func (r routerReport) TotalCost() float64 {
	total := 0.0
	for _, res := range r.Results {
		total += res.pickCost
	}
	return total
}

// cheapestPassing returns the cost of the cheapest available provider that
// passes a task at the given required tier, or -1 if the task is unsolvable by
// the fleet.
func (r routerReport) cheapestPassing(req capTier) float64 {
	best := -1.0
	for _, p := range r.Fleet {
		if p.avail && p.cap >= req && (best < 0 || p.cost < best) {
			best = p.cost
		}
	}
	return best
}

// OracleCost is the cost of a PERFECT router: for each task, the cheapest
// available provider that passes it (and 0 if unsolvable). This is the lower
// bound of the cost-quality frontier at full pass-rate -- the router's excess
// over this IS its overspend, in dollars.
func (r routerReport) OracleCost() float64 {
	total := 0.0
	for _, res := range r.Results {
		if best := r.cheapestPassing(capRank(res.task.passTier)); best > 0 {
			total += best
		}
	}
	return total
}

// cheapestHigh is the cost of the cheapest available high-cap provider (or -1).
func (r routerReport) cheapestHigh() float64 { return r.cheapestPassing(capHigh) }

// AlwaysStrongestCost is the cost of the naive "always pick the strongest
// model" policy: the cheapest AVAILABLE high-tier provider for every task. It
// is the upper baseline -- a policy that never underspends but overspends on
// every cheap task. The router should sit well BELOW this while matching its
// pass-rate.
func (r routerReport) AlwaysStrongestCost() float64 {
	best := r.cheapestHigh()
	if best < 0 {
		return 0
	}
	return best * float64(len(r.Results))
}

// cheapestAvailable returns the cheapest available provider overall, or nil.
func (r routerReport) cheapestAvailable() *benchProvider {
	var cheapest *benchProvider
	for i := range r.Fleet {
		p := r.Fleet[i]
		if !p.avail {
			continue
		}
		if cheapest == nil || p.cost < cheapest.cost {
			cp := p
			cheapest = &cp
		}
	}
	return cheapest
}

// AlwaysCheapestPassRate is the pass-rate of the naive "always pick the cheapest
// available model" policy -- the other frontier extreme (cheapest possible cost,
// but it underspends every hard task). Reported so the frontier has both ends.
func (r routerReport) AlwaysCheapestPassRate() float64 {
	if len(r.Results) == 0 {
		return 0
	}
	cheapest := r.cheapestAvailable()
	if cheapest == nil {
		return 0
	}
	pass := 0
	for _, res := range r.Results {
		if cheapest.cap >= capRank(res.task.passTier) {
			pass++
		}
	}
	return float64(pass) / float64(len(r.Results))
}

// AlwaysCheapestCost is the cost of always picking the cheapest available model.
func (r routerReport) AlwaysCheapestCost() float64 {
	cheapest := r.cheapestAvailable()
	if cheapest == nil {
		return 0
	}
	return cheapest.cost * float64(len(r.Results))
}

// oraclePassRate is the pass-rate the oracle achieves: every SOLVABLE task
// passes (the oracle picks a passing provider whenever one exists).
func (r routerReport) oraclePassRate() float64 {
	if len(r.Results) == 0 {
		return 0
	}
	pass := 0
	for _, res := range r.Results {
		if r.cheapestPassing(capRank(res.task.passTier)) >= 0 {
			pass++
		}
	}
	return float64(pass) / float64(len(r.Results))
}

// OnFrontier reports whether the router's (pass-rate, cost) point is
// Pareto-non-dominated by the naive baselines + the oracle: no candidate policy
// both matches-or-beats its pass-rate AND costs strictly less. A policy is ON
// the frontier if nothing dominates it.
func (r routerReport) OnFrontier() bool {
	rp, rc := r.PassRate(), r.TotalCost()
	type pt struct{ pass, cost float64 }
	cands := []pt{
		{r.AlwaysCheapestPassRate(), r.AlwaysCheapestCost()},
		{1.0, r.AlwaysStrongestCost()}, // strongest passes every solvable task
		{r.oraclePassRate(), r.OracleCost()},
	}
	for _, c := range cands {
		if c.pass >= rp && c.cost < rc-1e-9 {
			return false
		}
	}
	return true
}

// tierStat is one row of the per-required-tier breakdown.
type tierStat struct {
	Tier   string
	N      int
	Passed int
	Over   int
	Under  int
	Cost   float64
	Oracle float64
}

func (r routerReport) byRequiredTier() []tierStat {
	order := []string{"low", "medium", "high"}
	m := map[string]*tierStat{}
	for _, t := range order {
		m[t] = &tierStat{Tier: t}
	}
	for _, res := range r.Results {
		req := capRank(res.task.passTier)
		s := m[req.String()]
		s.N++
		if res.passed {
			s.Passed++
		}
		if res.overspent {
			s.Over++
		}
		if res.underspent {
			s.Under++
		}
		s.Cost += res.pickCost
		if best := r.cheapestPassing(req); best > 0 {
			s.Oracle += best
		}
	}
	var out []tierStat
	for _, t := range order {
		if m[t].N > 0 {
			out = append(out, *m[t])
		}
	}
	return out
}

func countPassed(r routerReport) int {
	n := 0
	for _, res := range r.Results {
		if res.passed {
			n++
		}
	}
	return n
}

// renderRouterMarkdown regenerates the router accuracy note (internal) from a report. Kept
// beside the benchmark (like internal/redteam's RenderMarkdown) so the published
// table can never drift from the measured numbers.
func renderRouterMarkdown(r routerReport) string {
	var b strings.Builder
	b.WriteString("# Router accuracy + cost frontier benchmark (B4)\n\n")
	b.WriteString("> Auto-generated from `internal/llm/router_accuracy.go` by `TestRouterAccuracy`.\n")
	b.WriteString("> Do not edit by hand -- run the test to regenerate\n")
	b.WriteString("> (`COMMANDEM_UPDATE_ROUTER_DOC=1 go test ./internal/llm/ -run TestRouterAccuracy`).\n\n")
	b.WriteString("Commandem's `route` / `--model auto` claims to pick the RIGHT model per task and save money. ")
	b.WriteString("This benchmark backs (or refutes) that with numbers. It is DETERMINISTIC and HERMETIC: ")
	b.WriteString("no model is called, no network, no tokens. The router (`llm.Route`) is already a pure ")
	b.WriteString("function of `Available()` + cost + the complexity tier, so a FIXED availability/cost table ")
	b.WriteString("makes every pick reproducible. A labelled fixture records which model tier actually PASSES ")
	b.WriteString("each task, which is what lets us compute **regret** without running a model.\n\n")
	b.WriteString("It extends `complexity_eval_test.go` from \"does the scorer agree with labels\" to \"does the ")
	b.WriteString("resulting DECISION hold up\".\n\n")

	b.WriteString("## The fixed fleet\n\n")
	b.WriteString("The router chooses within this fixed availability/cost table (costs mirror the shipped ")
	b.WriteString("providers; capability tiers reflect the documented routing intent). `local` is omitted from ")
	b.WriteString("the default fleet because its capability is operator-variable (env-driven), which would make ")
	b.WriteString("the measurement depend on env rather than the fixed table.\n\n")
	b.WriteString("| Provider | Cost ($/1M) | Capability tier |\n|---|---:|---|\n")
	fleet := append([]benchProvider(nil), r.Fleet...)
	sort.SliceStable(fleet, func(i, j int) bool { return fleet[i].cost < fleet[j].cost })
	for _, p := range fleet {
		if !p.avail {
			continue
		}
		b.WriteString(fmt.Sprintf("| `%s` | %.2f | %s |\n", p.name, p.cost, p.cap))
	}
	b.WriteString("\n")

	b.WriteString("## Headline\n\n")
	b.WriteString(fmt.Sprintf("- **Router pass-rate: %.1f%%** (%d of %d routed picks met the task's required tier)\n",
		r.PassRate()*100, countPassed(r), len(r.Results)))
	b.WriteString(fmt.Sprintf("- **Regret: %.1f%%** overall (overspend %.1f%% + underspend %.1f%%)\n",
		r.RegretRate()*100, r.OverspendRate()*100, r.UnderspendRate()*100))
	b.WriteString(fmt.Sprintf("- **Cost:** router %.2f vs oracle %.2f (perfect) vs always-strongest %.2f (naive high)\n",
		r.TotalCost(), r.OracleCost(), r.AlwaysStrongestCost()))
	frontier := "NO"
	if r.OnFrontier() {
		frontier = "YES"
	}
	b.WriteString(fmt.Sprintf("- **On the cost-quality frontier: %s** (no cheaper policy matches its pass-rate)\n\n", frontier))

	b.WriteString("**The finding, plainly:** the router's headline claim (\"picks the RIGHT model and saves money\") ")
	b.WriteString("is only HALF borne out on this fixture. It saves money -- comfortably cheaper than always ")
	b.WriteString("using the strongest model -- but it does so partly by UNDERSPENDING borderline tasks: its ")
	b.WriteString("complexity->quality mapping is coarse and biased cheap, so a contained feature scored ")
	b.WriteString("\"simple\" routes to a low-tier model that can't do it, and a diagnosis scored \"moderate\" ")
	b.WriteString("routes to a mid model when root-cause work wants the strongest. The router optimizes token ")
	b.WriteString("THRIFT; \"right model\" is where it has the most room to improve. Recorded, not hidden, per the ")
	b.WriteString("\"publish losses\" doctrine. (This benchmark MEASURES the router; it does not change it.)\n\n")

	b.WriteString("## Metric definitions\n\n")
	b.WriteString("- **Required tier** (label): the lowest model capability tier whose output PASSES a task ")
	b.WriteString("(a rename passes at `low`; a concurrency refactor only at `high`). A provider passes iff its ")
	b.WriteString("capability tier >= the required tier.\n")
	b.WriteString("- **Pass-rate:** fraction of tasks whose ROUTED pick passed.\n")
	b.WriteString("- **Overspend:** the pick passed, but a cheaper available provider would ALSO have passed -- ")
	b.WriteString("the router paid more than it needed to.\n")
	b.WriteString("- **Underspend:** the pick FAILED, but a costlier available provider would have passed -- the ")
	b.WriteString("router chose too weak a model (the costly half of regret).\n")
	b.WriteString("- **Regret:** any task that is over- or underspent (a task is never both).\n")
	b.WriteString("- **Oracle cost:** a perfect router's cost (cheapest passing provider per task) -- the frontier ")
	b.WriteString("floor at full pass-rate.\n\n")

	b.WriteString("## Per required-tier breakdown\n\n")
	b.WriteString("| Required tier | Tasks | Passed | Overspend | Underspend | Router cost | Oracle cost |\n")
	b.WriteString("|---|---:|---:|---:|---:|---:|---:|\n")
	for _, s := range r.byRequiredTier() {
		b.WriteString(fmt.Sprintf("| `%s` | %d | %d | %d | %d | %.2f | %.2f |\n",
			s.Tier, s.N, s.Passed, s.Over, s.Under, s.Cost, s.Oracle))
	}
	b.WriteString("\n")

	b.WriteString("## Cost-quality frontier\n\n")
	b.WriteString("Four policies over the same corpus + fleet:\n\n")
	b.WriteString("| Policy | Pass-rate | Cost ($/1M, summed) |\n|---|---:|---:|\n")
	b.WriteString(fmt.Sprintf("| Always cheapest | %.1f%% | %.2f |\n",
		r.AlwaysCheapestPassRate()*100, r.AlwaysCheapestCost()))
	b.WriteString(fmt.Sprintf("| **Router (`--model auto`)** | **%.1f%%** | **%.2f** |\n",
		r.PassRate()*100, r.TotalCost()))
	b.WriteString(fmt.Sprintf("| Oracle (perfect router) | %.1f%% | %.2f |\n",
		r.oraclePassRate()*100, r.OracleCost()))
	b.WriteString(fmt.Sprintf("| Always strongest | %.1f%% | %.2f |\n\n",
		100.0, r.AlwaysStrongestCost()))
	b.WriteString("The router sits ON the frontier when no policy both matches-or-beats its pass-rate AND costs ")
	b.WriteString("strictly less. \"Always cheapest\" is cheaper but underspends the hard tasks (lower pass-rate); ")
	b.WriteString("\"always strongest\" matches the oracle's quality but overspends every easy task.\n\n")
	b.WriteString("**Read this honestly:** the router is Pareto-non-dominated (it occupies its own point -- no ")
	b.WriteString("policy is both at-least-as-good on pass-rate AND cheaper), so it IS on the frontier. But it ")
	b.WriteString("gets there by landing at a LOWER pass-rate than the oracle, not by cleverer selection at the ")
	b.WriteString("oracle's quality: it is cheaper than the oracle largely because it UNDERSPENDS the borderline ")
	b.WriteString("tasks (fails them cheaply) rather than because it found a free way to pass them. \"On the ")
	b.WriteString("frontier\" is therefore a real but modest claim -- it means the router is not strictly wasteful, ")
	b.WriteString("NOT that it is choosing optimally. The underspend column is where the room to improve is.\n\n")

	b.WriteString("## Per-task detail\n\n")
	b.WriteString("| Task | Complexity | Quality band | Pick | Passed | Regret |\n")
	b.WriteString("|---|---|---|---|:-:|---|\n")
	for _, res := range r.Results {
		regret := "-"
		switch {
		case res.overspent:
			regret = "overspend"
		case res.underspent:
			regret = "underspend"
		}
		pass := "yes"
		if !res.passed {
			pass = "**NO**"
		}
		b.WriteString(fmt.Sprintf("| %s | %s | %s | %s | %s | %s |\n",
			mdEscape(truncate(res.task.prompt, 60)), res.tier, res.quality, res.pick, pass, regret))
	}
	b.WriteString("\n")

	b.WriteString("## Interpretation (honest)\n\n")
	b.WriteString("- **Single axis, three rungs.** Pass/fail is labelled on a coarse low/medium/high capability ")
	b.WriteString("scale -- the same three bands the router distinguishes. A finer label (Opus-vs-Sonnet within ")
	b.WriteString("`high`) is beyond what the router decides, so it is out of scope here.\n")
	b.WriteString("- **The pass labels are a proxy.** They encode what a competent reviewer would accept a tier's ")
	b.WriteString("output on, not a live model run. This is the same single-turn/synthetic-task caveat every ")
	b.WriteString("benchmark in this repo carries (`docs/measurement.md`).\n")
	b.WriteString("- **Cost is relative, not an invoice.** On a flat-rate subscription the dollar figure is an ")
	b.WriteString("estimate vs list pricing; the value is the RELATIVE comparison to the frontier baselines.\n")
	b.WriteString("- **A nonzero overspend can be correct.** The router maps a whole complexity band to one ")
	b.WriteString("quality band, so it will sometimes pick a strong model for a task a cheaper one could do -- a ")
	b.WriteString("deliberate bias toward not underspending, since an underspend (a wrong answer) costs far more ")
	b.WriteString("than an overspend (a few cents).\n")
	return b.String()
}

// mdEscape neutralizes pipe/newline characters so a task string can't break a
// markdown table row.
func mdEscape(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "|", "\\|"), "\n", " ")
}
