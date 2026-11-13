package missiongrade

import "github.com/CommandemAI/commandem/internal/verifier"

// The All* lists are the wire vocabulary (contract/vocab.json blocks
// mission_stages, stage_reasons, stage_drifts, done_bases, done_confirmations,
// done_overrides, check_states, plan_primary_actions, verification_outcomes).
// Order is the order of the fixture.

func AllStages() []Stage {
	return []Stage{StageNeedsSpec, StageReady, StageBlocked, StageWorking, StageNeedsReview, StageDoneVerified, StageDoneUnverified}
}

func AllReasons() []string {
	return []string{ReasonCheckPassed, ReasonAccepted, ReasonCheckApprovalUnconfirmed, ReasonClaimed, ReasonNoRecord,
		ReasonCouldNotCheck, ReasonApproval, ReasonPlan, ReasonFinishedRun, ReasonQuestion, ReasonAskTask,
		ReasonNeedsPerson, ReasonCheckToReview, ReasonRun, ReasonChat, ReasonDependency, ReasonDependencyIssue,
		ReasonNoSpec, ReasonDesignDraft, ReasonReady}
}

func AllDrifts() []string {
	return []string{DriftWorkingOutsideNow, DriftNowWithoutSpec, DriftDoneWithLiveRun, DriftOpenButVerified}
}

func AllBases() []string {
	return []string{string(verifier.BasisCheck), string(verifier.BasisOwner), string(verifier.BasisJudges),
		string(verifier.BasisClaim), string(verifier.BasisUnknown)}
}

func AllConfirmations() []string { return []string{Confirmed, NotConfirmed, NotApplicable} }

func AllOverrides() []string {
	return []string{OverrideCheckTampered, OverrideCheckFailedAfterDone, OverrideCheckNotDiscriminating,
		OverrideCouldNotCheck, OverrideJudgesFoundIssues, OverrideFlakyCheck}
}

func AllCheckStates() []string {
	return []string{string(CheckNone), string(CheckDefaultOnly), string(CheckDraft), string(CheckProvenRed),
		string(CheckAccepted), string(CheckAcceptedUnconfirmed), string(CheckEditedSinceAccept), string(CheckPreflightOld)}
}

func AllPrimaryActions() []string { return append([]string(nil), primaryActions...) }

// AllVerificationOutcomes is the verifier's eight outcomes in precedence order.
func AllVerificationOutcomes() []string {
	var out []string
	for _, o := range verifier.AllOutcomes() {
		out = append(out, string(o))
	}
	return out
}
