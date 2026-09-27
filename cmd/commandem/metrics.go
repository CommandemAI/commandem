package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/interactionevents"
	"github.com/CommandemAI/commandem/internal/support"
)

func interactionJournalPaths() []string {
	return []string{
		support.Path("interaction_go.jsonl"),
		support.Path("interaction_events.jsonl"),
		support.Path("interaction_ios_import.jsonl"),
	}
}

func cmdMetrics(cmd *cobra.Command, args []string) int {
	if len(args) != 0 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem metrics [--family FAMILY] [--json]")
		return 2
	}
	family, _ := cmd.Flags().GetString("family")
	if family != "" {
		known := false
		for _, candidate := range interactionevents.Families {
			if family == candidate {
				known = true
				break
			}
		}
		if !known {
			fmt.Fprintln(os.Stderr, "commandem: unknown interaction family", family)
			return 2
		}
	}
	report := interactionevents.BuildReport(interactionJournalPaths(), time.Now(), family)
	asJSON, _ := cmd.Flags().GetBool("json")
	if asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(map[string]any{"metrics": report}); err != nil {
			fmt.Fprintln(os.Stderr, "commandem: metrics:", err)
			return 1
		}
		return 0
	}
	fmt.Printf("Interactive evidence · %d unique events · %d invalid · %d duplicate rows\n", report.UniqueEvents, report.InvalidRows, report.DuplicateRows)
	fmt.Println("Privacy: " + report.Privacy)
	for _, coverage := range report.Coverage {
		detail := coverage.Status
		if coverage.Events > 0 {
			detail = fmt.Sprintf("%d events · %d lifecycles", coverage.Events, coverage.Lifecycles)
		}
		if len(coverage.Stages) > 0 {
			detail += " · " + strings.Join(coverage.Stages, ", ")
		}
		fmt.Printf("  %-14s %s\n", coverage.Family, detail)
	}
	if report.Approvals != nil {
		a := report.Approvals
		fmt.Printf("Approval decisions: %d · p50 %d ms · p95 %d ms · timeouts %.1f%% · same-class recurrence %.1f%% · capture loss %d\n",
			a.Decisions, a.DecisionLatencyP50MS, a.DecisionLatencyP95MS,
			a.TimeoutRate*100, a.ActionClassRecurrenceRate*100, a.DroppedEvents)
	}
	return 0
}
