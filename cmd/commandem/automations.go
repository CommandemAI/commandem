package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/automations"
	"github.com/CommandemAI/commandem/internal/launchd"
	"github.com/CommandemAI/commandem/internal/snapshot"
	"github.com/CommandemAI/commandem/internal/triggers"
)

// cmdAutomations is the causal read/preview surface over triggers.toml. A
// run-now is a dry run unless --apply is explicit; it uses the same action and
// history path as the watcher, so preview cannot accidentally become dispatch.
func cmdAutomations(cmd *cobra.Command, _ []string) int {
	jsonOut, _ := cmd.Flags().GetBool("json")
	historyLimit, _ := cmd.Flags().GetInt("history")
	runName, _ := cmd.Flags().GetString("run")
	apply, _ := cmd.Flags().GetBool("apply")

	cfg, err := triggers.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	history, err := automations.LoadHistory(historyLimit)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: automation history: %v\n", err)
		return 1
	}
	now := time.Now()
	pause, until, quotaReason := agents.RunnerShouldPause(now)

	if strings.TrimSpace(runName) != "" {
		return runAutomationNow(cfg, runName, apply, jsonOut, now)
	}
	index := automations.BuildIndex(cfg, now, pause, until, quotaReason, history)
	if loaded, _, statusErr := launchd.AutomationsStatus(); statusErr == nil && loaded {
		index.Arming = "service-armed"
		for i := range index.Rules {
			if index.Rules[i].ArmingState != "paused" {
				index.Rules[i].ArmingState = "armed"
			}
		}
	}
	if jsonOut {
		return emitJSON(index)
	}
	fmt.Printf("commandem: %d automation(s) · %s · %s\n", len(index.Rules), index.Arming, index.Revision)
	for _, r := range index.Rules {
		next := ""
		if r.NextEvaluation != "" {
			next = " · next " + r.NextEvaluation
		}
		fmt.Printf("  [%s] %s %s -> %s (%s)%s\n", r.ArmingState, r.Name, r.Trigger, r.Effect.Kind, r.Effect.Authority, next)
		for _, warning := range r.Warnings {
			fmt.Printf("    warning: %s\n", warning)
		}
	}
	if len(index.Rules) == 0 {
		fmt.Println("  No rules configured. Run `commandem triggers --init` to scaffold one.")
	}
	fmt.Println("commandem: preview only; `commandem triggers --watch` arms rules. `automations --run NAME` previews run-now; add --apply to perform it.")
	return 0
}

func runAutomationNow(cfg triggers.Config, name string, apply, jsonOut bool, now time.Time) int {
	var selected *triggers.Rule
	for i := range cfg.Rules {
		if cfg.Rules[i].Name == name {
			selected = &cfg.Rules[i]
			break
		}
	}
	if selected == nil {
		fmt.Fprintf(os.Stderr, "commandem: unknown automation %q\n", name)
		return 1
	}
	if selected.Disabled {
		fmt.Fprintf(os.Stderr, "commandem: automation %q is paused\n", name)
		return 1
	}
	snap, err := snapshot.Fetch(context.Background())
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	targets := []string{}
	for _, p := range snap.Projects {
		if triggerProjectMatches(selected.Project, p.Name) {
			targets = append(targets, p.Name)
		}
	}
	type result struct{ Project, Status, RunID, Error string }
	results := make([]result, 0, len(targets))
	for _, projectName := range targets {
		if !apply {
			results = append(results, result{Project: projectName, Status: "would-run"})
			continue
		}
		f := triggers.Firing{Rule: *selected, Project: projectName, Reason: "manual run-now"}
		runID, ferr := fireTrigger(f)
		status, errText := "succeeded", ""
		if ferr != nil {
			status, errText = "failed", ferr.Error()
			if strings.HasPrefix(errText, "quota paused") {
				status = "paused"
			}
		}
		entry := automations.NewHistory(*selected, cfg.Revision(), projectName, status, f.Reason, runID, errText, now)
		if herr := automations.AppendHistory(entry); herr != nil && ferr == nil {
			ferr, status, errText = herr, "failed", herr.Error()
		}
		results = append(results, result{Project: projectName, Status: status, RunID: runID, Error: errText})
		if ferr != nil {
			err = ferr
		}
	}
	if jsonOut {
		return emitJSON(map[string]any{"automation": name, "revision": automations.RuleRevision(*selected), "applied": apply, "results": results})
	}
	verb := "would run"
	if apply {
		verb = "ran"
	}
	fmt.Printf("commandem: %s %q at revision %s for %d project(s)\n", verb, name, automations.RuleRevision(*selected), len(results))
	for _, row := range results {
		fmt.Printf("  %s · %s", row.Project, row.Status)
		if row.RunID != "" {
			fmt.Printf(" · run %s", row.RunID)
		}
		if row.Error != "" {
			fmt.Printf(" · %s", row.Error)
		}
		fmt.Println()
	}
	if !apply {
		fmt.Println("commandem: preview only; add --apply to perform this closed-set effect.")
	}
	if err != nil {
		return 1
	}
	return 0
}
