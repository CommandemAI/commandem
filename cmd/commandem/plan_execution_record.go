package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/safegit"
	"github.com/CommandemAI/commandem/internal/worktree"
)

// The same expected stored revision owns both the project transition and
// its new execution record, before any provider or worktree work begins.
func claimStoredPlanExecution(store *agents.Store, state *agents.State, run *agents.AgentRun, expected ...string) (*agents.State, error) {
	revision, err := agents.PlanDiscardRevision(state)
	if err != nil {
		return nil, err
	}
	if len(expected) > 0 && expected[0] != "" {
		revision = expected[0]
	}
	return store.ClaimStoredPlanForApproval(state.Project, revision, run)
}

// This records observations after the existing capture path. A missing branch
// alone does not establish no changes: the provider or capture may have removed
// it, so absent or unreadable evidence remains explicitly unknown.
func observeStoredPlanBranch(ctx context.Context, wt *worktree.Worktree, captureConfirmed, noChangesObserved bool) string {
	if wt == nil || !captureConfirmed {
		return agents.PlanBranchUnknown
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	err := safegit.Command(ctx, wt.Repo, "show-ref", "--verify", "--quiet", "refs/heads/"+wt.Branch).Run()
	if err == nil {
		return agents.PlanBranchKept
	}
	var exit *exec.ExitError
	if noChangesObserved && errors.As(err, &exit) && exit.ExitCode() == 1 {
		// Successful capture proved no commits beyond the base; the subsequent
		// exact ref lookup proves the empty branch was actually discarded.
		return agents.PlanBranchNoChanges
	}
	// A missing branch without that prior capture observation proves nothing.
	return agents.PlanBranchUnknown
}

func finishStoredPlanExecution(store *agents.Store, state *agents.State, run *agents.AgentRun, executionErr error) int {
	exit := 0
	run.Phase = agents.Done
	if executionErr != nil {
		exit = 1
		run.Phase = agents.Failed
		run.Err = executionErr.Error()
	}
	run.EndedAt = time.Now().UTC()
	run.PlanExecution.ExecutionExit = &exit
	if err := store.PutRun(run); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: approval outcome could not be recorded for run %s: %v; execution outcome: %v\n", run.RunID, err, executionErr)
		return 1
	}
	if state != nil {
		state.Phase = agents.Executed
		state.Err = ""
		if executionErr != nil {
			state.Phase = agents.Failed
			state.Err = executionErr.Error()
		}
		if err := store.Set(state); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: approval run %s is recorded, but its project outcome could not be updated: %v\n", run.RunID, err)
			return 1
		}
	}
	fmt.Printf("commandem: approval run %s recorded (execution outcome %d; branch disposition %s).\n", run.RunID, exit, run.PlanExecution.BranchDisposition)
	fmt.Printf("  record: commandem queue --run %s --json\n", run.RunID)
	if executionErr != nil {
		fmt.Fprintf(os.Stderr, "commandem: execute failed: %v\n", executionErr)
	}
	return exit
}
