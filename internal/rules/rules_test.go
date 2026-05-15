package rules

import (
	"testing"

	"github.com/example-org/private-repo/internal/project"
)

func boolp(b bool) *bool { return &b }
func intp(i int) *int    { return &i }

func TestAttentionBucket(t *testing.T) {
	tests := []struct {
		name string
		p    project.Project
		want string
	}{
		{"error always wins", project.Project{Error: "boom"}, "attention"},
		{"gh review requested elevates a quiet project",
			project.Project{IsPeriodic: true, CheckOK: boolp(true),
				GH: &project.GHStatus{AwaitingMyReview: 1}}, "attention"},
		{"periodic failing", project.Project{IsPeriodic: true, CheckOK: boolp(false)}, "attention"},
		{"periodic passing", project.Project{IsPeriodic: true, CheckOK: boolp(true)}, "quiet"},
		{"periodic no check yet", project.Project{IsPeriodic: true}, "quiet"},
		{"long-running active", project.Project{RunningPID: intp(123)}, "active"},
		{"long-running finished", project.Project{LastCompletion: "run.log"}, "attention"},
		{"long-running idle", project.Project{}, "quiet"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := Bucket(tc.p); got != tc.want {
				t.Errorf("Bucket() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestAttentionBucket_StaleIsNotFailing(t *testing.T) {
	// Regression for the phase-11e bug: a periodic project with a
	// passing last-known check must be quiet even though the daemon
	// hasn't run recently. Staleness must not synthesize Error or
	// flip CheckOK.
	p := project.Project{IsPeriodic: true, CheckOK: boolp(true),
		CheckResults: []project.CheckResult{{Name: "build", OK: true}}}
	if got := Bucket(p); got != "quiet" {
		t.Fatalf("stale-but-passing project bucketed %q, want quiet", got)
	}
}

func TestGitTag(t *testing.T) {
	tests := []struct {
		name string
		p    project.Project
		want string
	}{
		{"nil git", project.Project{}, ""},
		{"clean", project.Project{Git: &project.GitStatus{Branch: "main"}}, ""},
		{"dirty", project.Project{Git: &project.GitStatus{Branch: "main", Dirty: true}},
			"  [main dirty]"},
		{"ahead+behind", project.Project{Git: &project.GitStatus{
			Branch: "main", Ahead: 2, Behind: 1}}, "  [main +2 -1]"},
		{"ahead+dirty", project.Project{Git: &project.GitStatus{
			Branch: "feat", Ahead: 3, Dirty: true}}, "  [feat +3 dirty]"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := GitTag(tc.p); got != tc.want {
				t.Errorf("GitTag() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestGhTag(t *testing.T) {
	tests := []struct {
		name string
		p    project.Project
		want string
	}{
		{"nil gh", project.Project{}, ""},
		{"all zero", project.Project{GH: &project.GHStatus{}}, ""},
		{"review only", project.Project{GH: &project.GHStatus{AwaitingMyReview: 2}},
			"  [PR: 2 review]"},
		{"review+mine", project.Project{GH: &project.GHStatus{
			AwaitingMyReview: 1, MyOpenPRs: 3}}, "  [PR: 1 review, 3 mine]"},
		{"open only (no mine/review)", project.Project{GH: &project.GHStatus{OpenPRs: 5}},
			"  [PR: 5 open]"},
		{"open suppressed when mine present", project.Project{GH: &project.GHStatus{
			MyOpenPRs: 1, OpenPRs: 4}}, "  [PR: 1 mine]"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := GhTag(tc.p); got != tc.want {
				t.Errorf("GhTag() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestAgentTag(t *testing.T) {
	tests := []struct {
		name string
		p    project.Project
		want string
	}{
		{"nil agent", project.Project{}, ""},
		{"empty phase", project.Project{Agent: &project.AgentStatus{}}, ""},
		{"planned", project.Project{Agent: &project.AgentStatus{Phase: "planned"}},
			"  <agent: plan awaiting approval>"},
		{"executed", project.Project{Agent: &project.AgentStatus{Phase: "executed"}},
			"  <agent: executed>"},
		{"failed", project.Project{Agent: &project.AgentStatus{Phase: "failed"}},
			"  <agent: failed>"},
		{"unknown phase", project.Project{Agent: &project.AgentStatus{Phase: "weird"}}, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := AgentTag(tc.p); got != tc.want {
				t.Errorf("AgentTag() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestAttentionBucket_PlannedAgentElevates(t *testing.T) {
	// A quiet, passing periodic project with a planned agent task must
	// still surface — the plan is waiting on the user's approve.
	p := project.Project{
		Name: "Foo", IsPeriodic: true, CheckOK: boolp(true),
		Agent: &project.AgentStatus{Phase: "planned", Task: "x"},
	}
	if got := Bucket(p); got != "attention" {
		t.Fatalf("planned-agent project bucketed %q, want attention", got)
	}
	// Executed agent is a quiet post-state, must NOT force attention.
	p.Agent.Phase = "executed"
	if got := Bucket(p); got != "quiet" {
		t.Errorf("executed-agent passing project = %q, want quiet", got)
	}
}

func TestAttentionHash_StableAndSensitive(t *testing.T) {
	base := project.Project{
		IsPeriodic:   true,
		CheckResults: []project.CheckResult{{Name: "build", OK: true}},
	}
	h1 := Hash(base)
	if h1 != Hash(base) {
		t.Fatal("attentionHash not stable for identical input")
	}

	changed := base
	changed.CheckResults = []project.CheckResult{{Name: "build", OK: false}}
	if Hash(changed) == h1 {
		t.Error("attentionHash unchanged when a check flipped to failing")
	}

	withReview := base
	withReview.GH = &project.GHStatus{AwaitingMyReview: 1}
	if Hash(withReview) == h1 {
		t.Error("attentionHash unchanged when gh review-request appeared")
	}
}

func TestAttentionHash_AgentSensitive(t *testing.T) {
	base := project.Project{IsPeriodic: true,
		CheckResults: []project.CheckResult{{Name: "b", OK: true}}}
	h0 := Hash(base)
	withPlan := base
	withPlan.Agent = &project.AgentStatus{Phase: "planned", Task: "do x"}
	if Hash(withPlan) == h0 {
		t.Error("hash unchanged when an agent plan appeared (ack would not re-surface)")
	}
	executed := withPlan
	executed.Agent = &project.AgentStatus{Phase: "executed", Task: "do x"}
	if Hash(executed) == Hash(withPlan) {
		t.Error("hash unchanged across planned->executed phase transition")
	}
}
