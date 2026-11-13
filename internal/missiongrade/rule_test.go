package missiongrade

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/verifier"
)

var t0 = time.Date(2026, 11, 12, 12, 0, 0, 0, time.UTC)

func at(min int) time.Time { return t0.Add(time.Duration(min) * time.Minute) }

func specced(in Input) Input { in.HasNote, in.Tasks = true, 1; return in }

func verifiedAttempt(confirmed bool) Attempt {
	return Attempt{ID: "a1", At: at(10), Outcome: verifier.Verified, Binding: verifier.BindingMissionRef, OnTrunk: true, Accepted: true, AcceptanceConfirmed: confirmed}
}

func TestStagePrecedence(t *testing.T) {
	ptr := func(m int) *time.Time { x := at(m); return &x }
	rows := []struct {
		name   string
		in     Input
		stage  Stage
		reason string
	}{
		{"1 override beats verified", Input{Status: "done", Attempts: []Attempt{verifiedAttempt(true), {ID: "a2", At: at(20), Outcome: verifier.Tampered, OnTrunk: true}}}, StageNeedsReview, OverrideCheckTampered},
		{"1 failed after done", Input{Status: "done", Attempts: []Attempt{{ID: "a", At: at(5), Outcome: verifier.Failed, OnTrunk: true}}}, StageNeedsReview, OverrideCheckFailedAfterDone},
		{"1 not discriminating", Input{Status: "done", Attempts: []Attempt{{ID: "a", At: at(5), Outcome: verifier.NotDiscriminating}}}, StageNeedsReview, OverrideCheckNotDiscriminating},
		{"1 could not check is unverified not review", Input{Status: "done", Attempts: []Attempt{{ID: "a", At: at(5), Outcome: verifier.CouldNotRun}}}, StageDoneUnverified, ReasonCouldNotCheck},
		{"2 verified and confirmed", Input{Status: "done", Attempts: []Attempt{verifiedAttempt(true)}}, StageDoneVerified, ReasonCheckPassed},
		{"3 verified unconfirmed loses to unverified", Input{Status: "done", Attempts: []Attempt{verifiedAttempt(false)}}, StageDoneUnverified, ReasonCheckApprovalUnconfirmed},
		{"3 owner accepted", Input{Status: "done", Acceptances: []Acceptance{{At: at(30), Commit: "c", OnTrunk: true, Confirmed: true}}}, StageDoneUnverified, ReasonAccepted},
		{"3 claimed", Input{Status: "done", DoneChange: &DoneChange{At: at(1), ActorKind: "agent", ActorID: "codex"}}, StageDoneUnverified, ReasonClaimed},
		{"3 no record", Input{Status: "done"}, StageDoneUnverified, ReasonNoRecord},
		{"4 approval beats run", specced(Input{Status: "now", Runs: []RunFact{{Phase: "awaiting-approval"}, {Phase: "executing"}}}), StageNeedsReview, ReasonApproval},
		{"4 plan", specced(Input{Status: "now", Runs: []RunFact{{Phase: "planned"}}}), StageNeedsReview, ReasonPlan},
		{"4 finished run unseen beats working chat", specced(Input{Status: "now", Runs: []RunFact{{Phase: "done", FinishedAt: at(1)}}, ChatAnchorAt: ptr(100), Now: at(101), FocusWindow: time.Hour}), StageNeedsReview, ReasonFinishedRun},
		{"4 finished run seen is not review", specced(Input{Status: "now", Runs: []RunFact{{Phase: "done", FinishedAt: at(1), OwnerMarked: true}}}), StageReady, ReasonReady},
		{"4 question", specced(Input{Status: "now", Runs: []RunFact{{Phase: "failed", HasQuestion: true}}}), StageNeedsReview, ReasonQuestion},
		{"4 ask task", specced(Input{Status: "next", NextTaskIsAsk: true}), StageNeedsReview, ReasonAskTask},
		{"4 needs person", specced(Input{Status: "now", Attempts: []Attempt{{At: at(1), Outcome: verifier.NeedsPerson}}}), StageNeedsReview, ReasonNeedsPerson},
		{"4 check proven red waits", specced(Input{Status: "next", Check: CheckFacts{State: CheckProvenRed}}), StageNeedsReview, ReasonCheckToReview},
		{"5 run beats blocked", specced(Input{Status: "now", UnfinishedDeps: 1, Runs: []RunFact{{Phase: "executing"}}}), StageWorking, ReasonRun},
		{"5 chat inside window", specced(Input{Status: "now", ChatAnchorAt: ptr(0), Now: at(10), FocusWindow: 30 * time.Minute}), StageWorking, ReasonChat},
		{"5 chat outside window", specced(Input{Status: "now", ChatAnchorAt: ptr(0), Now: at(100), FocusWindow: 30 * time.Minute}), StageReady, ReasonReady},
		{"6 blocked beats needs spec", Input{Status: "next", UnfinishedDeps: 1}, StageBlocked, ReasonDependency},
		{"6 dependency issue", specced(Input{Status: "next", DependencyIssues: 1}), StageBlocked, ReasonDependencyIssue},
		{"7 needs spec", Input{Status: "next"}, StageNeedsSpec, ReasonNoSpec},
		{"7 note without task", Input{Status: "next", HasNote: true}, StageNeedsSpec, ReasonNoSpec},
		{"7 design doc is a spec", Input{Status: "next", DesignStatus: "draft"}, StageReady, ReasonReady},
		{"7 design must be approved", Input{Status: "next", DesignStatus: "draft", DesignPref: "approve"}, StageNeedsSpec, ReasonDesignDraft},
		{"7 approved design", Input{Status: "next", DesignStatus: "approved", DesignPref: "approve"}, StageReady, ReasonReady},
		{"8 ready", specced(Input{Status: "next"}), StageReady, ReasonReady},
	}
	for _, r := range rows {
		got := Compute(r.in)
		if got.Stage != r.stage || got.Reason != r.reason {
			t.Errorf("%s: got %s/%s, want %s/%s", r.name, got.Stage, got.Reason, r.stage, r.reason)
		}
	}
}

