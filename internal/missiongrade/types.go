package missiongrade

import (
	"time"

	"github.com/CommandemAI/commandem/internal/verifier"
)

// Stage is where a Mission is in its life (closed vocabulary, seven values).
type Stage string

const (
	StageNeedsSpec      Stage = "needs_spec"
	StageReady          Stage = "ready"
	StageBlocked        Stage = "blocked"
	StageWorking        Stage = "working"
	StageNeedsReview    Stage = "needs_review"
	StageDoneVerified   Stage = "done_verified"
	StageDoneUnverified Stage = "done_unverified"
)

// Stage reasons (closed).
const (
	ReasonCheckPassed              = "check_passed"
	ReasonAccepted                 = "accepted"
	ReasonCheckApprovalUnconfirmed = "check_approval_unconfirmed"
	ReasonClaimed                  = "claimed"
	ReasonNoRecord                 = "no_record"
	ReasonCouldNotCheck            = "could_not_check"
	ReasonApproval                 = "approval"
	ReasonPlan                     = "plan"
	ReasonFinishedRun              = "finished_run"
	ReasonQuestion                 = "question"
	ReasonAskTask                  = "ask_task"
	ReasonNeedsPerson              = "needs_person"
	ReasonCheckToReview            = "check_to_review"
	ReasonRun                      = "run"
	ReasonChat                     = "chat"
	ReasonDependency               = "dependency"
	ReasonDependencyIssue          = "dependency_issue"
	ReasonNoSpec                   = "no_spec"
	ReasonDesignDraft              = "design_draft"
	ReasonReady                    = "ready"
)

// Overrides replace the headline of a Done (spec 14 section 1.3).
const (
	OverrideCheckTampered          = "check_tampered"
	OverrideCheckFailedAfterDone   = "check_failed_after_done"
	OverrideCheckNotDiscriminating = "check_not_discriminating"
	OverrideCouldNotCheck          = "could_not_check"
	OverrideJudgesFoundIssues      = "judges_found_issues" // reserved, never produced
	OverrideFlakyCheck             = "flaky_check"         // reserved, never produced
)

// Drift names a disagreement that is shown, never corrected.
const (
	DriftWorkingOutsideNow = "working_outside_now"
	DriftNowWithoutSpec    = "now_without_spec"
	DriftDoneWithLiveRun   = "done_with_live_run"
	DriftOpenButVerified   = "open_but_verified"
)

// Confirmation says whether the grade behind a Done is confirmed.
const (
	Confirmed     = "confirmed"
	NotConfirmed  = "not_confirmed"
	NotApplicable = "not_applicable"
)

// CheckState rides beside the stage on every card.
type CheckState string

const (
	CheckNone                CheckState = "none"
	CheckDefaultOnly         CheckState = "default_only"
	CheckDraft               CheckState = "draft"
	CheckProvenRed           CheckState = "proven_red"
	CheckAccepted            CheckState = "accepted"
	CheckAcceptedUnconfirmed CheckState = "accepted_unconfirmed"
	CheckEditedSinceAccept   CheckState = "edited_since_accept"
	CheckPreflightOld        CheckState = "preflight_old"
)

// Primary actions (closed list; Go decides, Swift renders). Not computed in
// this slice: Result.PrimaryAction stays empty until the wire slice.
var primaryActions = []string{"write_spec", "draft_check", "review_check", "hand_to_agent", "open_in_bridge",
	"review", "recheck", "accept", "open_blocker", "reopen"}

// Run phases the rule reads. They are the wire strings of agent phases
// (contract/vocab.json agent_phases); kept local so this package imports only
// the verifier.
const (
	phaseAwaitingApproval = "awaiting-approval"
	phasePlanned          = "planned"
)

// Attempt is one verifier Record, already resolved by the caller.
type Attempt struct {
	ID, RunID, Origin, CheckID, CheckRevision, WorkCommit string
	At                                                    time.Time
	Outcome                                               verifier.Outcome
	Binding                                               verifier.Binding
	// OnTrunk: the work commit is an ancestor of trunk (the caller ran git).
	OnTrunk bool
	// Accepted: a standing acceptance for this exact revision existed before
	// the run.
	Accepted bool
	// AcceptanceConfirmed: that acceptance carries a proof that verifies
	// (always false until owner proof, spec 15, lands).
	AcceptanceConfirmed bool
}

// Acceptance is an owner acceptance of a Mission as done.
type Acceptance struct {
	At                        time.Time
	Commit                    string
	OnTrunk, Confirmed        bool
	ProofMethod, Reason, Over string
}

// DoneChange says who set the Mission to done; nil on Input means no record.
type DoneChange struct {
	At                 time.Time
	ActorKind, ActorID string
}

// RunFact is one run linked to the Mission.
type RunFact struct {
	ID, Phase, Kind string
	// Agent names the engine or agent that ran it; used only for the
	// "claimed by" label (spec 14 names no field for this: added here).
	Agent       string
	FinishedAt  time.Time
	OwnerMarked bool
	HasQuestion bool
	HasPlan     bool
}

// CheckFacts describes the Mission's own check.
type CheckFacts struct {
	State             CheckState
	ID, Revision      string
	AcceptedAt        *time.Time
	AcceptedConfirmed bool
	ProvenRedAt       *time.Time
	ProtectedPaths    int
}

// Input is everything Compute reads. No field is a store or a clock.
type Input struct {
	Status, DesignStatus, DesignPref string
	HasNote                          bool
	Tasks                            int
	NextTaskIsAsk                    bool
	UnfinishedDeps, DependencyIssues int
	Runs                             []RunFact
	ChatAnchorAt                     *time.Time
	Check                            CheckFacts
	Attempts                         []Attempt
	Acceptances                      []Acceptance
	DoneChange                       *DoneChange
	Now                              time.Time
	FocusWindow                      time.Duration
}

// Standing is one basis that holds for a Done.
type Standing struct {
	Basis     verifier.Basis
	Confirmed bool
	At        time.Time
	Ref       string
}

// Done is what stands behind a Mission marked done.
type Done struct {
	Basis        verifier.Basis
	Confirmation string
	Label        string
	ClaimedBy    string
	Standing     []Standing
	Overrides    []string
	Notes        []string
}

// Result is the outcome of Compute.
type Result struct {
	Stage  Stage
	Reason string
	Drift  []string
	// Done is nil unless the Mission status is done.
	Done  *Done
	Check CheckFacts
	// PrimaryAction is reserved for the wire slice; always empty today.
	PrimaryAction string
}
