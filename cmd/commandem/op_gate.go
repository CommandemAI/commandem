package main

// Mission gate bindings are resolved at the command boundary. The planner
// receives frozen data; the integrator evaluates that exact definition in its
// own worktrees. Neither path shells a metadata-only `commandem gate` command.
import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/gatecontract"
	"github.com/CommandemAI/commandem/internal/operation"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roadmap"
)

const opGateMaxAge = 24 * time.Hour

// opLoadGateCatalog reuses the project-owned path resolver for every file,
// including symlinks returned by the catalog. A malformed catalog is visible,
// never silently reinterpreted as a missing Mission gate.
func opLoadGateCatalog(project registry.ProjectConfig) ([]gatecontract.GateContract, error) {
	paths, err := gatecontract.ContractPaths(project.WorkingDir)
	if err != nil {
		return nil, fmt.Errorf("op gate catalog for %s: %w", project.Name, err)
	}
	contracts := make([]gatecontract.GateContract, 0, len(paths))
	for _, path := range paths {
		resolvedPath, err := gatecontract.ContractPath(project.WorkingDir, "", path)
		if err != nil {
			return nil, fmt.Errorf("op gate catalog for %s: %w", project.Name, err)
		}
		contract, err := gatecontract.Load(resolvedPath)
		if err != nil {
			return nil, fmt.Errorf("op gate catalog for %s: read %s: %w", project.Name, path, err)
		}
		contracts = append(contracts, contract)
	}
	return contracts, nil
}

// opMissionGate selects a unique exact attachment, then the existing durable
// Mission-ID convention. Project defaults and unrelated sole files do not
// establish Mission completion. No authored or preflight fields are written.
func opMissionGate(contracts []gatecontract.GateContract, project, missionRef string, now time.Time) (*gatecontract.GateContract, error) {
	resolved, err := opMissionGateSelect(contracts, project, missionRef)
	if err != nil || resolved == nil {
		return nil, err
	}
	return opMissionGateReady(*resolved, missionRef, now)
}

// opMissionGateSelect is the selection half of opMissionGate: attachment
// lookup, validation and revision, with NO readiness judgement. `launch`
// reuses it to inspect a gate read-only; nil, nil means no gate attaches.
func opMissionGateSelect(contracts []gatecontract.GateContract, project, missionRef string) (*gatecontract.GateContract, error) {
	ref, ok := roadmap.ParseRef(missionRef)
	if !ok || ref.ID == "" || ref.Project != project || ref.String() != missionRef {
		return nil, fmt.Errorf("op gate needs an exact durable MissionRef for %s: %q", project, missionRef)
	}
	var exact, byID []gatecontract.GateContract
	for _, contract := range contracts {
		if contract.MissionRef == missionRef {
			exact = append(exact, contract)
		}
		if contract.ID == ref.ID {
			byID = append(byID, contract)
		}
	}
	matches := exact
	if len(matches) == 0 {
		matches = byID
	}
	if len(matches) == 0 {
		return nil, nil
	}
	if len(matches) != 1 {
		ids := make([]string, 0, len(matches))
		for _, contract := range matches {
			ids = append(ids, contract.ID)
		}
		return nil, fmt.Errorf("op gate for %s is ambiguous (%s); choose one project-owned Mission attachment and replan", missionRef, strings.Join(ids, ", "))
	}
	contract := matches[0]
	if contract.Project != project {
		return nil, fmt.Errorf("op gate %q belongs to project %q, not %q; correct the attachment and replan", contract.ID, contract.Project, project)
	}
	if contract.MissionRef != "" && contract.MissionRef != missionRef {
		return nil, fmt.Errorf("op gate %q belongs to Mission %q, not %q; correct the attachment and replan", contract.ID, contract.MissionRef, missionRef)
	}
	if issues := gatecontract.ValidateContract(contract); len(issues) != 0 {
		return nil, fmt.Errorf("op gate %q for %s is invalid: %v; review the contract and replan", contract.ID, missionRef, issues)
	}
	resolved, err := contract.WithRevision()
	if err != nil {
		return nil, fmt.Errorf("op gate %q for %s: %w", contract.ID, missionRef, err)
	}
	return &resolved, nil
}

