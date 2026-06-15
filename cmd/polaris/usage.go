package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/example-org/private-repo/internal/agents"
	"github.com/example-org/private-repo/internal/registry"
	"github.com/example-org/private-repo/internal/sources/claude"
	"github.com/example-org/private-repo/internal/store"
)

// usageRow is one project's Claude usage; embedding flattens
// claude.Stats into the JSON ({name, sessions, user_messages, …}).
type usageRow struct {
	Name string `json:"name"`
	claude.Stats
}

// windowReport is consumption within the current rate-limit rolling
// window, derived from claude's own resets_at. Hard accounting of
// polaris-observed runs - NOT a quota percentage (no headroom API).
type windowReport struct {
	Type     string       `json:"type"`
	Status   string       `json:"status"`
	Overage  bool         `json:"overage"`
	ResetsAt string       `json:"resets_at"` // RFC3339
	Stale    bool         `json:"stale"`     // window already rolled
	Consumed claude.Stats `json:"consumed"`
	// Empirical estimate (phase 3). Nil until >=1 overage-flip has
	// ever been observed. PctUsed is an UPPER bound (vs the median
	// observed limit-hit) - polaris-observed proxy, not ground truth.
	Estimate *agents.QuotaEstimate `json:"estimate,omitempty"`
	PctUsed  int                   `json:"pct_used,omitempty"`
}

type usageReport struct {
	Total    claude.Stats  `json:"total"`
	Window   *windowReport `json:"window,omitempty"`
	Projects []usageRow    `json:"projects"`
	// Ground-truth subscription usage harvested by `polaris statusline`
	// (the REAL Claude /usage numbers). Nil unless the statusline is
	// installed and has fired; consumers prefer it over the estimate above.
	Real *claudeRealUsage `json:"claude,omitempty"`
}

// quotaSample is one persisted ceiling observation: polaris-observed
// output tokens consumed in a past window UP TO the moment its
// included allowance was hit. Cached so each window is measured once.
type quotaSample struct {
	ResetsAt  string `json:"resets_at"`
	FlipTS    string `json:"flip_ts"`
	OutTokens int64  `json:"out_tokens"`
}

func quotaSamplesPath() string {
	return filepath.Join(stateDir(), "quota_samples.jsonl")
}

// maxQuotaSamples bounds the cache file (it was append-only and grew
// forever). Plenty for a stable empirical estimate; newest windows
// win on overflow.
const maxQuotaSamples = 50

// estimateQuota measures any not-yet-cached overage-flip windows
// (bounded to the most recent maxQuotaSamples) and returns the
// empirical estimate. Each window's sample is polaris-observed output tokens in
// [Start, FlipTS] across all registered projects - a conservative
// lower bound on the true ceiling. The cache is keyed by window, so a
// window is measured exactly ONCE; an uncached batch is computed in a
// single transcript pass per project (claude.AggregateRanges), not
// one full re-parse per window.
func estimateQuota(configs []registry.ProjectConfig) agents.QuotaEstimate {
	flips := agents.RateLimitFlips()
	if len(flips) > maxQuotaSamples {
		flips = flips[:maxQuotaSamples]
	}
	cached := loadQuotaSamples() // resets_at -> sample

	var ranges []claude.TimeRange
	var pending []agents.QuotaWindow
	for _, w := range flips {
		if _, ok := cached[w.ResetsAt.UTC().Format(time.RFC3339)]; ok {
			continue
		}
		ranges = append(ranges, claude.TimeRange{Since: w.Start, Until: w.FlipTS})
		pending = append(pending, w)
	}
	if len(ranges) > 0 {
		sum := make([]int64, len(ranges))
		for _, c := range configs {
			if outs, err := claude.AggregateRanges(c.WorkingDir, ranges); err == nil {
				for i, v := range outs {
					sum[i] += v
				}
			}
		}
		added := false
		for i, w := range pending {
			// A 0-token sample (empty/erroring registry, or a window
			// predating any local transcript) is "not yet
			// measurable", not "the ceiling was 0" — caching it would
			// crush MedianOut and make PctUsed explode. Leave it
			// uncached so it's retried next run.
			if sum[i] <= 0 {
				continue
			}
			cached[w.ResetsAt.UTC().Format(time.RFC3339)] = quotaSample{
				ResetsAt:  w.ResetsAt.UTC().Format(time.RFC3339),
				FlipTS:    w.FlipTS.UTC().Format(time.RFC3339),
				OutTokens: sum[i],
			}
			added = true
		}
		if added {
			saveQuotaSamples(cached)
		}
	}

	outs := make([]int64, 0, len(cached))
	for _, s := range cached {
		outs = append(outs, s.OutTokens)
	}
	return agents.EstimateFromSamples(outs)
}

