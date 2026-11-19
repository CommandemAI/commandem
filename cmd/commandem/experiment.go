package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/contextmanifest"
	"github.com/CommandemAI/commandem/internal/experiment"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/spf13/cobra"
)

func cmdExperiment(cmd *cobra.Command, args []string) int {
	if code, handled := cmdExperimentSeal(cmd, args); handled {
		return code
	}
	manifest, _ := cmd.Flags().GetString("manifest")
	name, _ := cmd.Flags().GetString("name")
	show, _ := cmd.Flags().GetString("show")
	jsonOut, _ := cmd.Flags().GetBool("json")
	list, _ := cmd.Flags().GetBool("list")
	fleet, _ := cmd.Flags().GetBool("fleet")
	manifestChanged := cmd.Flags().Changed("manifest")
	selectors := 0
	for _, selected := range []bool{fleet, list, name != "", show != ""} {
		if selected {
			selectors++
		}
	}
	if len(args) != 0 || selectors != 1 || (fleet && manifestChanged) {
		fmt.Fprintln(os.Stderr, "commandem: experiment requires exactly one of --fleet, --list, --show NAME, or --name NAME; --manifest applies to --list/--show/--name")
		return 2
	}
	if fleet {
		return collectFleetExperiments(jsonOut)
	}
	if show != "" {
		return experimentLifecycleShow(manifest, manifestChanged, show, jsonOut)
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
		legacyUnavailable := ""
		if !manifestChanged && os.IsNotExist(err) {
			index = emptyLegacyExperimentIndex()
			legacyUnavailable = "No local experiment manifest; registered lifecycle metadata remains available."
			err = nil
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		appendContextContrasts(&index)
		sort.Slice(index.Suites, func(i, j int) bool { return index.Suites[i].Name < index.Suites[j].Name })
		var ledger experiment.Ledger
		if manifestChanged {
			ledger, err = loadExplicitExperimentLifecycleLedger(manifest)
			if err != nil {
				fmt.Fprintln(os.Stderr, "commandem:", err)
				return 1
			}
		} else {
			extra := manifest
			if legacyUnavailable != "" {
				extra = ""
			}
			ledger = loadExperimentLifecycleLedger(extra)
		}
		if jsonOut {
			return emitJSON(experimentListEnvelope{Index: index, Experiments: ledger.Experiments,
				ExperimentSummary: ledger.Summary, ExperimentSourceErrors: ledger.SourceErrors,
				ExperimentAliases: ledger.RepositoryAliases, LegacySourceUnavailable: legacyUnavailable})
		}
		printLifecycleRows(ledger.Experiments)
		if legacyUnavailable != "" {
			fmt.Println(legacyUnavailable)
		}
		if len(ledger.SourceErrors) > 0 {
			fmt.Printf("%d lifecycle source(s) unavailable; inspect --json for details.\n", len(ledger.SourceErrors))
		}
		if len(index.Suites) > 0 {
			fmt.Println("\nStatistical suites:")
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

func collectFleetExperiments(jsonOut bool) int {
	projects, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: load project registry: %v\n", err)
		return 1
	}
	refs := make([]experiment.ManifestRef, 0, len(projects))
	for _, project := range projects {
		manifest := filepath.Join(project.WorkingDir, "commandem.toml")
		if info, statErr := os.Stat(manifest); statErr == nil && info.Mode().IsRegular() {
			refs = append(refs, experiment.ManifestRef{Project: project.Name, Path: manifest})
		}
	}
	index, err := experiment.CollectFleet(refs)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: collect fleet experiments: %v\n", err)
		return 1
	}
	if jsonOut {
		if emitJSON(index) != 0 {
			return 1
		}
	} else {
		for _, suite := range index.Suites {
			status := "pending"
			if suite.EvidenceError != "" {
				status = "INVALID: " + suite.EvidenceError
			} else if suite.Report != nil {
				observed, failed := fleetReportCounts(*suite.Report)
				status = fmt.Sprintf("%d observed, %d infrastructure failures", observed, failed)
			} else if suite.ReportError != "" {
				status = "INVALID: " + suite.ReportError
			}
			fmt.Printf("%-34s %2d projects  %-12s %s\n", suite.Name, len(suite.Projects), suite.UnitKind, status)
		}
		for _, conflict := range index.Conflicts {
			fmt.Printf("REFUSED %-26s %s: %s\n", conflict.Name, strings.Join(conflict.Projects, ", "), conflict.Reason)
		}
		for _, manifestError := range index.ManifestErrors {
			fmt.Printf("INVALID PROJECT %-18s %s\n", manifestError.Project, manifestError.Error)
		}
		for _, alias := range index.RepositoryAliases {
			fmt.Printf("SKIPPED WORKTREE %-17s same repository as %s\n", alias.Project, alias.Canonical)
		}
	}
	for _, suite := range index.Suites {
		if suite.ReportError != "" || suite.EvidenceError != "" {
			return 1
		}
	}
	if len(index.Conflicts) > 0 || len(index.ManifestErrors) > 0 {
		return 1
	}
	return 0
}

func fleetReportCounts(report experiment.Report) (observed, failed int) {
	for _, group := range report.Groups {
		observed += group.Observed
		failed += group.Failed
	}
	return observed, failed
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
