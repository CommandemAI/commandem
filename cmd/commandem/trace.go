package main

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/example-org/private-repo/internal/checks"
	"github.com/example-org/private-repo/internal/registry"
	"github.com/example-org/private-repo/internal/sessiontrace"
	"github.com/example-org/private-repo/internal/sources/claude"
)

// cmdTrace reconstructs what an agent actually DID in a session: the prompts you
// sent and every tool it ran (key arg, error status, latency), recovered from
// the on-disk transcript. The power-user "trace/replay" inspector, native to
// polaris's session history.
//
//   - `trace <project>`              timeline of the latest session
//   - `trace <project> --session ID` a specific session (id prefix ok)
//   - `trace <project> --stats`      tool histogram across ALL the project's
//     sessions (the queryable interaction log)
//   - `-n N` tail the last N events (default 40); `--all` shows everything.
func cmdTrace(cmd *cobra.Command, args []string) int {
	sessionID, _ := cmd.Flags().GetString("session")
	stats, _ := cmd.Flags().GetBool("stats")
	all, _ := cmd.Flags().GetBool("all")
	n, _ := cmd.Flags().GetInt("limit")
	jsonOut, _ := cmd.Flags().GetBool("json")

	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "commandem: `polaris trace` requires a single project pattern.")
		return 2
	}

	configs, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	cfg, err := checks.MatchConfig(args[0], configs)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	sessions, err := claude.Sessions(cfg.WorkingDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: reading sessions for %s: %v\n", cfg.Name, err)
		return 1
	}
	if len(sessions) == 0 {
		fmt.Printf("No Claude sessions for %s (%s).\n", cfg.Name, cfg.WorkingDir)
		return 0
	}

	// Project-wide stats: aggregate every session's tool histogram.
	if stats && sessionID == "" {
		return traceProjectStats(cfg.Name, sessions, jsonOut)
	}

	// Single session: latest by default, else the id-prefix match.
	target := sessions[0]
	if sessionID != "" {
		matches := 0
		for _, s := range sessions {
			if s.ID == sessionID || strings.HasPrefix(s.ID, sessionID) {
				target = s
				matches++
				if s.ID == sessionID {
					matches = 1 // exact wins outright
					break
				}
			}
		}
		if matches == 0 {
			fmt.Fprintf(os.Stderr, "commandem: no session %q for %s.\n", sessionID, cfg.Name)
			return 1
		}
		if matches > 1 {
			fmt.Fprintf(os.Stderr, "commandem: session prefix %q is ambiguous for %s.\n", sessionID, cfg.Name)
			return 1
		}
	}

	tr, err := sessiontrace.Parse(target.Path, target.ID)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: parsing session: %v\n", err)
		return 1
	}
	if jsonOut {
		return emitJSON(map[string]any{"project": cfg.Name, "trace": tr})
	}
	printTrace(cfg.Name, tr, stats, all, n)
	return 0
}

func traceProjectStats(project string, sessions []claude.Session, jsonOut bool) int {
	counts := map[string]int{}
	var prompts, toolCalls, errCount int
	for _, s := range sessions {
		tr, err := sessiontrace.Parse(s.Path, s.ID)
		if err != nil {
			continue
		}
		prompts += tr.Prompts
		toolCalls += tr.ToolCalls
		errCount += tr.Errors
		for k, v := range tr.ToolCounts {
			counts[k] += v
		}
	}
	if jsonOut {
		return emitJSON(map[string]any{
			"project": project, "sessions": len(sessions), "prompts": prompts,
			"tool_calls": toolCalls, "errors": errCount, "tool_counts": counts,
		})
	}
	fmt.Printf("%s - %d sessions, %d prompts, %d tool calls (%d errored)\n\n",
		project, len(sessions), prompts, toolCalls, errCount)
	printHistogram(counts)
	return 0
}

func printTrace(project string, tr sessiontrace.Trace, stats, all bool, n int) {
	title := tr.Title
	if title == "" {
		title = "(untitled)"
	}
	dur := ""
	if d := tr.Duration(); d > 0 {
		dur = ", " + humanDur(d)
	}
	fmt.Printf("%s - session %s - %q\n", project, shortID(tr.SessionID), title)
	fmt.Printf("%d prompts, %d tool calls (%d errored)%s\n\n", tr.Prompts, tr.ToolCalls, tr.Errors, dur)

	if stats {
		printHistogram(tr.ToolCounts)
		return
	}

	events := tr.Events
	if !all && n > 0 && len(events) > n {
		fmt.Printf("(showing last %d of %d events; --all for the full trace)\n", n, len(events))
		events = events[len(events)-n:]
	}
	for _, e := range events {
		if e.Kind == "prompt" {
			fmt.Printf("\n● you: %s\n", e.Detail)
			continue
		}
		mark := " "
		if e.IsError {
			mark = "✗"
		}
		lat := ""
		if e.Dur > 0 {
			lat = "  " + humanDur(e.Dur)
		}
		fmt.Printf("  %s %-12s %s%s\n", mark, e.Tool, e.Detail, lat)
	}
}

// printHistogram renders a tool-frequency bar chart sorted by count desc.
func printHistogram(counts map[string]int) {
	if len(counts) == 0 {
		fmt.Println("(no tool calls)")
		return
	}
	type kv struct {
		name string
		n    int
	}
	pairs := make([]kv, 0, len(counts))
	max := 0
	for k, v := range counts {
		pairs = append(pairs, kv{k, v})
		if v > max {
			max = v
		}
	}
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].n != pairs[j].n {
			return pairs[i].n > pairs[j].n
		}
		return pairs[i].name < pairs[j].name
	})
	for _, p := range pairs {
		bar := 1
		if max > 0 {
			bar = 1 + (p.n*24)/max
		}
		fmt.Printf("  %-14s %5d  %s\n", p.name, p.n, strings.Repeat("█", bar))
	}
}

func humanDur(d time.Duration) string {
	switch {
	case d < time.Second:
		return fmt.Sprintf("%dms", d.Milliseconds())
	case d < time.Minute:
		return fmt.Sprintf("%.1fs", d.Seconds())
	case d < time.Hour:
		return fmt.Sprintf("%dm%ds", int(d.Minutes()), int(d.Seconds())%60)
	default:
		return fmt.Sprintf("%dh%dm", int(d.Hours()), int(d.Minutes())%60)
	}
}
