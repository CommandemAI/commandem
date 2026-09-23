package main

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/contextmanifest"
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
		appendContextContrasts(&index)
		sort.Slice(index.Suites, func(i, j int) bool { return index.Suites[i].Name < index.Suites[j].Name })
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

func appendContextContrasts(index *experiment.Index) {
	for _, contrast := range contextmanifest.Contrasts() {
		index.Suites = append(index.Suites, experiment.Suite{
			Declaration: experiment.Declaration{
				Name: contrast.ID, Metric: "task_outcome", Arms: contrast.Arms, Paired: true,
				Hypothesis: "Removing one frozen context entry changes the task outcome relative to the captured request.",
				Decision:   "pending", Threshold: "must be preregistered before either arm executes",
				StoppingRule: "draft only; no model run or result-based stopping is authorized",
				Design:       contrast.OpenContext, ProtocolHash: contrast.ManifestRevision,
				Controls: []string{"same frozen request manifest", "one declared context-entry removal"},
				UnitKind: "task",
			},
			ProtocolHashActual: contrast.ManifestRevision, Claim: "descriptive", Cells: []experiment.Cell{},
			LastUpdated: contrast.CreatedAt.UTC().Format("2006-01-02T15:04:05Z"),
		})
	}
}
