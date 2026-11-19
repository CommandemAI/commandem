package rules

import (
	"testing"

	"github.com/CommandemAI/commandem/internal/project"
)

// Urgency must rank by the same priority Suggest walks: a blocked-on-approval
// chat outranks a stalled session outranks a failed check outranks a finished
// run. This pins the invariant the ranked attention view depends on.
func TestUrgencyOrdering(t *testing.T) {
	checkFailed := false
	approvals := project.Project{Name: "a", PendingApprovals: 2}
	failing := project.Project{Name: "b", IsPeriodic: true, CheckOK: &checkFailed,
		CheckResults: []project.CheckResult{{Name: "test", OK: false}}}
	finished := project.Project{Name: "c", LastCompletion: "run.log"}
	pr := project.Project{Name: "d", GH: &project.GHStatus{AwaitingMyReview: 1}}

	if !(Urgency(approvals) > Urgency(pr)) {
		t.Errorf("approvals (%d) must outrank a PR review (%d)", Urgency(approvals), Urgency(pr))
	}
	if !(Urgency(pr) > Urgency(failing)) {
		t.Errorf("PR review (%d) must outrank a failing check (%d)", Urgency(pr), Urgency(failing))
	}
	if !(Urgency(failing) > Urgency(finished)) {
		t.Errorf("failing check (%d) must outrank a finished run (%d)", Urgency(failing), Urgency(finished))
	}
	// A healthy project (not in attention) scores the floor, below any real signal.
	healthy := project.Project{Name: "e", IsPeriodic: true}
	if Urgency(healthy) >= Urgency(finished) {
		t.Errorf("a healthy project (%d) must not outrank a real attention item (%d)", Urgency(healthy), Urgency(finished))
	}
}
