package main

// op_integrate.go is the I/O half of the integrator (Mission 850 P3, task
// t-b7732e5f): it groups one stage's finished, branch-producing lanes BY
// PROJECT (a stage can span several projects; internal/operationintegrate
// itself knows only one repo at a time, see its own package doc), resolves
// each lane's verify command and the project's full-suite command from the
// real registry, runs internal/operationintegrate.IntegrateProject per
// project, and merges the results into ONE Stage.Integration record before
// persisting it and promoting any landed lane to LaneIntegrated.
//
// Invoked from two places: the `op start --execute` scheduler loop (AFTER a
// stage's dispatch completes, respecting the operation's own frozen
// AutoIntegrate preference), and the manual `op integrate <id> --execute`
// verb (section 10 of docs/design-operation-runner.md's CLI surface, the
// escape valve out of (owner request) -- an explicit, owner-typed
// `--execute` always attempts the merge if the evidence supports it,
// regardless of the operation's own frozen preference, mirroring the project
// convention that an explicit `--execute` IS the authorization event).

import (
	"context"
	"fmt"
	"time"

	"github.com/CommandemAI/commandem/internal/operation"
	"github.com/CommandemAI/commandem/internal/operationintegrate"
	"github.com/CommandemAI/commandem/internal/registry"
)

// opIntegratableLanes partitions stage idx's lanes into those the integrator
// must evaluate (dispatched, produced a branch, not yet landed) grouped by
// project, in lane order within each project.
func opIntegratableLanes(o *operation.Operation, stageIdx int) map[string][]operation.Lane {
	byProject := map[string][]operation.Lane{}
	for _, lane := range o.Stages[stageIdx].Lanes {
		if lane.State != operation.LaneDispatched || lane.Branch == "" {
			continue
		}
		byProject[lane.Project] = append(byProject[lane.Project], lane)
	}
	return byProject
}

// opResolveVerifyAndSuite resolves one project's live check_command (the
// default for both a lane's own Verify and the stack's full-suite command --
// "the same gate the project already trusts", design section 7.2 step 4).
func opResolveVerifyAndSuite(proj registry.ProjectConfig) string {
	cmd := proj.CheckCommand
	if live, err := registry.LoadManifest(proj.WorkingDir); err == nil && live.CheckCommand != "" {
		cmd = live.CheckCommand
	}
	return cmd
}

// opIntegrateStage runs the integrator over stage idx's integratable lanes
// (grouped by project), merges every project's internal/operationintegrate
// result into one operation.Integration record, and persists it along with
// any lane-state promotion (LaneDispatched -> LaneIntegrated for a landed
// lane). forceAutoIntegrate, when true, attempts the merge regardless of the
// operation's own frozen AutoIntegrate preference (the manual `op integrate
// --execute` path); the scheduler loop always passes false (honoring
// whatever was decided at `op start` authorization time, "frozen at
// authorization" like every other cap in this project).
//
// Returns the (possibly nil, when there was nothing to integrate) merged
// Integration record for display, and an error only for a genuine I/O
// failure (never for an honest "nothing landed" outcome -- that is a result,
// not an error).
func opIntegrateStage(ctx context.Context, operationID string, stageIdx int, forceAutoIntegrate bool) (*operation.Integration, error) {
	o, err := operation.Open().Load(operationID)
	if err != nil {
		return nil, err
	}
	if stageIdx < 0 || stageIdx >= len(o.Stages) {
		return nil, fmt.Errorf("op %s: stage %d does not exist", o.ID, stageIdx)
	}
	byProject := opIntegratableLanes(o, stageIdx)
	if len(byProject) == 0 {
		return nil, nil
	}
	autoIntegrate := o.AutoIntegrate || forceAutoIntegrate

	now := time.Now()
	merged := &operation.Integration{Status: "passed", StackedAt: &now}
	anyFailed, anyAwaiting := false, false
	var allLanded []string

	for projectName, lanes := range byProject {
		proj, rerr := opResolveRegistryProject(projectName)
		if rerr != nil {
			merged.Notes = append(merged.Notes, fmt.Sprintf("[%s] %v", projectName, rerr))
			anyAwaiting = true
			continue
		}
		suite := opResolveVerifyAndSuite(proj)
		var candidates []operationintegrate.Candidate
		for _, l := range lanes {
			verify := l.Verify
			if verify == "" {
				verify = suite
			}
			candidates = append(candidates, operationintegrate.Candidate{LaneID: l.ID, Branch: l.Branch, Verify: verify})
		}
		res, ierr := operationintegrate.IntegrateProject(ctx, operationintegrate.Config{
			AutoIntegrate: autoIntegrate,
			SuiteCommand:  suite,
		}, proj.WorkingDir, candidates)
		if ierr != nil {
			merged.Notes = append(merged.Notes, fmt.Sprintf("[%s] integration error: %v", projectName, ierr))
			anyFailed = true
			continue
		}
		merged.Order = append(merged.Order, res.Integration.Order...)
		merged.LaneVerdicts = append(merged.LaneVerdicts, res.Integration.LaneVerdicts...)
		merged.SuiteRuns = append(merged.SuiteRuns, res.Integration.SuiteRuns...)
		merged.Landed = append(merged.Landed, res.Integration.Landed...)
		merged.Conflicted = append(merged.Conflicted, res.Integration.Conflicted...)
		for _, n := range res.Integration.Notes {
			merged.Notes = append(merged.Notes, fmt.Sprintf("[%s] %s", projectName, n))
		}
		switch res.Integration.Status {
		case "failed", "conflict":
			anyFailed = true
		case "awaiting_review":
			anyAwaiting = true
		}
		allLanded = append(allLanded, res.Integration.Landed...)
	}

	switch {
	case anyFailed:
		merged.Status = "failed"
	case anyAwaiting:
		merged.Status = "awaiting_review"
	default:
		merged.Status = "passed"
	}

	landedSet := make(map[string]bool, len(allLanded))
	for _, id := range allLanded {
		landedSet[id] = true
	}

	err = operation.Open().Update(operationID, func(op *operation.Operation) error {
		if stageIdx < 0 || stageIdx >= len(op.Stages) {
			return fmt.Errorf("op %s: stage %d no longer exists", op.ID, stageIdx)
		}
		stage := &op.Stages[stageIdx]
		stage.Integration = merged
		for li := range stage.Lanes {
			if landedSet[stage.Lanes[li].ID] {
				stage.Lanes[li].State = operation.LaneIntegrated
			}
		}
		if merged.Status == "passed" {
			endedAt := now
			stage.EndedAt = &endedAt
		}
		kind := operation.EventStageIntegrated
		op.AppendEvent(operation.Event{At: now, Kind: kind, StageIndex: &stageIdx,
			Detail: fmt.Sprintf("integration %s (%d landed, %d conflicted)", merged.Status, len(merged.Landed), len(merged.Conflicted)), Actor: "scheduler"})
		return nil
	})
	if err != nil {
		return nil, err
	}
	return merged, nil
}
