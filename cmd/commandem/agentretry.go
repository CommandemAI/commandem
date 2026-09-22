package main

// `commandem retry --run <id>` stages a new run from one failed or killed
// local AgentRun. It never mutates or reopens the terminal source record and it
// never starts execution; the existing runner remains the only queue consumer.

import (
	"fmt"
	"os"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/agents"
)

type retryRunResult struct {
	SourceRunID string `json:"source_run_id"`
	RunID       string `json:"run_id"`
	Project     string `json:"project"`
	Phase       string `json:"phase"`
}

func cmdRetry(cmd *cobra.Command, args []string) int {
	if len(args) != 0 {
		fmt.Fprintln(os.Stderr, "commandem: `commandem retry` takes no positional arguments; use --run <id>.")
		return 2
	}
	runID, _ := cmd.Flags().GetString("run")
	if runID == "" {
		fmt.Fprintln(os.Stderr, "commandem: `commandem retry` requires --run <id>.")
		return 2
	}

	store, err := agents.LoadStore()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if err := agents.ReconcileStaleRuns(store); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: reconcile warning: %v\n", err)
	}
	source := store.GetRun(runID)
	if source == nil {
		fmt.Fprintf(os.Stderr, "commandem: no agent run %q.\n", runID)
		return 1
	}
	retry, err := retryRunFrom(source, agents.NewRunID(), time.Now().UTC())
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: retry %s: %v\n", runID, err)
		return 1
	}
	if err := store.PutRun(retry); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: stage retry: %v\n", err)
		return 1
	}

	result := retryRunResult{
		SourceRunID: source.RunID,
		RunID:       retry.RunID,
		Project:     retry.Project,
		Phase:       string(retry.Phase),
	}
	jsonOut, _ := cmd.Flags().GetBool("json")
	if jsonOut {
		return emitJSON(result)
	}
	fmt.Printf("commandem: staged retry %s for run %s in %s (queued; nothing starts until the runner).\n",
		retry.RunID, source.RunID, retry.Project)
	return 0
}

func retryRunFrom(source *agents.AgentRun, newID string, now time.Time) (*agents.AgentRun, error) {
	if source == nil {
		return nil, fmt.Errorf("source run is missing")
	}
	if source.Phase != agents.Failed && source.Phase != agents.Killed {
		return nil, fmt.Errorf("source phase is %q, not failed or killed", source.Phase)
	}
	if source.Node != "" {
		return nil, fmt.Errorf("fleet-node runs must be retried on their source node")
	}
	if source.Kind != "" {
		return nil, fmt.Errorf("%s runs must be dispatched again from their original orchestration", source.Kind)
	}
	if source.Project == "" || source.Task == "" {
		return nil, fmt.Errorf("source run has no project or task")
	}
	if newID == "" {
		return nil, fmt.Errorf("new run id is empty")
	}
	return &agents.AgentRun{
		Agent:      source.Agent,
		Role:       source.Role,
		RunID:      newID,
		Project:    source.Project,
		Task:       source.Task,
		Mode:       source.Mode,
		Model:      source.Model,
		Effort:     source.Effort,
		Phase:      agents.Queued,
		Unattended: true,
		EnqueuedAt: now.UTC(),
		VerifyCmd:  source.VerifyCmd,
	}, nil
}
