package main

// `commandem brief --morning [--json] [--dismiss]`: the owner's morning brief
// from deterministic data only (Mission m-179a8ce1). The Bridge card and the
// mobile and web clients read this; no model writes it. `brief` without
// --morning stays the CLAUDE.md block generator, untouched.

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/gates"
	"github.com/CommandemAI/commandem/internal/morningbrief"
)

func cmdBriefMorning(cmd *cobra.Command) int {
	now := time.Now()
	jsonOut, _ := cmd.Flags().GetBool("json")
	if dismiss, _ := cmd.Flags().GetBool("dismiss"); dismiss {
		day := morningbrief.Day(now)
		if err := morningbrief.Dismiss(day); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: could not record the dismissal: %v\n", err)
			return 1
		}
		if jsonOut {
			return emitJSON(map[string]any{"morning_brief_dismissed": map[string]any{"day": day}})
		}
		fmt.Printf("Morning brief for %s dismissed; it shows again tomorrow.\n", day)
		return 0
	}

	in := morningbrief.Input{Now: now}
	var notes []string
	if store, err := agents.LoadStoreReadOnly(); err == nil {
		for _, r := range store.ListRuns() {
			in.Runs = append(in.Runs, morningbrief.Run{RunID: r.RunID, Branch: r.WorktreeBranch, Project: r.Project, Task: r.Task, Phase: string(r.Phase), Reason: briefRunReason(r), EndedAt: r.EndedAt})
		}
	} else {
		notes = append(notes, "the run ledger could not be read, so finished and failed runs are missing: "+err.Error())
	}
	if open, _, _, code := collectOwnerStepsAll("", false, now); code != 0 {
		notes = append(notes, "the owner steps could not be read")
	} else {
		in.StepCount = len(open)
		for _, s := range open {
			in.Steps = append(in.Steps, morningbrief.Step{Project: s.Project, Title: s.Title, Kind: s.StepKind})
		}
	}
	for _, g := range gates.Collect("Commandem", "", nil, now) {
		if g.Source == gates.SourceNightly {
			in.Nightly = morningbrief.Nightly{Known: true, State: g.State, StartedAt: g.StartedAt, HowKnown: g.HowKnown}
			break
		}
	}
	for _, r := range readFleetUsageNoProbe(now).Rows {
		in.Usage = append(in.Usage, morningbrief.Usage{Provider: r.Provider, Account: r.Account, Window: r.Window, UsedPct: r.UsedPct, LimitState: r.LimitState})
	}

	b := morningbrief.Build(in)
	b.Notes = notes
	if len(notes) > 0 {
		b.Quiet = false // an unread source is not a quiet night
	}
	b.Dismissed = morningbrief.IsDismissed(b.Day)
	if jsonOut {
		return emitJSON(map[string]any{"morning_brief": b})
	}
	fmt.Printf("Morning brief, %s%s\n%s\n", b.Day, map[bool]string{true: " (dismissed)", false: ""}[b.Dismissed], b.Headline)
	printBriefItems("Finished overnight", b.Landed, b.LandedCount)
	printBriefItems("Failed in the last 24 hours", b.Failed, b.FailedCount)
	printBriefItems("Waiting on you", b.OwnerSteps.Items, b.OwnerSteps.Count)
	for _, n := range b.Notes {
		fmt.Printf("Note: %s\n", n)
	}
	fmt.Printf("Nightly: %s\n", b.Nightly.State)
	for _, u := range b.Usage {
		pct := "unknown"
		if u.UsedPct != nil {
			pct = fmt.Sprintf("%.0f%% used", *u.UsedPct)
		}
		fmt.Printf("Usage: %s %s %s (%s)\n", u.Provider, strings.TrimSpace(u.Account), pct, u.LimitState)
	}
	return 0
}

func briefRunReason(r *agents.AgentRun) string {
	if r.Reason != "" {
		return r.Reason
	}
	return r.Err
}

func printBriefItems(title string, items []morningbrief.Item, count int) {
	if count == 0 {
		return
	}
	fmt.Printf("%s (%d):\n", title, count)
	for _, it := range items {
		fmt.Printf("  %s: %s\n", it.Project, it.Text)
	}
	if count > len(items) {
		fmt.Printf("  and %d more\n", count-len(items))
	}
}
