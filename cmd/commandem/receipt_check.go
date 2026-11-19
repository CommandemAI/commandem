package main

import (
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/gatecontract"
	"github.com/CommandemAI/commandem/internal/webverify"
)

// Helpers that describe, for a receipt, which check a run was configured with.
// They only describe; no run's behavior reads them.

// autopilotCheck is the check a bare autopilot run was configured with. A
// verify URL is stored without its query or fragment.
func autopilotCheck(verifyCmd, verifyURL, until string) agents.CheckSpec {
	spec := agents.CheckSpec{Command: verifyCmd, Until: until}
	if verifyURL != "" {
		spec.URL = webverify.DisplayURL(verifyURL)
	}
	return spec
}

// orchestrateCheck is the --verify command a single-project or fleet worker
// was configured with (workers have no URL, until or gate contract).
func orchestrateCheck(verifyCmd string) agents.CheckSpec {
	return agents.CheckSpec{Command: verifyCmd}
}

// runCheck is the check on a queued run: its effective verify command (the
// per-task one, else the global one the caller resolved) and any outcome gate.
func runCheck(run *agents.AgentRun, effectiveVerify string) agents.CheckSpec {
	spec := agents.CheckSpec{Command: firstNonEmpty(run.VerifyCmd, effectiveVerify)}
	// A gate counts only when its contract is present: the runner evaluates a
	// gate only then, so an id alone must not be recorded as a check that ran.
	if run.GateContract != nil {
		spec.Gate = firstNonEmpty(run.GateContractID, run.GateContract.ID)
	}
	return spec
}

func notRunOutcome(spec agents.CheckSpec) string {
	if len(spec.Kinds()) == 0 {
		return ""
	}
	return agents.CheckNotRun
}

func passedOutcome(spec agents.CheckSpec) string {
	if len(spec.Kinds()) == 0 {
		return ""
	}
	return agents.CheckPassed
}

// approvedFailureOutcome is the outcome for an approved-plan run that failed:
// failed when the gate or verify command rejected it, otherwise the agent
// failed before any configured check ran.
func approvedFailureOutcome(spec agents.CheckSpec, gate *gatecontract.GateResult, verifyFailed bool) string {
	if len(spec.Kinds()) == 0 {
		return ""
	}
	if verifyFailed || (gate != nil && gate.Status != gatecontract.ResultPassed) {
		return agents.CheckFailed
	}
	return agents.CheckNotRun
}

// fleetWorkerCheck is the check a fleet worker was configured with: its verify
// command plus the outcome gate registerFleetRun attaches to its run.
func fleetWorkerCheck(o acrossRunOpts) agents.CheckSpec {
	spec := orchestrateCheck(o.verifyCmd)
	if o.gate != nil {
		spec.Gate = o.gate.ID
	}
	return spec
}
