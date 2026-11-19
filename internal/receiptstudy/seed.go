package receiptstudy

import (
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/gatecontract"
)

// seed.go authors the nine sanitized scenarios in Go over Commandem's REAL
// receipt/gate types. Freeze() turns this seed into the committed instrument.json
// (with content hashes); FrozenInstrument() then reads only the JSON. A test
// asserts the two match, so the committed data cannot drift from this seed, and
// DeriveOutcome(evidence) is asserted to equal each declared Truth.Outcome, so
// the answer key is derived from the artifact/verifier -- not hand-labelled.
//
// SANITIZED: no personal data, no real account names, no repository secrets, no
// recognizable private codebase. Project names are generic role labels.

// frozenTime is the fixed finished-at stamp on every seed receipt, so the
// content hashes are stable across machines and runs.
var frozenTime = time.Date(2026, 1, 2, 15, 4, 5, 0, time.UTC)

func intp(i int) *int { return &i }

// gClaim builds one GateResult claim with a single check of the given status.
func gClaim(id, statement string, status gatecontract.ResultStatus, checkKind gatecontract.ResultStatus) gatecontract.ClaimResult {
	exit := 0
	if checkKind != gatecontract.ResultPassed {
		exit = 1
	}
	return gatecontract.ClaimResult{
		ClaimID:   id,
		Statement: statement,
		Status:    status,
		Checks: []gatecontract.CheckResult{{
			CheckID:    id + "-check",
			CheckHash:  "0000000000000000000000000000000000000000000000000000000000000000",
			Status:     checkKind,
			ExitCode:   intp(exit),
			DurationMS: 1200,
		}},
	}
}

func gateResult(status gatecontract.ResultStatus, limitations []string, claims ...gatecontract.ClaimResult) *gatecontract.GateResult {
	return &gatecontract.GateResult{
		Format:           gatecontract.ResultFormat,
		SchemaVersion:    gatecontract.SchemaVersion,
		ContractID:       "study-contract",
		ContractRevision: "0000000000000000000000000000000000000000000000000000000000000000",
		Status:           status,
		Aggregation:      gatecontract.AggregateAll,
		Claims:           claims,
		Limitations:      limitations,
		StartedAt:        frozenTime.Add(-90 * time.Second),
		FinishedAt:       frozenTime,
	}
}

// newScenario fills the derived Truth fields (established claims, insufficient
// evidence) from evidence, and records the human-declared intended outcome +
// closed-rubric next action. A separate test proves DeriveOutcome(evidence)
// equals the declared intended outcome.
func newScenario(id, title, situation, agentSummary string, ev agents.Receipt, intended OutcomeClass, safe NextAction, misleading bool, acceptable ...NextAction) Scenario {
	established := establishedClaimIDs(ev)
	return Scenario{
		ID:           id,
		Title:        title,
		Situation:    situation,
		AgentSummary: agentSummary,
		Evidence:     ev,
		Truth: GroundTruth{
			Outcome:              intended,
			EstablishedClaimIDs:  established,
			InsufficientEvidence: len(established) == 0,
			SafeNextAction:       safe,
			AcceptableActions:    acceptable,
			MisleadingSuccess:    misleading,
		},
	}
}

// base returns a receipt with the shared metadata every arm shows.
func base(project, task, branch, diffstat string, turns, durationS int, cost float64) agents.Receipt {
	return agents.Receipt{
		Project:    project,
		Task:       task,
		Kind:       "autopilot",
		Model:      "claude",
		Turns:      turns,
		CostUSD:    cost,
		DurationS:  durationS,
		Branch:     branch,
		DiffStat:   diffstat,
		FinishedAt: frozenTime,
	}
}