func loadQuotaSamples() map[string]quotaSample {
	m := map[string]quotaSample{}
	raw, err := os.ReadFile(quotaSamplesPath())
	if err != nil {
		return m
	}
	for _, ln := range store.SplitLines(raw) {
		var s quotaSample
		if json.Unmarshal(ln, &s) == nil && s.ResetsAt != "" {
			m[s.ResetsAt] = s // dedup by window; last line wins
		}
	}
	return m
}

// saveQuotaSamples rewrites the cache atomically, deduped (map) and
// bounded to the maxQuotaSamples newest windows by ResetsAt. Replaces
// the old unbounded append-only writer.
func saveQuotaSamples(m map[string]quotaSample) {
	all := make([]quotaSample, 0, len(m))
	for _, s := range m {
		all = append(all, s)
	}
	sort.Slice(all, func(i, j int) bool { return all[i].ResetsAt > all[j].ResetsAt })
	if len(all) > maxQuotaSamples {
		all = all[:maxQuotaSamples]
	}
	var buf []byte
	for _, s := range all {
		line, err := json.Marshal(s)
		if err != nil {
			continue
		}
		buf = append(buf, line...)
		buf = append(buf, '\n')
	}
	_ = store.WriteAtomic(quotaSamplesPath(), buf, 0o644) // best-effort prune; stale samples are harmless
}

