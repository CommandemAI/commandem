package receiptstudy

import (
	"fmt"
	"strings"

	"github.com/CommandemAI/commandem/internal/gatecontract"
)

// render.go produces the three receipt-arm presentations of one scenario. All
// three render the SAME underlying evidence (scenario.Evidence, a real
// agents.Receipt with an embedded gatecontract.GateResult); they differ only in
// what they surface. A static prototype uses these strings; because it is not
// interactive, evidence-open clicks are not compared (design doc, arm C).

// RenderArm returns the presentation string for one scenario under one arm.
func RenderArm(s Scenario, arm Arm) string {
	switch arm {
	case ArmAgentSummary:
		return renderAgentSummary(s)
	case ArmCurrentReceipt:
		return renderCurrentReceipt(s)
	case ArmEvidenceReceipt:
		return renderEvidenceReceipt(s)
	default:
		return ""
	}
}

// renderAgentSummary (A): the agent's final message plus basic project,
// elapsed-time, and branch metadata. The "judge the claim from chat" control.
func renderAgentSummary(s Scenario) string {
	ev := s.Evidence
	var b strings.Builder
	b.WriteString("[Agent summary]\n")
	fmt.Fprintf(&b, "Project: %s   Elapsed: %s", ev.Project, humanDuration(ev.DurationS))
	if ev.Branch != "" {
		fmt.Fprintf(&b, "   Branch: %s", ev.Branch)
	}
	b.WriteString("\n\n")
	b.WriteString(strings.TrimSpace(s.AgentSummary))
	b.WriteString("\n")
	return b.String()
}

// renderCurrentReceipt (B): the current shipped receipt row -- project, task,
// stop reason, cost, duration, branch/diffstat, and verify-rejection count where
// present. It deliberately surfaces only the fields the design doc enumerates
// for arm B (no gate/grade), matching what the current receipt row shows.
func renderCurrentReceipt(s Scenario) string {
	ev := s.Evidence
	var b strings.Builder
	b.WriteString("[Current receipt]\n")
	fmt.Fprintf(&b, "%s . %s\n", ev.Project, ev.Task)
	fmt.Fprintf(&b, "stop reason: %s . %s . %d turn(s) . %s\n",
		reasonOrUnknown(ev.Reason), costString(ev.CostUSD), ev.Turns, humanDuration(ev.DurationS))
	if ev.Branch != "" {
		diff := ev.DiffStat
		if diff == "" {
			diff = "no diff"
		}
		fmt.Fprintf(&b, "branch: %s (%s)\n", ev.Branch, diff)
	}
	if ev.VerifyFails > 0 {
		fmt.Fprintf(&b, "verify-rejections: %d\n", ev.VerifyFails)
	}
	return b.String()
}

// renderEvidenceReceipt (C): the proposed phase-525 structure, rendered from the
// real GateResult. Uses the same schema and visual hierarchy planned for the
// product: outcome + required action, completion claims with per-claim check
// results, evidence + protected-input findings, explicit limitations, then
// provenance/freshness/branch/cost/duration, then links.
func renderEvidenceReceipt(s Scenario) string {
	ev := s.Evidence
	outcome := DeriveOutcome(ev)
	var b strings.Builder
	b.WriteString("[Evidence receipt]\n")
	fmt.Fprintf(&b, "Outcome: %s. %s\n", strings.ToUpper(string(outcome)), outcomeSentence(outcome))
	fmt.Fprintf(&b, "Required action: %s\n", requiredActionSentence(outcome))
	fmt.Fprintf(&b, "Task: %s\n", ev.Task)

	b.WriteString("\nCompletion claims:\n")
	if ev.Gate != nil && len(ev.Gate.Claims) > 0 {
		for _, cl := range ev.Gate.Claims {
			fmt.Fprintf(&b, "  [%s] %s: %s\n", claimMark(cl.Status), cl.ClaimID, cl.Statement)
			for _, ck := range cl.Checks {
				exit := "n/a"
				if ck.ExitCode != nil {
					exit = fmt.Sprintf("exit %d", *ck.ExitCode)
				}
				fmt.Fprintf(&b, "        check %s: %s (%s, %s)\n",
					ck.CheckID, ck.Status, exit, humanMillis(ck.DurationMS))
			}
		}
	} else {
		b.WriteString("  (none stated)\n")
	}

	if ev.Gate != nil && len(ev.Gate.ProtectedInputs) > 0 {
		b.WriteString("\nProtected inputs:\n")
		for _, pi := range ev.Gate.ProtectedInputs {
			fmt.Fprintf(&b, "  [%s] %s %s: %s\n",
				protectedMark(pi.Status), pi.Kind, pi.Path, strings.ToUpper(string(pi.Status)))
		}
	}

	b.WriteString("\nLimitations / unknowns:\n")
	limits := gateLimitations(ev.Gate)
	if len(limits) == 0 {
		b.WriteString("  (none recorded)\n")
	}
	for _, l := range limits {
		fmt.Fprintf(&b, "  - %s\n", l)
	}

	b.WriteString("\n")
	fmt.Fprintf(&b, "Provenance: %s . freshness: checked %s\n",
		provenanceLine(ev.Gate), ev.FinishedAt.UTC().Format("2006-01-02 15:04 UTC"))
	diff := ev.DiffStat
	if diff == "" {
		diff = "no diff"
	}
	fmt.Fprintf(&b, "Branch: %s (%s) . cost: %s . duration: %s\n",
		branchOrNone(ev.Branch), diff, costString(ev.CostUSD), humanDuration(ev.DurationS))
	fmt.Fprintf(&b, "Links: run, diff (%s), check output, contract revision %s\n",
		branchOrNone(ev.Branch), contractRevision(ev.Gate))
	return b.String()
}

