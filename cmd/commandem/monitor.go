package main

// `commandem monitor` performs HTTP health checks against the health_url
// declared in each project's registry entry. One-shot by default;
// --watch for continuous monitoring. Results persist to monitor.json
// and feed into `commandem status` via project.MonitorInfo.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/match"
	"github.com/CommandemAI/commandem/internal/monitor"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/rules"
	"github.com/CommandemAI/commandem/internal/support"
)

func cmdMonitor(cmd *cobra.Command, args []string) int {
	jsonOut, _ := cmd.Flags().GetBool("json")
	watch, _ := cmd.Flags().GetBool("watch")
	cached, _ := cmd.Flags().GetBool("cached")
	intervalStr, _ := cmd.Flags().GetString("interval")
	history, _ := cmd.Flags().GetBool("history")
	envFilter, _ := cmd.Flags().GetString("env")

	if cached && (!jsonOut || watch || history) {
		fmt.Fprintln(os.Stderr, "commandem: --cached requires --json and cannot combine with --watch or --history")
		return 2
	}
	interval, err := time.ParseDuration(intervalStr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: invalid --interval %q: %v\n", intervalStr, err)
		return 2
	}

	configs, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: load registry: %v\n", err)
		return 1
	}

	// Filter to projects with at least one check (legacy health_url/[[check]],
	// or any declared [[environment]]'s own health_url/[[environment.check]]).
	var monitored []registry.ProjectConfig
	for _, c := range configs {
		if projectHasMonitoring(c) {
			monitored = append(monitored, c)
		}
	}

	// Optional pattern filter.
	positional := args
	if len(positional) > 1 {
		fmt.Fprintln(os.Stderr,
			"commandem: `commandem monitor` takes at most one pattern argument.")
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
						"commandem: %s has no health_url or [[check]] configured.\n", c.Name)
					return 1
				}
			}
			fmt.Fprintln(os.Stderr, match.NoProjectLine(positional[0]))
			return 1
		}
		monitored = filtered
	}

	// Build the project-monitor list, one entry per project (legacy) or per
	// declared environment with its own checks (--env scopes to one).
	pms := projectMonitorsFor(monitored, envFilter)
	if envFilter != "" && len(pms) == 0 && len(monitored) > 0 {
		fmt.Fprintf(os.Stderr, "commandem: no matched project declares an environment named %q with checks configured.\n", envFilter)
		return 1
	}

	if cached {
		return printCachedMonitor(pms)
	}
	if len(pms) == 0 {
		// --json must keep stdout clean (object, not human text): emit an
		// empty results object so a consumer parses {"results":[]} instead
		// of two `commandem:` lines.
		if jsonOut {
			return printResultsJSON(nil)
		}
		fmt.Println("commandem: no projects with a health check configured.")
		fmt.Println("commandem: add `health_url = \"https://...\"` or a `[[check]]` block to a project's commandem.toml, then `commandem add <path>`.")
		return 0
	}

	// History mode: show recent checks for a single project/environment.
	if history {
		if len(pms) != 1 {
			fmt.Fprintln(os.Stderr,
				"commandem: --history requires a single project (and, for a multi-environment project, a single --env) pattern.")
			return 2
		}
		return showHistory(pms[0].Name)
	}

	if watch {
		return watchMonitor(pms, interval, jsonOut)
	}

	// One-shot check.
	ctx := context.Background()
	results := monitor.CheckAll(ctx, pms)

	// Update persisted state under a cross-process lock (see MutateState).
	if err := monitor.MutateState(func(s *monitor.MonitorState) {
		monitor.UpdateState(s, results)
	}); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: save monitor state: %v\n", err)
	}

	if jsonOut {
		return printResultsJSON(results)
	}
	printResultsText(results)
	return 0
}

