package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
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
}

type usageReport struct {
	Total    claude.Stats  `json:"total"`
	Window   *windowReport `json:"window,omitempty"`
	Projects []usageRow    `json:"projects"`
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
		fmt.Println("    (polaris-observed runs only; claude.ai / other CLI not counted)")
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