func TestBlockedStaysItsOwnStage(t *testing.T) {
	if r := Compute(specced(Input{Status: "next", UnfinishedDeps: 2})); r.Stage != StageBlocked {
		t.Fatalf("blocked folded into %s", r.Stage)
	}
}

func TestPassedUnapprovedNeverGrades(t *testing.T) {
	in := Input{Status: "done", Attempts: []Attempt{{ID: "a", At: at(5), Outcome: verifier.PassedUnapproved, Binding: verifier.BindingMissionRef, OnTrunk: true}}}
	r := Compute(in)
	if r.Done.Basis == verifier.BasisCheck || r.Stage == StageDoneVerified || strings.Contains(r.Done.Label, "verified") {
		t.Fatalf("passed_unapproved graded: %+v", r.Done)
	}
	if r.Done.Basis != verifier.BasisUnknown {
		t.Fatalf("basis %s, want unknown", r.Done.Basis)
	}
}

func TestUnconfirmedCheckIsNotDoneVerified(t *testing.T) {
	r := Compute(Input{Status: "done", Attempts: []Attempt{verifiedAttempt(false)}})
	if r.Stage != StageDoneUnverified || r.Reason != ReasonCheckApprovalUnconfirmed ||
		r.Done.Basis != verifier.BasisCheck || r.Done.Confirmation != NotConfirmed ||
		r.Done.Label != "Done · verified by check (check approval not confirmed)" {
		t.Fatalf("%+v / %+v", r, r.Done)
	}
}

func TestUnconfirmedAcceptanceKeepsClaimAndClearsNothing(t *testing.T) {
	in := Input{Status: "done", DoneChange: &DoneChange{At: at(1), ActorKind: "agent", ActorID: "codex"},
		Acceptances: []Acceptance{{At: at(50), Commit: "c", OnTrunk: true, Confirmed: false}},
		Attempts:    []Attempt{{ID: "a", At: at(5), Outcome: verifier.Failed, OnTrunk: true}}}
	r := Compute(in)
	if r.Done.Basis != verifier.BasisClaim || r.Done.ClaimedBy != "codex" {
		t.Fatalf("basis changed: %+v", r.Done)
	}
	if len(r.Done.Overrides) != 1 || r.Stage != StageNeedsReview {
		t.Fatalf("an unconfirmed acceptance cleared the override: %+v %s", r.Done, r.Stage)
	}
	// Without the failing attempt the label carries the unconfirmed note.
	in.Attempts = nil
	if l := Compute(in).Done.Label; l != "Done · claimed by codex · accepted (not confirmed)" {
		t.Fatalf("label %q", l)
	}
}

func TestConfirmedAcceptanceClearsOverrideAndSaysSo(t *testing.T) {
	in := Input{Status: "done", Attempts: []Attempt{{ID: "a", At: at(5), Outcome: verifier.Failed, OnTrunk: true}},
		Acceptances: []Acceptance{{At: at(50), Commit: "c", OnTrunk: true, Confirmed: true, ProofMethod: "app_launch_secret"}}}
	r := Compute(in)
	if r.Done.Label != "Done · accepted by you over a failing check" || len(r.Done.Overrides) != 0 || r.Stage != StageDoneUnverified {
		t.Fatalf("%+v %s", r.Done, r.Stage)
	}
}

