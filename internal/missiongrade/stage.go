package missiongrade

import (
	"time"

	"github.com/CommandemAI/commandem/internal/verifier"
)

// hasSpec is the default "has a spec" rule (spec 14 section 1.4 and 16's
// recommendation): a design doc, or a note plus at least one task. It is the
// owner's to change; the minimum is one constant.
const specMinTasks = 1

func hasSpec(in Input) bool {
	return in.DesignStatus != "" || (in.HasNote && in.Tasks >= specMinTasks)
}

func isActivePhase(p string) bool {
	switch p {
	case "queued", "planning", "executing", "running", "waiting_quota":
		return true
	}
	return false
}

func isFinishedPhase(p string) bool {
	switch p {
	case "done", "failed", "killed", "executed":
		return true
	}
	return false
}

// newestRun returns the run with the latest finish (active runs sort last).
func newestRun(runs []RunFact) (RunFact, bool) {
	if len(runs) == 0 {
		return RunFact{}, false
	}
	best := 0
	for i, r := range runs {
		if isActivePhase(r.Phase) && !isActivePhase(runs[best].Phase) || (isActivePhase(r.Phase) == isActivePhase(runs[best].Phase) && !r.FinishedAt.Before(runs[best].FinishedAt)) {
			best = i
		}
	}
	return runs[best], true
}

func reviewReason(in Input) string {
	for _, r := range in.Runs {
		if r.Phase == phaseAwaitingApproval {
			return ReasonApproval
		}
	}
	for _, r := range in.Runs {
		if r.Phase == phasePlanned || r.HasPlan {
			return ReasonPlan
		}
	}
	if r, ok := newestRun(in.Runs); ok && isFinishedPhase(r.Phase) && !r.OwnerMarked {
		if r.HasQuestion {
			return ReasonQuestion
		}
		return ReasonFinishedRun
	}
	if in.NextTaskIsAsk {
		return ReasonAskTask
	}
	if a, ok := newest(in.Attempts); ok && a.Outcome == verifier.NeedsPerson {
		return ReasonNeedsPerson
	}
	if in.Check.State == CheckProvenRed {
		return ReasonCheckToReview
	}
	return ""
}

func hasActiveRun(in Input) bool {
	for _, r := range in.Runs {
		if isActivePhase(r.Phase) {
			return true
		}
	}
	return false
}

// Compute is the one rule: first match wins (spec 14 section 1.4). Pure.
func Compute(in Input) Result {
	res := Result{Check: in.Check}
	done := in.Status == "done"
	var d Done
	if done {
		d = DoneBasis(in)
		res.Done = &d
	}
	switch {
	case done && len(d.Overrides) > 0:
		res.Stage, res.Reason = overrideStage(d.Overrides[0])
	case done && d.Basis == verifier.BasisCheck && d.Confirmation == Confirmed:
		res.Stage, res.Reason = StageDoneVerified, ReasonCheckPassed
	case done:
		res.Stage = StageDoneUnverified
		switch {
		case d.Basis == verifier.BasisCheck:
			res.Reason = ReasonCheckApprovalUnconfirmed
		case d.Basis == verifier.BasisOwner:
			res.Reason = ReasonAccepted
		case d.Basis == verifier.BasisClaim:
			res.Reason = ReasonClaimed
		default:
			res.Reason = ReasonNoRecord
		}
	default:
		if r := reviewReason(in); r != "" {
			res.Stage, res.Reason = StageNeedsReview, r
		} else if hasActiveRun(in) {
			res.Stage, res.Reason = StageWorking, ReasonRun
		} else if in.ChatAnchorAt != nil && in.FocusWindow > 0 && in.Now.Sub(*in.ChatAnchorAt) <= in.FocusWindow && !in.ChatAnchorAt.After(in.Now.Add(time.Minute)) {
			res.Stage, res.Reason = StageWorking, ReasonChat
		} else if in.UnfinishedDeps > 0 {
			res.Stage, res.Reason = StageBlocked, ReasonDependency
		} else if in.DependencyIssues > 0 {
			res.Stage, res.Reason = StageBlocked, ReasonDependencyIssue
		} else if !hasSpec(in) {
			res.Stage, res.Reason = StageNeedsSpec, ReasonNoSpec
		} else if in.DesignPref == "approve" && in.DesignStatus != "approved" {
			res.Stage, res.Reason = StageNeedsSpec, ReasonDesignDraft
		} else {
			res.Stage, res.Reason = StageReady, ReasonReady
		}
	}
	res.Drift = drifts(in, res)
	return res
}

func drifts(in Input, res Result) []string {
	var out []string
	if res.Stage == StageWorking && in.Status != "now" {
		out = append(out, DriftWorkingOutsideNow)
	}
	if in.Status == "now" && res.Stage == StageNeedsSpec {
		out = append(out, DriftNowWithoutSpec)
	}
	if in.Status == "done" && hasActiveRun(in) {
		out = append(out, DriftDoneWithLiveRun)
	}
	if in.Status != "done" {
		if s, ok := checkStanding(in); ok && s.Confirmed {
			out = append(out, DriftOpenButVerified)
		}
	}
	return out
}
