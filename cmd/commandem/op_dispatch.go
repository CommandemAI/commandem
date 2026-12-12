package main

// op_dispatch.go is the I/O half of `op start --execute` (Mission 850 P3,
// task t-b7732e5f): it dispatches one stage's lanes with a bounded fan-out
// through the SAME guarded runtime every conduct/orchestrate worker already
// uses (runAcrossProjects -- the RiskyToolDenylist floor, the kill switch,
// per-run turn/budget caps, receipts, queue-visible AgentRuns). It is a
// direct, deliberate reuse of that existing dispatch core, not a new
// dispatch primitive: `conduct --assign` already proved out "dispatch a
// previously-resolved plan verbatim" (the operation runner design note (internal)
// section 6.1); calling runAcrossProjects in-process rather than shelling a
// `conduct` subprocess gets the identical guarantees with a smaller surface
// and keeps the SAME COMMANDEM_CLAUDE_BIN fake-claude test seam
// TestOpPlanDispatchesNothing already uses working unchanged here.
//
// Honest, recorded scope reduction versus the full design: a stage's lanes
// dispatch UNSTAMPED (swarm: nil in acrossRunOpts) rather than as one
// internal/swarm record per stage, and each lane runs in a THROWAWAY
// internal/worktree (runAcrossProjects' existing isolation), not a durable
// internal/workbench (the design's WorktreeProvisioner seam, P2 in the full
// design, never built). Both are named here and in
// the operation runner design note (internal)'s "P3 implementation record" section rather than silently
// dropped; neither affects the guardrails a lane runs under.

import (
	"context"
	"fmt"
	"github.com/CommandemAI/commandem/internal/autopilot"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/operation"
	"github.com/CommandemAI/commandem/internal/orchestrate"
	"github.com/CommandemAI/commandem/internal/registry"
)

// opResolveRegistryProject finds a registered project by EXACT name (a
// Lane.Project is always the registry name `op plan` read it from, never a
// pattern -- op plan/adjust is the only place a project name enters an
// operation record, so no fuzzy resolution is needed or wanted here).
func opResolveRegistryProject(name string) (registry.ProjectConfig, error) {
	projects, err := registry.Load()
	if err != nil {
		return registry.ProjectConfig{}, fmt.Errorf("load registry: %w", err)
	}
	for _, p := range projects {
		if p.Name == name {
			return p, nil
		}
	}
	return registry.ProjectConfig{}, fmt.Errorf("lane project %q no longer resolves in the registry; re-register the project or replan: %w", name, registry.ErrNotRegistered)
}