// An owner click is the owner: Touch ID is optional (decision 4).
func TestOwnerClickCountsAsOwner(t *testing.T) {
	for _, method := range []string{"app_launch_secret", "touchid"} {
		r := Compute(Input{Status: "done", Acceptances: []Acceptance{{At: at(5), Commit: "c", OnTrunk: true, Confirmed: true, ProofMethod: method}}})
		if r.Done.Basis != verifier.BasisOwner || r.Done.Label != "Done · accepted by you" {
			t.Fatalf("%s: %+v", method, r.Done)
		}
	}
}

func TestOwnerAcceptanceMustBeNewerAndOnTrunk(t *testing.T) {
	base := Acceptance{At: at(5), Commit: "c", OnTrunk: true, Confirmed: true}
	for name, in := range map[string]Input{
		"older than a run":     {Status: "done", Acceptances: []Acceptance{base}, Runs: []RunFact{{Phase: "done", FinishedAt: at(9)}}},
		"older than a failure": {Status: "done", Acceptances: []Acceptance{base}, Attempts: []Attempt{{At: at(9), Outcome: verifier.Failed}}},
		"commit not on trunk":  {Status: "done", Acceptances: []Acceptance{{At: at(5), Commit: "c", Confirmed: true}}},
	} {
		if r := Compute(in); r.Done.Basis == verifier.BasisOwner {
			t.Errorf("%s: graded owner: %+v", name, r.Done)
		}
	}
}

func TestGradeOrderCheckOverOwner(t *testing.T) {
	in := Input{Status: "done", Attempts: []Attempt{verifiedAttempt(true)},
		Acceptances: []Acceptance{{At: at(50), Commit: "c", OnTrunk: true, Confirmed: true}}}
	if r := Compute(in); r.Done.Basis != verifier.BasisCheck || r.Stage != StageDoneVerified || len(r.Done.Standing) != 2 {
		t.Fatalf("%+v", r.Done)
	}
}

func TestDefaultBindingNeverGrades(t *testing.T) {
	for _, b := range []verifier.Binding{verifier.BindingDefault, verifier.BindingAdHoc, ""} {
		a := verifiedAttempt(true)
		a.Binding = b
		if r := Compute(Input{Status: "done", Attempts: []Attempt{a}}); r.Done.Basis == verifier.BasisCheck {
			t.Errorf("binding %q graded", b)
		}
	}
	a := verifiedAttempt(true)
	a.OnTrunk = false
	if r := Compute(Input{Status: "done", Attempts: []Attempt{a}}); r.Done.Basis == verifier.BasisCheck {
		t.Error("an attempt off trunk graded")
	}
}

func TestJudgesNeverProduced(t *testing.T) {
	inputs := []Input{{Status: "done"}, {Status: "done", Attempts: []Attempt{verifiedAttempt(true)}},
		{Status: "done", DoneChange: &DoneChange{ActorID: "x"}}, {Status: "done", Acceptances: []Acceptance{{At: at(5), OnTrunk: true, Confirmed: true}}}}
	for _, in := range inputs {
		if r := Compute(in); r.Done.Basis == verifier.BasisJudges || strings.Contains(r.Done.Label, "judges") {
			t.Fatalf("judges produced: %+v", r.Done)
		}
		for _, o := range DoneBasis(in).Overrides {
			if o == OverrideJudgesFoundIssues || o == OverrideFlakyCheck {
				t.Fatalf("reserved override produced: %s", o)
			}
		}
	}
}

