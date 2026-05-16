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
)

// usageRow is one project's Claude usage; embedding flattens
// claude.Stats into the JSON ({name, sessions, user_messages, …}).
type usageRow struct {
	Name string `json:"name"`
	claude.Stats
}

// windowReport is consumption within the current rate-limit rolling
// window, derived from claude's own resets_at. Hard accounting of
// polaris-observed runs — NOT a quota percentage (no headroom API).
type windowReport struct {
	Type     string       `json:"type"`
	Status   string       `json:"status"`
	Overage  bool         `json:"overage"`
	ResetsAt string       `json:"resets_at"` // RFC3339
	Stale    bool         `json:"stale"`     // window already rolled
	Consumed claude.Stats `json:"consumed"`
	// Empirical estimate (phase 3). Nil until ≥1 overage-flip has
	// ever been observed. PctUsed is an UPPER bound (vs the median
	// observed limit-hit) — polaris-observed proxy, not ground truth.
	Estimate *agents.QuotaEstimate `json:"estimate,omitempty"`
	PctUsed  int                   `json:"pct_used,omitempty"`
}

type usageReport struct {
	Total    claude.Stats  `json:"total"`
	Window   *windowReport `json:"window,omitempty"`
	Projects []usageRow    `json:"projects"`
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

// estimateQuota samples any not-yet-measured overage-flip windows
// (bounded to the most recent few; cached append-only) and returns
// the empirical estimate. The sample for a window is polaris-observed
// output tokens in [Start, FlipTS] across all registered projects —
// a conservative lower bound on the true ceiling.
func estimateQuota(configs []registry.ProjectConfig) agents.QuotaEstimate {
	flips := agents.RateLimitFlips()
	if len(flips) > 8 { // bound the on-demand work; newest-first
		flips = flips[:8]
	}
	seen := map[string]int64{}
	if raw, err := os.ReadFile(quotaSamplesPath()); err == nil {
		for _, ln := range splitJSONL(raw) {
			var s quotaSample
			if json.Unmarshal(ln, &s) == nil && s.ResetsAt != "" {
				seen[s.ResetsAt] = s.OutTokens
			}
		}
	}
	for _, w := range flips {
		key := w.ResetsAt.UTC().Format(time.RFC3339)
		if _, ok := seen[key]; ok {
			continue
		}
		var out int64
		for _, c := range configs {
			_, win, err := claude.AggregateWindowRange(c.WorkingDir, w.Start, w.FlipTS)
			if err == nil {
				out += win.OutputTokens
			}
		}
		seen[key] = out
		appendQuotaSample(quotaSample{
			ResetsAt: key, FlipTS: w.FlipTS.UTC().Format(time.RFC3339), OutTokens: out,
		})
	}
	outs := make([]int64, 0, len(seen))
	for _, v := range seen {
		outs = append(outs, v)
	}
	return agents.EstimateFromSamples(outs)
}

func appendQuotaSample(s quotaSample) {
	line, err := json.Marshal(s)
	if err != nil {
		return
	}
	if err := os.MkdirAll(stateDir(), 0o755); err != nil {
		return
	}
	f, err := os.OpenFile(quotaSamplesPath(),
		os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.Write(append(line, '\n'))
}

func splitJSONL(b []byte) [][]byte {
	var out [][]byte
	start := 0
	for i, c := range b {
		if c == '\n' {
			if i > start {
				out = append(out, b[start:i])
			}
			start = i + 1
		}
	}
	if start < len(b) {
		out = append(out, b[start:])
	}
	return out
}

// cmdUsage aggregates Claude usage across EVERY registered project —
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
	// Empirical headroom estimate (phase 3) — only when there's a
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

	// Busiest first (by output tokens — the work the agent produced).
	sort.Slice(rep.Projects, func(i, j int) bool {
		return rep.Projects[i].OutputTokens > rep.Projects[j].OutputTokens
	})

	if *jsonOut {
		return emitJSON(rep)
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
			hdr = fmt.Sprintf("Last %s window (rolled — run a chat to refresh)", w.Type)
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
			fmt.Printf("    est. headroom       ≈ ≥%d%% used  (median limit-hit ~%s out-tok over %d window%s; range %s–%s)\n",
				w.PctUsed, commifyInt64(e.MedianOut), e.Samples,
				wsfx, commifyInt64(e.MinOut), commifyInt64(e.MaxOut))
		} else {
			fmt.Println("    est. headroom       unknown (no observed limit-hit yet)")
		}
		fmt.Println("    (polaris-observed proxy; claude.ai / other CLI not counted — that page is ground truth)")
		fmt.Println()
	}
	for _, p := range rep.Projects {
		if p.Sessions == 0 {
			continue
		}
		fmt.Printf("  %-26s %4d sess · you %s / agent %s · out %s tok\n",
			p.Name, p.Sessions,
			commifyInt64(int64(p.UserMessages)),
			commifyInt64(int64(p.AssistantMessages)),
			commifyInt64(p.OutputTokens))
	}
	return 0
}