// opDispatchStage dispatches every still-LanePlanned lane of stage idx with a
// bounded fan-out (o.Caps.Fanout, default 3 -- the same fleet-wide ceiling
// every other fan-out verb shares, clamped by maxFanoutCeiling()) and BLOCKS
// until every launched lane reaches a terminal autopilot outcome. There is
// no asynchronous "dispatched but still running" state from this function's
// caller's point of view: by the time it returns, the stage's lane fan-out
// is entirely done (this is what lets `op start --execute`'s loop stay a
// single, synchronous, user-watched foreground process -- "no daemon, no
// schedule" -- while still "advancing stages as dependencies finish").
//
// Results are returned in the SAME order as the lanes passed to it, so the
// caller can zip them back onto Stage.Lanes by index.
func opDispatchStage(ctx context.Context, o *operation.Operation, stageIdx int) ([]operation.Lane, []orchestrate.SubResult, error) {
	if err := opCheckGateBindings(o, stageIdx, time.Now()); err != nil {
		return nil, nil, err
	}
	if _, err := opCheckExperimentIntents(o, stageIdx); err != nil {
		return nil, nil, err
	}
	if err := opCheckRouteBindings(o, stageIdx); err != nil {
		return nil, nil, err
	}
	stage := &o.Stages[stageIdx]
	var lanes []operation.Lane
	var assignments []projectAssignment
	for _, lane := range stage.Lanes {
		if lane.State != operation.LanePlanned {
			continue
		}
		if lane.MaxBudgetUSD != 0 {
			if _, err := validateRunBudgetUSD("lane max_budget_usd", lane.MaxBudgetUSD); err != nil {
				return nil, nil, fmt.Errorf("lane %s: %w", lane.ID, err)
			}
		}
		proj, err := opResolveRegistryProject(lane.Project)
		if err != nil {
			return nil, nil, fmt.Errorf("stage %d lane %s: %w", stageIdx, lane.ID, err)
		}
		lanes = append(lanes, lane)
		// Carry the lane's own durable Mission reference onto the run/receipt
		// this dispatch produces (Mission m-fed79cd3): each lane in a stage
		// already knows its own operation.Lane.MissionRef, so it rides through
		// as a per-assignment initialWorkerRoute override rather than one
		// shared acrossRunOpts.missionRef for the whole stage (lanes in one
		// stage can belong to different Missions).
		expected := lane
		route := &initialWorkerRoute{missionRef: lane.MissionRef, frozen: lane.AuthorizedRoute, gate: lane.GateContract,
			maxTurns: lane.MaxTurns, maxBudget: lane.MaxBudgetUSD,
			onAdmittedRun: func(admitted fleetRunAdmission) error {
				return opPublishAdmittedRun(o.ID, stageIdx, expected, admitted)
			},
		}
		assignments = append(assignments, projectAssignment{proj: proj, task: lane.Task, route: route})
	}
	if len(assignments) == 0 {
		return nil, nil, nil
	}

	fanout := o.Caps.Fanout
	if fanout <= 0 {
		fanout = 3
	}
	if fanout > maxFanoutCeiling() {
		fanout = maxFanoutCeiling()
	}

	results, err := runAcrossProjects(ctx, assignments, acrossRunOpts{
		fanout:    fanout,
		maxTurns:  o.Caps.MaxTurns,
		maxBudget: o.Caps.MaxBudgetUSD,
		kind:      "op",
		branchTag: "op",
		// Lane-level verify is deliberately NOT wired into the dispatch turn
		// itself (no --verify self-check loop here): the per-lane gate is the
		// INTEGRATOR's job (internal/operationintegrate), run AFTER the lane
		// finishes, against the project's own unchanged trunk -- exactly the
		// task scope's "(b) the integrator: per finished lane run its gate".
		// Running it twice (once mid-turn, once post-hoc) would buy nothing.
	})
	return lanes, results, err
}

// opPublishAdmittedRun publishes one exact, already-durable worker before
// provider entry. Update reloads under the operation lock, so concurrent lanes
// merge their own bindings without overwriting siblings or fresh control flags.
func opPublishAdmittedRun(operationID string, stageIdx int, expected operation.Lane, admitted fleetRunAdmission) error {
	if admitted.RunID == "" || admitted.Phase != agents.Executing || admitted.StartedAt.IsZero() ||
		admitted.Project != expected.Project || admitted.MissionRef != expected.MissionRef {
		return fmt.Errorf("op %s stage %d lane %s: invalid admitted run identity", operationID, stageIdx, expected.ID)
	}
	return operation.Open().Update(operationID, func(op *operation.Operation) error {
		if op.Status == operation.StatusDraft || op.Status.Terminal() {
			return fmt.Errorf("op %s: no longer authorized for active dispatch", op.ID)
		}
		if stageIdx < 0 || stageIdx >= len(op.Stages) {
			return fmt.Errorf("op %s: stage %d no longer exists", op.ID, stageIdx)
		}
		stage := &op.Stages[stageIdx]
		for li := range stage.Lanes {
			lane := &stage.Lanes[li]
			if lane.ID != expected.ID {
				continue
			}
			if lane.Project != expected.Project || lane.MissionRef != expected.MissionRef ||
				lane.Task != expected.Task || lane.RouteRevision != expected.RouteRevision ||
				lane.MaxTurns != expected.MaxTurns || lane.MaxBudgetUSD != expected.MaxBudgetUSD {
				return fmt.Errorf("op %s stage %d lane %s: admitted lane binding changed", op.ID, stageIdx, expected.ID)
			}
			currentRoute, expectedRoute := "", ""
			if lane.AuthorizedRoute != nil {
				currentRoute = lane.AuthorizedRoute.Revision
			}
			if expected.AuthorizedRoute != nil {
				expectedRoute = expected.AuthorizedRoute.Revision
			}
			currentGate, expectedGate := "", ""
			if lane.GateContract != nil {
				currentGate = lane.GateContract.Revision
			}
			if expected.GateContract != nil {
				expectedGate = expected.GateContract.Revision
			}
			if currentRoute != expectedRoute || currentGate != expectedGate {
				return fmt.Errorf("op %s stage %d lane %s: admitted authorization binding changed", op.ID, stageIdx, expected.ID)
			}
			if lane.State == operation.LaneDispatched && lane.RunID == admitted.RunID {
				return nil // exact duplicate publication is harmless, never a new run.
			}
			if lane.State != operation.LanePlanned || lane.RunID != "" {
				return fmt.Errorf("op %s stage %d lane %s: admitted run conflicts with saved lane", op.ID, stageIdx, expected.ID)
			}
			lane.State, lane.RunID = operation.LaneDispatched, admitted.RunID
			if stage.DispatchedAt == nil {
				started := admitted.StartedAt
				stage.DispatchedAt = &started
			}
			stage.Status = operation.DeriveStageStatus(stage)
			op.Status = operation.Derive(op, admitted.StartedAt)
			return nil
		}
		return fmt.Errorf("op %s stage %d lane %s: admitted lane no longer exists", op.ID, stageIdx, expected.ID)
	})
}