// Every label the function can return: the bare "Done · verified by check" is
// printed only for a confirmed check; any other label that says verified must
// say the approval is not confirmed.
func TestBareVerifiedOnlyWhenCheckConfirmed(t *testing.T) {
	var inputs []Input
	outcomes := verifier.AllOutcomes()
	for _, o := range outcomes {
		for _, conf := range []bool{true, false} {
			for _, acc := range []bool{true, false} {
				for _, b := range []verifier.Binding{verifier.BindingMissionRef, verifier.BindingDefault} {
					for _, trunk := range []bool{true, false} {
						inputs = append(inputs, Input{Status: "done", Attempts: []Attempt{{ID: "a", At: at(10), Outcome: o, Binding: b, OnTrunk: trunk, Accepted: acc, AcceptanceConfirmed: conf}},
							Acceptances: []Acceptance{{At: at(40), OnTrunk: true, Confirmed: acc}}})
					}
				}
			}
		}
	}
	inputs = append(inputs, Input{Status: "done"}, Input{Status: "done", DoneChange: &DoneChange{ActorID: "codex"}})
	seen := map[string]bool{}
	for _, in := range inputs {
		r := Compute(in)
		seen[r.Done.Label] = true
		bare := r.Done.Label == "Done · verified by check"
		if bare && (r.Done.Basis != verifier.BasisCheck || r.Done.Confirmation != Confirmed || r.Stage != StageDoneVerified) {
			t.Fatalf("bare verified without a confirmed check: %+v", r)
		}
		if strings.Contains(r.Done.Label, "verified") && !bare && !strings.Contains(r.Done.Label, "(check approval not confirmed)") {
			t.Fatalf("label says verified without the caveat: %q", r.Done.Label)
		}
		if r.Stage == StageDoneVerified && !bare {
			t.Fatalf("done_verified with label %q", r.Done.Label)
		}
	}
	if !seen["Done · verified by check"] || !seen["Done · verified by check (check approval not confirmed)"] {
		t.Fatal("the scan never reached the verified labels: it cannot see the thing it guards")
	}
}

func TestOverrideBeatsEveryPositiveBasis(t *testing.T) {
	positive := map[string]Input{
		"owner": {Status: "done", Acceptances: []Acceptance{{At: at(1), OnTrunk: true, Confirmed: true}}},
		"claim": {Status: "done", DoneChange: &DoneChange{ActorID: "codex"}},
		"check": {Status: "done", Attempts: []Attempt{verifiedAttempt(true)}},
	}
	for name, in := range positive {
		in.Attempts = append(in.Attempts, Attempt{ID: "late", At: at(20), Outcome: verifier.Tampered, OnTrunk: true})
		// The owner acceptance sits BEFORE the tampered attempt here, so it
		// cannot clear the override.
		r := Compute(in)
		if r.Stage != StageNeedsReview || r.Done.Label != labelTampered || len(r.Done.Overrides) != 1 {
			t.Errorf("%s: override did not win: %s %+v", name, r.Stage, r.Done)
		}
	}
}

// The frozen debrief verdict string "verified" (and the receipt reason of the
// same name) means a passed outcome gate with no baseline: weaker than this
// package's word. Nothing here may read it, and nothing short of a verifier
// Attempt resolved by the caller grades.
func TestNoGradeFromLegacyVerdict(t *testing.T) {
	files, _ := filepath.Glob("*.go")
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") || f == "doc.go" {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, banned := range []string{"internal/debrief", "check_outcome", "ReceiptVerdict", "\"verified\""} {
			if strings.Contains(string(b), banned) {
				t.Errorf("%s mentions %s: the legacy verdict must never be mapped to a grade", f, banned)
			}
		}
	}
	// Facts shaped like a Done whose only evidence is a legacy "verified" run.
	legacy := Input{Status: "done", Runs: []RunFact{{ID: "r", Phase: "done", FinishedAt: at(1)}}}
	if r := Compute(legacy); r.Done.Basis == verifier.BasisCheck || r.Stage == StageDoneVerified {
		t.Fatalf("legacy-shaped input graded: %+v", r)
	}
}

func TestNotDiscriminatingActionFollowsOwnerDecision(t *testing.T) {
	if NotDiscriminatingAction(true) != ActionRefuse || NotDiscriminatingAction(false) != ActionWarn {
		t.Fatal("unattended must refuse, watched must warn")
	}
}

func TestDriftIsShownNeverCorrected(t *testing.T) {
	r := Compute(specced(Input{Status: "next", Runs: []RunFact{{Phase: "executing"}}}))
	if r.Stage != StageWorking || len(r.Drift) != 1 || r.Drift[0] != DriftWorkingOutsideNow {
		t.Fatalf("%+v", r)
	}
	r = Compute(Input{Status: "now"})
	if r.Stage != StageNeedsSpec || r.Drift[0] != DriftNowWithoutSpec {
		t.Fatalf("%+v", r)
	}
	r = Compute(Input{Status: "done", Runs: []RunFact{{Phase: "executing"}}})
	if len(r.Drift) != 1 || r.Drift[0] != DriftDoneWithLiveRun {
		t.Fatalf("%+v", r)
	}
	r = Compute(specced(Input{Status: "now", Attempts: []Attempt{verifiedAttempt(true)}}))
	if len(r.Drift) == 0 || r.Drift[len(r.Drift)-1] != DriftOpenButVerified {
		t.Fatalf("%+v", r)
	}
}