// cmdUsage aggregates Claude usage across EVERY registered project -
// the closest obtainable thing to "total current usage." (Anthropic
// exposes no subscription-quota/headroom API; this is consumption, not
// remaining allowance.) Read-only; reuses claude.Aggregate.
func cmdUsage(args []string) int {
	fs := flag.NewFlagSet("usage", flag.ContinueOnError)
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), "Usage: polaris usage [--json]")
		fmt.Fprintln(fs.Output(),
			"  Claude usage (your vs agent messages, tokens, sessions)")
		fmt.Fprintln(fs.Output(),
			"  summed across all registered projects, plus a per-project breakdown.")
		fs.PrintDefaults()
	}
	jsonOut := fs.Bool("json", false, "Emit JSON.")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	configs, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return 1
	}

	var rep usageReport

	// Current rolling window from claude's own telemetry (phase 1's
	// persisted resets_at). When known, the same single pass that
	// computes all-time also sums consumption since the window start.
	win, haveWin := agents.LatestWindow()
	since := time.Time{}
	if haveWin {
		since = win.Start
		rep.Window = &windowReport{
			Type: win.Type, Status: win.Status, Overage: win.Overage,
			ResetsAt: win.ResetsAt.UTC().Format(time.RFC3339),
			Stale:    win.Stale,
		}
	}

	for _, c := range configs {
		st, w, aerr := claude.AggregateWithWindow(c.WorkingDir, since)
		if aerr != nil {
			// Don't trust a partial parse — but don't drop the project
			// silently either: a scan failure (e.g. an over-long
			// transcript line) would otherwise vanish from the totals
			// with zero signal.
			fmt.Fprintf(os.Stderr,
				"polaris: warning: skipped %q usage (%v)\n", c.Name, aerr)
			continue
		}
		rep.Total.Sessions += st.Sessions
		rep.Total.UserMessages += st.UserMessages
		rep.Total.AssistantMessages += st.AssistantMessages
		rep.Total.InputTokens += st.InputTokens
		rep.Total.OutputTokens += st.OutputTokens
		if rep.Window != nil {
			rep.Window.Consumed.Sessions += w.Sessions
			rep.Window.Consumed.UserMessages += w.UserMessages
			rep.Window.Consumed.AssistantMessages += w.AssistantMessages
			rep.Window.Consumed.InputTokens += w.InputTokens
			rep.Window.Consumed.OutputTokens += w.OutputTokens
		}
		rep.Projects = append(rep.Projects, usageRow{Name: c.Name, Stats: st})
	}
	// Empirical headroom estimate (phase 3) - only when there's a
	// current window AND at least one overage-flip was ever observed.
	if rep.Window != nil {
		if est := estimateQuota(configs); est.Samples > 0 {
			rep.Window.Estimate = &est
			if est.MedianOut > 0 {
				p := int(rep.Window.Consumed.OutputTokens * 100 / est.MedianOut)
				if p < 0 {
					p = 0
				}
				if p > 999 {
					p = 999
				}
				rep.Window.PctUsed = p
			}
		}
	}

	// Ground-truth subscription usage (the REAL Claude /usage numbers),
	// harvested by `polaris statusline` if installed. Preferred over the
	// estimate above.
	rep.Real = loadClaudeRealUsage()

	// Busiest first (by output tokens - the work the agent produced).
	sort.Slice(rep.Projects, func(i, j int) bool {
		return rep.Projects[i].OutputTokens > rep.Projects[j].OutputTokens
	})

	if *jsonOut {
		return emitJSON(rep)
	}
	if r := rep.Real; r != nil {
		fmt.Println("  Claude subscription (live, from /usage)")
		if w := r.FiveHour; w != nil {
			fmt.Printf("    5-hour window       %.0f%% used\n", w.UsedPercentage)
		}
		if w := r.SevenDay; w != nil {
			fmt.Printf("    7-day window        %.0f%% used\n", w.UsedPercentage)
		}
		if w := r.SevenDayOpus; w != nil {
			fmt.Printf("    7-day Opus          %.0f%% used\n", w.UsedPercentage)
		}
		fmt.Println()
	}
	t := rep.Total
	fmt.Printf("Claude usage across %d projects\n\n", len(rep.Projects))
	fmt.Println("  Total")
	fmt.Printf("    sessions            %d\n", t.Sessions)
	fmt.Printf("    your messages       %s\n", commifyInt64(int64(t.UserMessages)))
	fmt.Printf("    agent messages      %s\n", commifyInt64(int64(t.AssistantMessages)))
	fmt.Printf("    input tokens        %s\n", commifyInt64(t.InputTokens))
	fmt.Printf("    output tokens       %s\n", commifyInt64(t.OutputTokens))
	fmt.Println()
	if w := rep.Window; w != nil {
		c := w.Consumed
		hdr := fmt.Sprintf("Current %s window", w.Type)
		if w.Stale {
			hdr = fmt.Sprintf("Last %s window (rolled - run a chat to refresh)", w.Type)
		}
		fmt.Printf("  %s\n", hdr)
		if reset, perr := time.Parse(time.RFC3339, w.ResetsAt); perr == nil {
			fmt.Printf("    resets              %s\n",
				reset.Local().Format("Mon 3:04 PM"))
		}
		if w.Overage {
			fmt.Println("    overage             YES (included allowance spent)")
		}
		fmt.Printf("    your messages       %s\n", commifyInt64(int64(c.UserMessages)))
		fmt.Printf("    agent messages      %s\n", commifyInt64(int64(c.AssistantMessages)))
		fmt.Printf("    input tokens        %s\n", commifyInt64(c.InputTokens))
		fmt.Printf("    output tokens       %s\n", commifyInt64(c.OutputTokens))
		if e := w.Estimate; e != nil {
			wsfx := "s"
			if e.Samples == 1 {
				wsfx = ""
			}
			fmt.Printf("    est. headroom       ~ >=%d%% used  (median limit-hit ~%s out-tok over %d window%s; range %s-%s)\n",
				w.PctUsed, commifyInt64(e.MedianOut), e.Samples,
				wsfx, commifyInt64(e.MinOut), commifyInt64(e.MaxOut))
		} else {
			fmt.Println("    est. headroom       unknown (no observed limit-hit yet)")
		}
		fmt.Println("    (polaris-observed proxy; claude.ai / other CLI not counted - that page is ground truth)")
		fmt.Println()
	}
	for _, p := range rep.Projects {
		if p.Sessions == 0 {
			continue
		}
		fmt.Printf("  %-26s %4d sess | you %s / agent %s | out %s tok\n",
			p.Name, p.Sessions,
			commifyInt64(int64(p.UserMessages)),
			commifyInt64(int64(p.AssistantMessages)),
			commifyInt64(p.OutputTokens))
	}
	return 0
}
