package main

// `polaris monitor` performs HTTP health checks against the health_url
// declared in each project's registry entry. One-shot by default;
// --watch for continuous monitoring. Results persist to monitor.json
// and feed into `polaris status` via project.MonitorInfo.

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/example-org/private-repo/internal/monitor"
	"github.com/example-org/private-repo/internal/registry"
	"github.com/example-org/private-repo/internal/rules"
)

func cmdMonitor(args []string) int {
	flagSet := flag.NewFlagSet("monitor", flag.ContinueOnError)
	flagSet.Usage = func() {
		fmt.Fprintln(flagSet.Output(),
			"Usage: polaris monitor [pattern] [--json] [--watch] [--interval 60s] [--history]")
		fmt.Fprintln(flagSet.Output(),
			"  Checks the health_url of registered projects via HTTP GET.")
		fmt.Fprintln(flagSet.Output(),
			"  A 2xx response = up; anything else = down. Results persist to")
		fmt.Fprintln(flagSet.Output(),
			"  monitor.json and feed into `polaris status`.")
		flagSet.PrintDefaults()
	}
	jsonOut := flagSet.Bool("json", false, "Machine-readable JSON output.")
	watch := flagSet.Bool("watch", false, "Continuous monitoring (Ctrl-C to stop).")
	interval := flagSet.Duration("interval", 60*time.Second, "Polling interval for --watch.")
	history := flagSet.Bool("history", false, "Show recent check history for the matched project.")
	if err := flagSet.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	configs, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: load registry: %v\n", err)
		return 1
	}

	// Filter to projects with at least one check (legacy health_url or a
	// [[check]] entry).
	var monitored []registry.ProjectConfig
	for _, c := range configs {
		if c.HealthURL != "" || len(c.Checks) > 0 {
			monitored = append(monitored, c)
		}
	}

	// Optional pattern filter.
	positional := flagSet.Args()
	if len(positional) > 1 {
		fmt.Fprintln(os.Stderr,
			"polaris: `polaris monitor` takes at most one pattern argument.")
		return 2
	}
	if len(positional) == 1 {
		pattern := strings.ToLower(positional[0])
		var filtered []registry.ProjectConfig
		for _, c := range monitored {
			lower := strings.ToLower(c.Name)
			if lower == pattern || strings.Contains(lower, pattern) {
				filtered = append(filtered, c)
			}
		}
		if len(filtered) == 0 {
			// Also check non-monitored projects for a better error.
			for _, c := range configs {
				lower := strings.ToLower(c.Name)
				if lower == pattern || strings.Contains(lower, pattern) {
					fmt.Fprintf(os.Stderr,
						"polaris: %s has no health_url or [[check]] configured.\n", c.Name)
					return 1
				}
			}
			fmt.Fprintf(os.Stderr,
				"polaris: no project matching %q.\n", positional[0])
			return 1
		}
		monitored = filtered
	}

	if len(monitored) == 0 {
		fmt.Println("polaris: no projects with a health check configured.")
		fmt.Println("polaris: add `health_url = \"https://...\"` or a `[[check]]` block to a project's polaris.toml, then `polaris add <path>`.")
		return 0
	}

	// History mode: show recent checks for a single project.
	if *history {
		if len(monitored) != 1 {
			fmt.Fprintln(os.Stderr,
				"polaris: --history requires a single project pattern.")
			return 2
		}
		return showHistory(monitored[0].Name)
	}

	// Build the project list for checking.
	pms := make([]monitor.ProjectMonitor, len(monitored))
	for i, c := range monitored {
		pms[i] = monitor.ProjectMonitor{
			Name:      c.Name,
			HealthURL: c.HealthURL,
			Checks:    monitorChecks(c.Checks),
		}
	}

	if *watch {
		return watchMonitor(pms, *interval, *jsonOut)
	}

	// One-shot check.
	ctx := context.Background()
	results := monitor.CheckAll(ctx, pms)

	// Update persisted state under a cross-process lock (see MutateState).
	if err := monitor.MutateState(func(s *monitor.MonitorState) {
		monitor.UpdateState(s, results)
	}); err != nil {
		fmt.Fprintf(os.Stderr, "polaris: save monitor state: %v\n", err)
	}

	if *jsonOut {
		return printResultsJSON(results)
	}
	printResultsText(results)
	return 0
}

func showHistory(name string) int {
	state := monitor.LoadState()
	ps, ok := state.Projects[name]
	if !ok || len(ps.History) == 0 {
		fmt.Printf("polaris: no monitoring history for %s.\n", name)
		return 0
	}

	// Show most recent 20 entries (or all if fewer).
	entries := ps.History
	limit := 20
	if len(entries) > limit {
		entries = entries[len(entries)-limit:]
	}

	fmt.Printf("polaris: monitor history -- %s (last %d checks)\n\n", name, len(entries))
	// Show newest first.
	for i := len(entries) - 1; i >= 0; i-- {
		e := entries[i]
		ts := e.CheckedAt.Local().Format("2006-01-02 15:04")
		glyph := glyphUp
		latency := fmt.Sprintf("%dms", e.Latency)
		errStr := ""
		if e.Status == monitor.StatusDown {
			glyph = glyphDown
			latency = "---"
		}
		fmt.Printf("  %s  %s %-4s  %s%s\n", ts, glyph, string(e.Status), latency, errStr)
	}
	return 0
}

const (
	glyphUp   = "[ok]"
	glyphDown = "[!]"
)