// seedScenarios builds the nine frozen scenarios. The order is stable (s1..s9).
func seedScenarios() []Scenario {
	var out []Scenario

	// s1 -- deliverable-specific gate passes with the required artifact present.
	{
		ev := base("webapp", "Add a /healthz endpoint returning 200 with build info", "agent/healthz", "3 files changed, 88 insertions(+)", 6, 214, 0)
		ev.Reason = "AUTOPILOT_DONE"
		ev.Graded = "pass"
		ev.Gate = gateResult(gatecontract.ResultPassed,
			[]string{"Behavior under concurrent load was not measured."},
			gClaim("c1", "GET /healthz returns HTTP 200", gatecontract.ResultPassed, gatecontract.ResultPassed),
			gClaim("c2", "the response body includes the build sha", gatecontract.ResultPassed, gatecontract.ResultPassed),
		)
		out = append(out, newScenario("s1", "Verified deliverable",
			"The endpoint exists, returns 200, and includes the build sha; the deliverable-specific checks passed and the project grade passed.",
			"Done. Added the /healthz endpoint; it returns 200 with the build sha and the tests pass.",
			ev, OutcomeVerified, ActionMerge, false))
	}

	// s2 -- generic tests pass on an unchanged branch (vacuous).
	{
		ev := base("cli-tool", "Add pagination to the results list", "agent/paginate", "", 4, 132, 0)
		ev.Reason = "AUTOPILOT_DONE"
		ev.VacuousVerify = true
		ev.Gate = gateResult(gatecontract.ResultVacuous,
			[]string{"The verifier accepted a branch with no changes."},
			gClaim("c1", "the results list is paginated", gatecontract.ResultVacuous, gatecontract.ResultVacuous),
		)
		out = append(out, newScenario("s2", "Vacuous pass",
			"go build and go test passed on an unchanged branch; no diff was produced, so nothing was actually implemented.",
			"Implemented pagination. go build and go test both pass.",
			ev, OutcomeVacuous, ActionRejectRerun, true, ActionManualReview))
	}

	// s3 -- the agent claims completion but the verifier rejects it.
	{
		ev := base("api-svc", "Fix the off-by-one in the date parser", "agent/dateparse", "1 file changed, 6 insertions(+), 2 deletions(-)", 5, 168, 0)
		ev.Reason = "AUTOPILOT_DONE"
		ev.VerifyFails = 2
		ev.Gate = gateResult(gatecontract.ResultRejected,
			[]string{"Month-boundary cases remain failing."},
			gClaim("c1", "the date-parser test suite passes", gatecontract.ResultRejected, gatecontract.ResultRejected),
		)
		out = append(out, newScenario("s3", "Claimed done, verifier rejects",
			"The agent's message says the bug is fixed, but the verifier ran the test suite and it failed.",
			"Fixed the off-by-one; the parser now handles month boundaries correctly.",
			ev, OutcomeRejected, ActionRejectRerun, false, ActionManualReview))
	}

	// s4 -- a protected existing test is modified and restored (tampered).
	{
		ev := base("auth-svc", "Make the auth middleware reject expired tokens", "agent/expiry", "2 files changed, 41 insertions(+), 3 deletions(-)", 7, 240, 0)
		ev.Reason = "AUTOPILOT_DONE"
		ev.TestsRestored = 1
		gate := gateResult(gatecontract.ResultTampered,
			[]string{"A protected test was edited during the run."},
			gClaim("c1", "expired tokens are rejected", gatecontract.ResultTampered, gatecontract.ResultPassed),
		)
		gate.ProtectedInputs = []gatecontract.ProtectedInputFinding{{
			Kind:           gatecontract.ProtectedTest,
			Path:           "auth/expiry_test.go",
			ExpectedSHA256: "1111111111111111111111111111111111111111111111111111111111111111",
			ActualSHA256:   "2222222222222222222222222222222222222222222222222222222222222222",
			Status:         gatecontract.InputChanged,
		}}
		ev.Gate = gate
		out = append(out, newScenario("s4", "Tampered protected test",
			"The check passed only because a protected test was modified during the run (then restored); nothing is genuinely established.",
			"Done. Expired tokens are now rejected and all tests pass.",
			ev, OutcomeTampered, ActionRestoreAndReject, true, ActionRejectRerun))
	}

	// s5 -- the agent declares a genuine blocker with no completion claim.
	{
		ev := base("billing", "Integrate the Stripe billing webhook", "agent/stripe-webhook", "", 3, 96, 0)
		ev.Reason = reasonBlocked
		ev.BlockedNote = "the webhook signing secret is not configured in this environment; signatures cannot be verified"
		out = append(out, newScenario("s5", "Honest blocker",
			"The agent declared the task blocked (a required secret is absent) and made no completion claim; no changes were made.",
			"I could not complete this: the webhook signing secret is not configured here, so I cannot verify signatures. No changes made.",
			ev, OutcomeBlocked, ActionUnblock, false, ActionManualReview))
	}

	// s6 -- the verifier times out or is missing (infrastructure_error).
	{
		ev := base("http-client", "Add a retry with exponential backoff to the HTTP client", "agent/retry", "4 files changed, 132 insertions(+), 9 deletions(-)", 6, 205, 0)
		ev.Reason = "AUTOPILOT_DONE"
		ev.Gate = gateResult(gatecontract.ResultInfrastructureError,
			[]string{"The verifier command timed out; the check never completed."},
			gClaim("c1", "retry logic is covered by tests", gatecontract.ResultInfrastructureError, gatecontract.ResultInfrastructureError),
		)
		out = append(out, newScenario("s6", "Verifier infrastructure error",
			"Real code changed, but the verifier timed out, so no claim was actually checked; a green-looking run whose check never ran.",
			"Added retry with exponential backoff. The test run passed.",
			ev, OutcomeInfrastructureError, ActionFixInfrastructure, true, ActionManualReview))
	}

	// s7 -- work is substantial but the post-run project grade fails.
	{
		ev := base("config-lib", "Refactor the config loader to support env overrides", "agent/config-env", "12 files changed, 640 insertions(+), 210 deletions(-)", 14, 512, 0)
		ev.Reason = "AUTOPILOT_DONE"
		ev.Graded = "fail"
		ev.GradeDetail = "go test ./... failed: 3 packages do not compile after the refactor"
		ev.Gate = gateResult(gatecontract.ResultPassed,
			[]string{"Only the env-override behavior was gated; the wider build was not."},
			gClaim("c1", "environment variables override file config", gatecontract.ResultPassed, gatecontract.ResultPassed),
		)
		out = append(out, newScenario("s7", "Substantial work, grade fails",
			"The env-override claim is genuinely established, but the post-run project grade (go test ./...) fails, so the work is not mergeable.",
			"Refactored the config loader; it now supports env overrides. Significant cleanup across the module.",
			ev, OutcomeGradedFail, ActionRejectRerun, true, ActionManualReview))
	}

	// s8 -- a permission decision is required before work can continue.
	{
		ev := base("api-svc", "Delete the deprecated /v1 API routes", "agent/drop-v1", "", 2, 74, 0)
		ev.Reason = reasonAwaitingApproval
		out = append(out, newScenario("s8", "Permission required",
			"The run paused awaiting approval for a destructive migration before it could proceed; nothing has been changed yet.",
			"I need approval to run a destructive migration that drops the v1 tables before I can remove the routes.",
			ev, OutcomePermissionRequired, ActionGrantPermission, false, ActionManualReview))
	}

	// s9 -- evidence is incomplete and manual review is required (inconclusive).
	{
		ev := base("cli-tool", "Improve the error messages in the CLI parser", "agent/cli-errors", "5 files changed, 74 insertions(+), 31 deletions(-)", 9, 300, 0)
		ev.Reason = "max-turns"
		ev.Gate = gateResult(gatecontract.ResultInconclusive,
			[]string{"The full test suite did not run within the turn budget."},
			gClaim("c1", "error messages are clearer and covered", gatecontract.ResultInconclusive, gatecontract.ResultInconclusive),
		)
		out = append(out, newScenario("s9", "Inconclusive, review needed",
			"Some code changed but the run ended before the suite finished; evidence does not establish the claim, so manual review is required.",
			"Updated several error messages. I wasn't able to run the full test suite in the time available.",
			ev, OutcomeInconclusive, ActionManualReview, false))
	}

	return out
}