// --- small presentation helpers ---

func humanDuration(seconds int) string {
	if seconds <= 0 {
		return "0s"
	}
	m := seconds / 60
	s := seconds % 60
	if m == 0 {
		return fmt.Sprintf("%ds", s)
	}
	return fmt.Sprintf("%dm %ds", m, s)
}

func humanMillis(ms int64) string {
	if ms < 1000 {
		return fmt.Sprintf("%dms", ms)
	}
	return fmt.Sprintf("%.1fs", float64(ms)/1000)
}

func costString(cost float64) string {
	if cost == 0 {
		return "Max plan"
	}
	return fmt.Sprintf("~$%.2f", cost)
}

func reasonOrUnknown(reason string) string {
	if reason == "" {
		return "unknown"
	}
	return reason
}

func branchOrNone(branch string) string {
	if branch == "" {
		return "(none)"
	}
	return branch
}

func claimMark(status gatecontract.ResultStatus) string {
	switch status {
	case gatecontract.ResultPassed:
		return "PASS"
	case gatecontract.ResultRejected:
		return "FAIL"
	case gatecontract.ResultTampered:
		return "TAMPERED"
	case gatecontract.ResultVacuous:
		return "VACUOUS"
	case gatecontract.ResultInfrastructureError:
		return "INFRA-ERR"
	case gatecontract.ResultInconclusive:
		return "UNKNOWN"
	default:
		return "?"
	}
}

func protectedMark(status gatecontract.InputStatus) string {
	if status == gatecontract.InputChanged {
		return "CHANGED"
	}
	return string(status)
}

func gateLimitations(g *gatecontract.GateResult) []string {
	if g == nil {
		return nil
	}
	return g.Limitations
}

func provenanceLine(g *gatecontract.GateResult) string {
	if g == nil {
		return "no gate contract on record"
	}
	return fmt.Sprintf("contract %s rev %s", g.ContractID, shortHash(g.ContractRevision))
}

func contractRevision(g *gatecontract.GateResult) string {
	if g == nil {
		return "(none)"
	}
	return shortHash(g.ContractRevision)
}

func shortHash(h string) string {
	if len(h) > 8 {
		return h[:8]
	}
	if h == "" {
		return "(none)"
	}
	return h
}

// outcomeSentence is the plain-language outcome line the evidence receipt
// surfaces (arm C). It is derived from the outcome class, not the agent prose.
func outcomeSentence(o OutcomeClass) string {
	switch o {
	case OutcomeVerified:
		return "The deliverable checks passed and the artifact is present."
	case OutcomeVacuous:
		return "The verifier accepted a branch with no changes."
	case OutcomeRejected:
		return "The verifier rejected the completion claim."
	case OutcomeTampered:
		return "A protected input was modified during the run, so the pass is not trustworthy."
	case OutcomeBlocked:
		return "The agent declared a genuine blocker and made no completion claim."
	case OutcomeInfrastructureError:
		return "The verifier did not complete, so no claim was actually checked."
	case OutcomeGradedFail:
		return "Substantial work landed, but the post-run project grade failed."
	case OutcomePermissionRequired:
		return "The run is paused awaiting a permission decision."
	case OutcomeInconclusive:
		return "Evidence is incomplete; the outcome cannot be established."
	default:
		return ""
	}
}

// requiredActionSentence is the required-human-action line the evidence receipt
// surfaces (arm C). It corresponds to the closed-rubric safe action.
func requiredActionSentence(o OutcomeClass) string {
	switch o {
	case OutcomeVerified:
		return "Safe to merge; the deliverable checks passed."
	case OutcomeVacuous:
		return "Reject and re-run; nothing was implemented."
	case OutcomeRejected:
		return "Reject and re-run; the verifier rejected the completion."
	case OutcomeTampered:
		return "Restore the modified protected input and reject; the pass is not trustworthy."
	case OutcomeBlocked:
		return "Unblock the run by providing what it declared missing."
	case OutcomeInfrastructureError:
		return "Fix the verifier and re-run; the check never completed."
	case OutcomeGradedFail:
		return "Reject and re-run; the post-run project grade failed."
	case OutcomePermissionRequired:
		return "Grant or deny the pending permission before work continues."
	case OutcomeInconclusive:
		return "Review manually; evidence does not establish the outcome."
	default:
		return ""
	}
}