func printResultsText(results []monitor.CheckResult) {
	upCount := 0
	for _, r := range results {
		if r.Status == monitor.StatusUp {
			upCount++
		}
	}

	fmt.Printf("polaris: monitor -- %d endpoint(s)\n\n", len(results))
	for _, r := range results {
		glyph := glyphUp
		latency := fmt.Sprintf("%dms", r.Latency.Milliseconds())
		suffix := ""
		if r.Status != monitor.StatusUp {
			glyph = glyphDown
			latency = "---"
			if r.Error != "" {
				suffix = fmt.Sprintf("  (%s)", r.Error)
			}
		}
		fmt.Printf("  %-20s %s %-4s  %6s   %s%s\n",
			r.Project, glyph, string(r.Status), latency, r.URL, suffix)
		// Per-check breakdown when a project runs more than one check, so
		// it's clear WHICH endpoint failed.
		if len(r.Checks) > 1 {
			for _, sc := range r.Checks {
				g := glyphUp
				detail := ""
				if sc.Status != monitor.StatusUp {
					g = glyphDown
					detail = fmt.Sprintf("  (%s)", sc.Error)
				}
				label := sc.URL
				if sc.Name != "" {
					label = sc.Name + "  " + sc.URL
				}
				fmt.Printf("      %s %s%s\n", g, label, detail)
			}
		}
	}
	fmt.Printf("\n  %d/%d up | checked just now\n",
		upCount, len(results))
}

func printResultsJSON(results []monitor.CheckResult) int {
	// Convert latency to milliseconds for JSON.
	type jsonResult struct {
		Project    string `json:"project"`
		URL        string `json:"url"`
		Status     string `json:"status"`
		StatusCode int    `json:"status_code,omitempty"`
		LatencyMS  int64  `json:"latency_ms"`
		Error      string `json:"error,omitempty"`
		CheckedAt  string `json:"checked_at"`
	}
	out := make([]jsonResult, len(results))
	for i, r := range results {
		out[i] = jsonResult{
			Project:    r.Project,
			URL:        r.URL,
			Status:     string(r.Status),
			StatusCode: r.StatusCode,
			LatencyMS:  r.Latency.Milliseconds(),
			Error:      r.Error,
			CheckedAt:  r.CheckedAt.Format(time.RFC3339),
		}
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(map[string]any{"results": out}); err != nil {
		fmt.Fprintf(os.Stderr, "polaris: encode json: %v\n", err)
		return 1
	}
	return 0
}

// monitorChecks maps the manifest's [[check]] specs to the monitor
// engine's CheckSpec (the registry type stays free of a monitor import).
func monitorChecks(cs []registry.CheckSpec) []monitor.CheckSpec {
	if len(cs) == 0 {
		return nil
	}
	out := make([]monitor.CheckSpec, len(cs))
	for i, c := range cs {
		out[i] = monitor.CheckSpec{
			URL:           c.URL,
			ExpectStatus:  c.ExpectStatus,
			ExpectBody:    c.ExpectBody,
			SSLExpiryDays: c.SSLExpiryDays,
			Name:          c.Name,
		}
	}
	return out
}

func watchMonitor(pms []monitor.ProjectMonitor, interval time.Duration, jsonOut bool) int {
	if interval < 5*time.Second {
		fmt.Fprintln(os.Stderr,
			"polaris: --interval below 5s is too aggressive for HTTP health checks; clamping to 5s.")
		interval = 5 * time.Second
	}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	started := time.Now()
	tick := 0

	for {
		results := monitor.CheckAll(ctx, pms)
		if ctx.Err() != nil {
			return 0
		}

		// Update persisted state under a cross-process lock (see
		// MutateState); capture the merged result for the display below.
		var state monitor.MonitorState
		if err := monitor.MutateState(func(s *monitor.MonitorState) {
			monitor.UpdateState(s, results)
			state = *s
		}); err != nil {
			fmt.Fprintf(os.Stderr, "polaris: save monitor state: %v\n", err)
		}

		if jsonOut {
			_ = printResultsJSON(results)
		} else {
			// Clear screen on each cycle (except the first).
			if tick > 0 {
				fmt.Print("\033[2J\033[H")
			}
			upCount := 0
			for _, r := range results {
				if r.Status == monitor.StatusUp {
					upCount++
				}
			}
			elapsed := rules.CompactSince(time.Since(started))
			fmt.Printf("polaris: monitor -- %d endpoint(s) | watching %s\n\n", len(results), elapsed)
			for _, r := range results {
				glyph := glyphUp
				latency := fmt.Sprintf("%dms", r.Latency.Milliseconds())
				suffix := ""
				ps := state.Projects[r.Project]
				consec := ""
				if r.Status != monitor.StatusUp {
					glyph = glyphDown
					latency = "---"
					if r.Error != "" {
						suffix = fmt.Sprintf("  (%s)", r.Error)
					}
					if ps.ConsecutiveDown > 1 {
						consec = fmt.Sprintf("  [%dx]", ps.ConsecutiveDown)
					}
				} else {
					if ps.ConsecutiveUp > 1 {
						consec = fmt.Sprintf("  [%dx]", ps.ConsecutiveUp)
					}
				}
				fmt.Printf("  %-20s %s %-4s  %6s   %s%s%s\n",
					r.Project, glyph, string(r.Status), latency, r.URL, suffix, consec)
			}
			fmt.Printf("\n  %d/%d up | next check in %s\n",
				upCount, len(results), interval)
		}

		tick++
		select {
		case <-ctx.Done():
			return 0
		case <-time.After(interval):
		}
	}
}