// opIsCompletionReason reports whether reason is a genuine, DECLARED
// completion signal from autopilot's own Reason vocabulary (internal/
// autopilot/autopilot.go) -- "sentinel" (hit AUTOPILOT_DONE), "verified"
// (--verify passed), or "until" (a --until goal-check passed). Every other
// value ("error", "quota_exhausted", "stopped", "blocked", "max-turns",
// "budget") means the lane's run ended WITHOUT the agent declaring the work
// done, so an empty Branch alongside one of THOSE is not a safe "nothing to
// do" -- it could be a crash, a kill, a resource exhaustion, or the agent
// giving up partway. "blocked" (AUTOPILOT_BLOCKED, the agent explicitly
// declaring the goal impossible) is deliberately excluded too: an honest
// "I can't do this" is still not the Mission actually being done, and a
// dependent stage's own dependency genuinely was not satisfied.
//
// Mission 850 P3 audit finding #1 (2026-10-15, CONFIRMED by a real run with
// a fake claude that exits 1): a naive "no branch = no-op" check promoted a
// genuinely CRASHED lane straight to LaneIntegrated, the whole operation
// reported "finished", and a dependent stage dispatched on work that never
// ran (TestOpStartExecuteCrashedLaneNeverIntegratesAndBlocksDependent).
func opIsCompletionReason(reason string) bool {
	return autopilot.IsCompletionReason(reason)
}

// opApplyDispatchResults writes each lane's dispatch outcome back onto the
// Operation record under the store's own lock. Every terminal provider result
// stays LaneDispatched until the integrator has checked its evidence. A clean
// no-branch completion is still a claim, not proof that its Mission is done;
// the integrator evaluates it and retains review evidence without advancing
// a dependent stage. An errored/non-completion no-branch result still poisons
// the stage as a crashed lane (audit finding #1).
func opApplyDispatchResults(operationID string, stageIdx int, lanes []operation.Lane, results []orchestrate.SubResult) error {
	if len(lanes) == 0 {
		return nil
	}
	byID := make(map[string]orchestrate.SubResult, len(results))
	for i, l := range lanes {
		if i < len(results) {
			byID[l.ID] = results[i]
		}
	}
	now := time.Now()
	return operation.Open().Update(operationID, func(op *operation.Operation) error {
		if stageIdx < 0 || stageIdx >= len(op.Stages) {
			return fmt.Errorf("op %s: stage %d no longer exists", op.ID, stageIdx)
		}
		stage := &op.Stages[stageIdx]
		if stage.DispatchedAt == nil {
			stage.DispatchedAt = &now
		}
		for li := range stage.Lanes {
			lane := &stage.Lanes[li]
			res, ok := byID[lane.ID]
			if !ok {
				continue
			}
			lane.State = operation.LaneDispatched
			lane.Branch = res.Branch
			lane.Tip = opLaneTip(lane.Project, res.Branch)
			lane.DiffStat = res.DiffStat
			lane.Reason = res.Reason
			lane.RunID = res.RunID
			lane.Err = res.Err
			lane.RouteEscalationRefusals = res.RouteEscalationRefusals
		}
		op.AppendEvent(operation.Event{At: now, Kind: operation.EventStageDispatched, StageIndex: &stageIdx,
			Detail: fmt.Sprintf("%d lane(s) dispatched", len(lanes)), Actor: "scheduler"})
		return nil
	})
}
