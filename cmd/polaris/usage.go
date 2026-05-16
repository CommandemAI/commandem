package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"sort"

	"github.com/example-org/private-repo/internal/registry"
	"github.com/example-org/private-repo/internal/sources/claude"
)

// usageRow is one project's Claude usage; embedding flattens
// claude.Stats into the JSON ({name, sessions, user_messages, …}).
type usageRow struct {
	Name string `json:"name"`
	claude.Stats
}

type usageReport struct {
	Total    claude.Stats `json:"total"`
	Projects []usageRow   `json:"projects"`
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
	for _, c := range configs {
		st, aerr := claude.Aggregate(c.WorkingDir)
		if aerr != nil {
			continue
		}
		rep.Total.Sessions += st.Sessions
		rep.Total.UserMessages += st.UserMessages
		rep.Total.AssistantMessages += st.AssistantMessages
		rep.Total.InputTokens += st.InputTokens
		rep.Total.OutputTokens += st.OutputTokens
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
