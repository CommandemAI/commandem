package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/limitpolicy"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/support"
)

type limitsCLIResult struct {
	SchemaVersion int                  `json:"schema_version"`
	Project       string               `json:"project,omitempty"`
	Rule          limitpolicy.Resolved `json:"rule"`
	Simulation    *limitSimulation     `json:"simulation,omitempty"`
	// KnownWindows is additive and read-only: set only for the plain read so
	// the `limits test` and `limits set` shapes are unchanged.
	KnownWindows []string `json:"known_windows,omitempty"`
}

type limitSimulation struct {
	Window  string             `json:"window"`
	Agent   string             `json:"agent,omitempty"`
	Account string             `json:"account,omitempty"`
	Action  limitpolicy.Action `json:"action"`
	Source  string             `json:"source"`
	Then    limitpolicy.Action `json:"then"`
	Summary string             `json:"summary"`
}

func cmdLimits(cmd *cobra.Command, args []string) int {
	test := len(args) > 0 && args[0] == "test"
	set := len(args) > 0 && args[0] == "set"
	if test || set {
		args = args[1:]
	}
	if len(args) > 1 || (test && len(args) != 1) {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem limits [<project>] | commandem limits test <project> --window five_hour | commandem limits set [<project>] < limits.json")
		return 2
	}
	prefs, err := support.LoadPreferences()
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem: limits:", err)
		return 1
	}
	var projectName string
	var projectLimits support.LimitsConfig
	if len(args) == 1 {
		p, code := resolveProject(args[0])
		if code != 0 {
			return code
		}
		projectName = p.Name
		configs, loadErr := registry.Load()
		if loadErr != nil {
			fmt.Fprintln(os.Stderr, "commandem: limits:", loadErr)
			return 1
		}
		for _, cfg := range configs {
			if cfg.Name == p.Name {
				projectLimits = cfg.Limits
				break
			}
		}
	}
	if set {
		body, readErr := io.ReadAll(io.LimitReader(os.Stdin, 1<<20))
		if readErr != nil {
			fmt.Fprintln(os.Stderr, "commandem: limits: read config:", readErr)
			return 1
		}
		var desired support.LimitsConfig
		if err := json.Unmarshal(body, &desired); err != nil {
			fmt.Fprintln(os.Stderr, "commandem: limits: decode config:", err)
			return 2
		}
		if _, err := limitpolicy.Resolve(support.LimitsConfig{}, desired, limitpolicy.Session{}); err != nil {
			fmt.Fprintln(os.Stderr, "commandem: limits:", err)
			return 2
		}
		if projectName == "" {
			// Routed through MutatePreferences (load fresh, mutate, save,
			// all under one lock) rather than this command's own earlier
			// `prefs` snapshot -- see MutatePreferences's doc comment: a
			// stale outer snapshot would otherwise re-clobber a concurrent
			// writer's unrelated change the instant this command saves.
			if err := support.MutatePreferences(func(p *support.Preferences) error {
				p.Limits = desired
				return nil
			}); err != nil {
				fmt.Fprintln(os.Stderr, "commandem: limits: save settings:", err)
				return 1
			}
			// `desired` is now what's persisted; reflect it in the local
			// copy used below to render the resolved rule.
			prefs.Limits = desired
		} else {
			p, _ := resolveProject(projectName)
			primary, _ := cmd.Flags().GetBool("primary")
			if code := guardWriteTarget(p.WorkingDir, p.Name, primary); code != 0 {
				return code
			}
			if err := registry.UpdateManifestFields(p.WorkingDir, func(fields *registry.ManifestFields) error { fields.Limits = desired; return nil }); err != nil {
				fmt.Fprintln(os.Stderr, "commandem: limits:", err)
				return 1
			}

			projectLimits = desired
		}
	}
	onLimit, _ := cmd.Flags().GetString("on-limit")
	waitQuota, _ := cmd.Flags().GetDuration("wait-quota")
	session := limitpolicy.Session{OnExhausted: onLimit}
	if cmd.Flags().Changed("wait-quota") {
		session.OnExhausted = string(limitpolicy.Wait)
		session.WaitMax = waitQuota.String()
	}
	rule, err := limitpolicy.Resolve(prefs.Limits, projectLimits, session)
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem: limits:", err)
		return 2
	}
	result := limitsCLIResult{SchemaVersion: 1, Project: projectName, Rule: rule}
	if !test && !set {
		result.KnownWindows = limitpolicy.KnownWindows()
	}
	if test {
		window, _ := cmd.Flags().GetString("window")
		window = strings.TrimSpace(window)
		if window == "" {
			window = string(limitpolicy.Unknown)
		}
		action, source := rule.ActionFor(limitpolicy.Window(window))
		agent, _ := cmd.Flags().GetString("agent")
		account, _ := cmd.Flags().GetString("account")
		summary := fmt.Sprintf("%s window", window)
		if agent != "" {
			summary += " on " + agent
			if account != "" {
				summary += "/" + account
			}
		}
		summary += fmt.Sprintf(" -> %s (%s rule)", action, source)
		if action == limitpolicy.Wait {
			summary += " up to " + rule.WaitMax
		}
		summary += "; then " + string(rule.Then)
		result.Simulation = &limitSimulation{Window: window, Agent: agent, Account: account, Action: action, Source: source, Then: rule.Then, Summary: summary}
	}
	jsonOut, _ := cmd.Flags().GetBool("json")
	if jsonOut {
		return emitJSON(result)
	}
	if projectName == "" {
		fmt.Println("Limits · all projects")
	} else {
		fmt.Println("Limits · " + projectName)
	}
	fmt.Printf("  on exhausted  %-9s  (%s)\n", rule.OnExhausted, rule.Sources["on_exhausted"])
	fmt.Printf("  wait max      %-9s  (%s)\n", rule.WaitMax, rule.Sources["wait_max"])
	fmt.Printf("  then          %-9s  (%s)\n", rule.Then, rule.Sources["then"])
	fmt.Printf("  notify        %-9t  (%s)\n", rule.Notify, rule.Sources["notify"])
	fmt.Printf("  near limit    %-9s  (%s)\n", rule.Near.Action, rule.Sources["near.action"])
	fmt.Printf("  signal max    %-9s  (%s)\n", rule.Near.MaxSignalAge, rule.Sources["near.max_signal_age"])
	fmt.Printf("  destination   <=%d%% used  (%s)\n", rule.Near.DestinationMaxUsedPct, rule.Sources["near.destination_max_used_pct"])
	fmt.Printf("  handback      %-9s  (%s; fresh <= %s)\n", rule.Handback.Mode, rule.Sources["handback.mode"], rule.Handback.MaxSignalAge)
	if len(rule.Failover) > 0 {
		fmt.Printf("  failover      %s  (%s)\n", strings.Join(rule.Failover, " -> "), rule.Sources["failover"])
	}
	windows := make([]string, 0, len(rule.Windows))
	for window := range rule.Windows {
		windows = append(windows, window)
	}
	sort.Strings(windows)
	for _, window := range windows {
		action := rule.Windows[window]
		fmt.Printf("  %-13s %-9s  (%s)\n", window, action, rule.Sources["windows."+window])
	}
	nearWindows := make([]string, 0, len(rule.Near.Thresholds))
	for window := range rule.Near.Thresholds {
		nearWindows = append(nearWindows, window)
	}
	sort.Strings(nearWindows)
	for _, window := range nearWindows {
		fmt.Printf("  near %-8s >=%d%%  (%s)\n", window, rule.Near.Thresholds[window], rule.Sources["near.thresholds."+window])
	}
	fmt.Println("  revision      " + rule.Revision)
	if result.Simulation != nil {
		fmt.Println("\n  " + result.Simulation.Summary)
	}
	return 0
}