func showHistory(name string) int {
	state := monitor.LoadState()
	ps, ok := state.Projects[name]
	if !ok || len(ps.History) == 0 {
		fmt.Printf("commandem: no monitoring history for %s.\n", name)
		return 0
	}

	// Show most recent 20 entries (or all if fewer).
	entries := ps.History
	limit := 20
	if len(entries) > limit {
		entries = entries[len(entries)-limit:]
	}

	fmt.Printf("commandem: monitor history -- %s (last %d checks)\n\n", name, len(entries))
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

	fmt.Printf("commandem: monitor -- %d endpoint(s)\n\n", len(results))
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
	out := monitor.ResultsJSON(results) // shared wire shape (audit L2)
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(map[string]any{"results": out}); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: encode json: %v\n", err)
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

// projectHasMonitoring reports whether c has ANY check configured --
// legacy top-level health_url/[[check]], or any declared [[environment]]'s
// own health_url/[[environment.check]].
func projectHasMonitoring(c registry.ProjectConfig) bool {
	if c.HealthURL != "" || len(c.Checks) > 0 {
		return true
	}
	for _, e := range c.Environments {
		if e.HealthURL != "" || len(e.Checks) > 0 {
			return true
		}
	}
	return false
}

// projectMonitorsFor builds the monitor.ProjectMonitor list to check for
// the given (already check-filtered) projects. A project with NO declared
// [[environment]] blocks gets ONE entry keyed by its plain name (legacy,
// unchanged). A project WITH declared environments gets one entry PER
// environment that has its own checks configured, keyed
// "<project>:<environment>" (monitor.StateKey) -- envFilter, when
// non-empty, scopes that to a single named environment (case-insensitive;
// a project with no environment of that name contributes nothing, not an
// error -- cmdMonitor reports the "nothing matched" case once, after
// seeing the aggregate result across every matched project).
func projectMonitorsFor(configs []registry.ProjectConfig, envFilter string) []monitor.ProjectMonitor {
	var pms []monitor.ProjectMonitor
	for _, c := range configs {
		if len(c.Environments) == 0 {
			if envFilter != "" {
				continue // nothing named envFilter on a legacy project
			}
			if c.HealthURL != "" || len(c.Checks) > 0 {
				pms = append(pms, monitor.ProjectMonitor{
					Name: c.Name, HealthURL: c.HealthURL, Checks: monitorChecks(c.Checks),
				})
			}
			continue
		}
		for _, e := range c.Environments {
			if envFilter != "" && !strings.EqualFold(e.Name, envFilter) {
				continue
			}
			if e.HealthURL == "" && len(e.Checks) == 0 {
				continue
			}
			pms = append(pms, monitor.ProjectMonitor{
				Name: monitor.StateKey(c.Name, e.Name), HealthURL: e.HealthURL, Checks: monitorChecks(e.Checks),
			})
		}
	}
	return pms
}

func watchMonitor(pms []monitor.ProjectMonitor, interval time.Duration, jsonOut bool) int {
	if interval < 5*time.Second {
		fmt.Fprintln(os.Stderr,
			"commandem: --interval below 5s is too aggressive for HTTP health checks; clamping to 5s.")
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
			fmt.Fprintf(os.Stderr, "commandem: save monitor state: %v\n", err)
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
			fmt.Printf("commandem: monitor -- %d endpoint(s) | watching %s\n\n", len(results), elapsed)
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

// printCachedMonitor is a pure filesystem read. In particular LoadState is not
// used here: that compatibility API quarantines malformed files on a read.
func printCachedMonitor(pms []monitor.ProjectMonitor) int {
	var state monitor.MonitorState
	raw, err := os.ReadFile(support.Path("monitor.json"))
	if err == nil {
		err = json.Unmarshal(raw, &state)
	} else if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	if err == nil && state.SchemaVersion > monitor.CurrentSchemaVersion {
		err = fmt.Errorf("monitor state uses newer schema %d", state.SchemaVersion)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem: recorded monitor checks unavailable:", err)
		_ = emitJSON(map[string]any{"results": nil, "cached": true, "source_error": "recorded monitor checks unavailable"})
		return 1
	}
	rows := make([]monitor.ResultJSON, 0, len(pms))
	for _, pm := range pms {
		row := monitor.ResultJSON{Project: pm.Name, URL: pm.HealthURL, Status: string(monitor.StatusUnknown), Error: "no recorded check"}
		if row.URL == "" && len(pm.Checks) > 0 {
			row.URL = pm.Checks[0].URL
		}
		if st, ok := state.Projects[pm.Name]; ok && !st.LastChecked.IsZero() {
			row.Status = string(st.CurrentStatus)
			row.CheckedAt = st.LastChecked.UTC().Format(time.RFC3339)
			row.Error = ""
			if len(st.History) > 0 {
				row.LatencyMS = st.History[len(st.History)-1].Latency
			}
		}
		rows = append(rows, row)
	}
	return emitJSON(map[string]any{"results": rows, "cached": true})
}
