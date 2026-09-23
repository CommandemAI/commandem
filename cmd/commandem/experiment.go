package main

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/experiment"
	"github.com/spf13/cobra"
)

func cmdExperiment(cmd *cobra.Command, args []string) int {
	manifest, _ := cmd.Flags().GetString("manifest")
	name, _ := cmd.Flags().GetString("name")
	jsonOut, _ := cmd.Flags().GetBool("json")
	list, _ := cmd.Flags().GetBool("list")
	if len(args) != 0 || (!list && name == "") || (list && name != "") {
		fmt.Fprintln(os.Stderr, "commandem: experiment requires either --list or --name NAME and optional --manifest PATH")
		return 2
	}
	if list {
		resolvable := map[string]bool{}
		if store, err := agents.LoadStore(); err == nil {
			for _, run := range store.ListRuns() {
				if run != nil {
					resolvable[run.RunID] = true
				}
			}
		}
		if receipts, err := agents.RecentReceipts(10_000); err == nil {
			for _, receipt := range receipts {
				resolvable[receipt.RunID] = true
			}
		}
		index, err := experiment.List(manifest, resolvable)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		if jsonOut {
			return emitJSON(index)
		}
		for _, suite := range index.Suites {
			fmt.Printf("%-34s %-12s %4d cells  %-12s", suite.Name, suite.Decision, len(suite.Cells), suite.Claim)
			if suite.Drift {
				fmt.Print("  DRIFT")
			}
			if suite.ReportError != "" {
				fmt.Print("  source warning")
			}
			fmt.Println()
		}
		return 0
	}
	report, err := experiment.Load(manifest, name)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if jsonOut {
		if err := json.NewEncoder(os.Stdout).Encode(report); err != nil {
			return 1
		}
		return 0
	}
	fmt.Printf("%s — %s\n", report.Name, report.Metric)
	for _, g := range report.Groups {
		fmt.Printf("%s / %s: %d/%d positive; %d infrastructure failures; %d distinct units\n", g.Model, g.Arm, g.Positive, g.Observed, g.Failed, g.Units)
	}
	for _, c := range report.Comparisons {
		fmt.Printf("%s / %s vs %s: %d complete pairs; discordant %d/%d; exact McNemar p=%.4g; %s; %d incomplete excluded\n",
			c.Model, c.ArmA, c.ArmB, c.Pairs, c.AOnly, c.BOnly, c.PValue, c.Verdict, c.Excluded)
	}
	fmt.Println(report.Limitation)
	return 0
}
