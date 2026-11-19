package main

// op_execute.go is the scheduler LOOP behind `op start --execute` (Mission
// 850 P3, task t-b7732e5f). It is deliberately a single, synchronous,
// foreground process that an EXPLICIT user command starts -- never a daemon,
// never a schedule (the rollout decision's own gate, docs/
// design-operation-runner.md "Owner decisions, resolved" item 4): it
// dispatches the next ready stage, integrates it, and loops, so one
// invocation can carry a whole operation from stage 0 to its end (or until
// it needs the owner) without a background process ever being minted. A
// restart (kill the process, re-run `op start --execute` later) simply picks
// up wherever the durable record says to resume -- see opDispatchStage's own
// comment on the no-asynchronous-state discipline this relies on.
import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/operation"
	"github.com/CommandemAI/commandem/internal/policy"
	"github.com/spf13/cobra"
)

// opDispatchExecute drains o stage by stage until it reaches a terminal
// status, needs the owner (a stage is awaiting_review/degraded, or paused),
// or a kill sentinel (the operation's own StopRequested/KillRequested, OR
// the machine-wide `commandem kill`) halts it. Every brake is checked BEFORE
// a stage dispatches -- never mid-stage, since a lane already running
// finishes on its own turn-boundary kill check (the same discipline
// orchestrate/conduct already hold).
func opDispatchExecute(cmd *cobra.Command, o *operation.Operation, studyWarnings []operation.PlanWarning) int {
	return opDispatchExecuteWithSignalContext(cmd, o, studyWarnings, signal.NotifyContext)
}

// opDispatchExecuteWithSignalContext exposes only signal-context construction
// to owned-subprocess tests. Production delegates with signal.NotifyContext;
// scheduler policy and signal persistence remain unchanged.
func opDispatchExecuteWithSignalContext(cmd *cobra.Command, o *operation.Operation, studyWarnings []operation.PlanWarning, contextFactory func(context.Context, ...os.Signal) (context.Context, context.CancelFunc)) int {
	if err := operation.CheckExecutable(o); err != nil {
		return opError(cmd, err)
	}
	// AUTHORIZATION PIN: freeze the owner's global policy for the whole
	// multi-stage run, the same discipline autopilot/orchestrate/conduct
	// already hold -- a lane can never widen its own floor mid-operation by
	// rewriting policy.toml between stages.
	policy.PinGlobal()
	asJSON, _ := cmd.Flags().GetBool("json")
	if !asJSON {
		opPrintExperimentAdvisories(cmd.ErrOrStderr(), studyWarnings)
	}

	ctx, cancel := contextFactory(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	for {
		fresh, err := operation.Open().Load(o.ID)
		if err != nil {
			return opError(cmd, err)
		}
		o = fresh
		if err := operation.CheckExecutable(o); err != nil {
			return opError(cmd, err)
		}
		status := operation.Derive(o, time.Now())
		if status.Terminal() {
			break
		}
		if o.PausedAt != nil {
			fmt.Fprintf(cmd.ErrOrStderr(), "commandem: %s is paused; dispatching nothing new.\n", o.ID)
			break
		}
		if o.StopRequested != nil || o.KillRequested != nil {
			fmt.Fprintf(cmd.ErrOrStderr(), "commandem: %s has a stop/kill request pending; dispatching nothing new.\n", o.ID)
			break
		}
		if agents.StopRequested() {
			fmt.Fprintln(cmd.ErrOrStderr(), "commandem: the machine-wide kill sentinel is set (`commandem kill`); dispatching nothing new.")
			break
		}
		if ctx.Err() != nil {
			fmt.Fprintln(cmd.ErrOrStderr(), "commandem: interrupted; dispatching nothing new.")
			break
		}

		ready := operation.ReadyStages(o)
		if len(ready) == 0 {
			// Either genuinely finished (caught by status.Terminal() above
			// next loop) or a stage needs the owner (awaiting_review/
			// degraded) -- either way, nothing more to do unattended.
			break
		}
		stageIdx := ready[0]
		if err := opCheckGateBindings(o, stageIdx, time.Now()); err != nil {
			return opError(cmd, err)
		}
		stageWarnings, err := opCheckExperimentIntents(o, stageIdx)
		if err != nil {
			return opError(cmd, err)
		}
		previousWarnings := len(studyWarnings)
		studyWarnings = opMergeExperimentAdvisories(studyWarnings, stageWarnings)
		if !asJSON {
			opPrintExperimentAdvisories(cmd.ErrOrStderr(), studyWarnings[previousWarnings:])
		}
		lanes, results, derr := opDispatchStage(ctx, o, stageIdx)
		if derr != nil {
			return opError(cmd, fmt.Errorf("dispatch stage %d: %w", stageIdx, derr))
		}
		if len(lanes) > 0 {
			fmt.Fprintf(cmd.ErrOrStderr(), "commandem: op %s stage %d: dispatched %d lane(s).\n", o.ID, stageIdx, len(lanes))
		}
		if err := opApplyDispatchResults(o.ID, stageIdx, lanes, results); err != nil {
			return opError(cmd, fmt.Errorf("record stage %d dispatch: %w", stageIdx, err))
		}
		integ, ierr := opIntegrateStage(ctx, o.ID, stageIdx, false)
		if ierr != nil {
			return opError(cmd, fmt.Errorf("integrate stage %d: %w", stageIdx, ierr))
		}
		if integ != nil {
			fmt.Fprintf(cmd.ErrOrStderr(), "commandem: op %s stage %d: integration %s (%d landed, %d conflicted).\n",
				o.ID, stageIdx, integ.Status, len(integ.Landed), len(integ.Conflicted))
		}
		// Loop: Derive (reloaded fresh at the top) decides whether a later
		// stage is now ready, or whether this one needs the owner.
	}

	// No-dispatch exits (all skipped, pause or stop) may never integrate.
	// Refresh only derived caches under the lock against the latest record;
	// never save the loop's older snapshot over concurrent control changes.
	if err := operation.Open().Update(o.ID, func(latest *operation.Operation) error {
		now := time.Now()
		for i := range latest.Stages {
			latest.Stages[i].Status = operation.DeriveStageStatus(&latest.Stages[i])
		}
		latest.Status = operation.Derive(latest, now)
		return nil
	}); err != nil {
		return opError(cmd, fmt.Errorf("refresh operation completion status: %w", err))
	}
	final, err := operation.Open().Load(o.ID)
	if err != nil {
		return opError(cmd, err)
	}
	final.Status = operation.Derive(final, time.Now())
	if asJSON {
		return opJSON(cmd, "operation", final, studyWarnings)
	}
	fmt.Fprint(cmd.OutOrStdout(), operation.Render(operation.PlanResult{Operation: final}))
	return 0
}