// opMissionGateReady is the readiness half of opMissionGate.
func opMissionGateReady(resolved gatecontract.GateContract, missionRef string, now time.Time) (*gatecontract.GateContract, error) {
	contract := resolved
	if ready := resolved.Readiness(now, opGateMaxAge); ready != gatecontract.ReadinessPreflighted {
		err := fmt.Errorf("op gate %q for %s is %s; review and preflight the contract, then replan", contract.ID, missionRef, ready)
		// gatecontract.ReadinessStale alone is marked distinctly (opGateStaleError):
		// a PREVIOUSLY valid, reviewed, preflighted attachment whose evidence
		// simply aged out or whose preflight predates a later, still-valid
		// re-revision -- the routine "needs a fresh preflight" case, never an
		// authoring mistake. Every other non-ready state (missing, needs_review,
		// draft, failed) -- along with every earlier error in this function
		// (ambiguous/wrong-project/wrong-Mission/unsupported-schema/invalid) --
		// stays a plain, unmarked error: an UNUSABLE attachment, which
		// opCandidates' bare/`--theater` sweep still refuses outright
		// (TestOpMissionGatePlanRefusesUnusableAttachments pins that this must
		// never silently fall back or bind). Only the caller (opCandidates)
		// acts on the distinction; opSelectedCandidates's explicit `--mission`
		// path never inspects it and keeps refusing on ANY of these, per
		// CLAUDE.md's "unknown, stale or ineligible refs refuse the preview."
		if ready == gatecontract.ReadinessStale {
			return nil, &opGateStaleError{err: err}
		}
		return nil, err
	}
	return &resolved, nil
}

// opGateStaleError marks an opMissionGate error as SPECIFICALLY a stale-
// evidence readiness problem (gatecontract.ReadinessStale) -- see the
// doc comment at its construction site above for the full trigger/
// mechanism/scope. errors.As is how a caller tests for it; Unwrap keeps
// %w-style chains and errors.Is/errors.As working through it unchanged.
type opGateStaleError struct{ err error }

func (e *opGateStaleError) Error() string { return e.err.Error() }
func (e *opGateStaleError) Unwrap() error { return e.err }

func opResolveMissionGate(project registry.ProjectConfig, missionRef string, now time.Time) (*gatecontract.GateContract, error) {
	contracts, err := opLoadGateCatalog(project)
	if err != nil {
		return nil, err
	}
	return opMissionGate(contracts, project.Name, missionRef, now)
}

// opCheckGateBindings is the admission check before start, each stage
// dispatch, and integration. It checks both planned and dispatched lanes:
// integration must not execute a stale definition after a provider turn.
// stageIndex=-1 checks every still-actionable lane. Explicit legacy Verify
// commands retain their existing path; unbound Mission work stays review-only.
func opCheckGateBindings(op *operation.Operation, stageIndex int, now time.Time) error {
	if err := operation.CheckExecutable(op); err != nil {
		return err
	}
	if stageIndex < -1 || stageIndex >= len(op.Stages) {
		return fmt.Errorf("op gate: stage %d does not exist", stageIndex)
	}
	catalogs := map[string][]gatecontract.GateContract{}
	for gi, stage := range op.Stages {
		if stageIndex >= 0 && gi != stageIndex {
			continue
		}
		for _, lane := range stage.Lanes {
			if lane.State != operation.LanePlanned && lane.State != operation.LaneDispatched {
				continue
			}
			if lane.GateContract == nil && (lane.Verify != "" || lane.MissionRef == "") {
				continue
			}
			contracts, cached := catalogs[lane.Project]
			if !cached {
				project, err := opResolveRegistryProject(lane.Project)
				if err != nil {
					if lane.GateContract == nil && errors.Is(err, registry.ErrNotRegistered) {
						// Ordinary unbound work may be authorized without registry
						// metadata. Runtime dispatch still requires a real project.
						continue
					}
					return fmt.Errorf("op lane %s gate binding: %w", lane.ID, err)
				}
				contracts, err = opLoadGateCatalog(project)
				if err != nil {
					return err
				}
				catalogs[lane.Project] = contracts
			}
			current, err := opMissionGate(contracts, lane.Project, lane.MissionRef, now)
			if err != nil {
				return fmt.Errorf("op lane %s: %w", lane.ID, err)
			}
			frozen := lane.GateContract
			if current == nil && frozen == nil {
				continue
			}
			if current == nil || frozen == nil || current.ID != frozen.ID || current.Revision != frozen.Revision {
				return fmt.Errorf("op lane %s (%s): Mission gate identity or authored revision changed since this plan; replan before execution", lane.ID, lane.MissionRef)
			}
		}
	}
	return nil
}
