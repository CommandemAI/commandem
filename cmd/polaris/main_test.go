package main

import (
	"testing"
	"time"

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
			if got := attentionBucket(tc.p); got != tc.want {
				t.Errorf("attentionBucket() = %q, want %q", got, tc.want)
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
	if got := attentionBucket(p); got != "quiet" {
		t.Fatalf("stale-but-passing project bucketed %q, want quiet", got)
	}
}

func TestProjectStateSummary(t *testing.T) {
	tests := []struct {
		name string
		p    project.Project
		want string
	}{
		{"no check yet", project.Project{IsPeriodic: true}, "(no check yet)"},
		{"periodic ok", project.Project{IsPeriodic: true, CheckOK: boolp(true),
			CheckResults: []project.CheckResult{{Name: "a"}, {Name: "b"}}}, "OK (2 checks)"},
		{"periodic failing", project.Project{IsPeriodic: true, CheckOK: boolp(false),
			CheckResults: []project.CheckResult{{Name: "a", OK: true}, {Name: "b", OK: false}}},
			"FAILING 1/2: b"},
		{"error", project.Project{Error: "kaboom"}, "ERROR: kaboom"},
		{"running", project.Project{RunningPID: intp(42)}, "running pid=42"},
		{"finished", project.Project{LastCompletion: "run.log"}, "finished: run.log"},
		{"idle", project.Project{}, "idle"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := projectStateSummary(tc.p); got != tc.want {
				t.Errorf("projectStateSummary() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestProjectStateSummary_RunningWithProgress(t *testing.T) {
	p := project.Project{
		RunningPID:     intp(7),
		ProgressDone:   intp(40),
		ProgressTotal:  intp(140),
		RunningElapsed: "01:23:45",
	}
	got := projectStateSummary(p)
	want := "running pid=7  40/140  elapsed=01:23:45"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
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
			if got := gitTag(tc.p); got != tc.want {
				t.Errorf("gitTag() = %q, want %q", got, tc.want)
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
			if got := ghTag(tc.p); got != tc.want {
				t.Errorf("ghTag() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestShellQuote(t *testing.T) {
	tests := []struct{ in, want string }{
		{"/simple/path", "'/simple/path'"},
		{"/has space/dir", "'/has space/dir'"},
		{"/it's/here", `'/it'\''s/here'`},
	}
	for _, tc := range tests {
		if got := shellQuote(tc.in); got != tc.want {
			t.Errorf("shellQuote(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestEscapeForAppleScript(t *testing.T) {
	tests := []struct{ in, want string }{
		{"plain", "plain"},
		{`a "quoted" b`, `a \"quoted\" b`},
		{`back\slash`, `back\\slash`},
		{`both \ and "`, `both \\ and \"`},
	}
	for _, tc := range tests {
		if got := escapeForAppleScript(tc.in); got != tc.want {
			t.Errorf("escapeForAppleScript(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestMatchProject(t *testing.T) {
	projects := []project.Project{
		{Name: "Polaris"},
		{Name: "polaris-docs"},
		{Name: "Claimer"},
		{Name: "Berkeley Bot"},
	}
	tests := []struct {
		name, pattern string
		wantName      string // "" means expect nil
	}{
		{"exact case-sensitive", "Polaris", "Polaris"},
		{"unique prefix ci", "clai", "Claimer"},
		{"unique substring ci", "erkeley", "Berkeley Bot"},
		{"no match", "zzz", ""},
		{"ambiguous prefix returns nil", "pol", ""}, // Polaris + polaris-docs
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := matchProject(tc.pattern, projects)
			if tc.wantName == "" {
				if got != nil {
					t.Errorf("matchProject(%q) = %v, want nil", tc.pattern, got.Name)
				}
				return
			}
			if got == nil || got.Name != tc.wantName {
				t.Errorf("matchProject(%q) = %v, want %q", tc.pattern, got, tc.wantName)
			}
		})
	}
}

func TestAttentionHash_StableAndSensitive(t *testing.T) {
	base := project.Project{
		IsPeriodic:   true,
		CheckResults: []project.CheckResult{{Name: "build", OK: true}},
	}
	h1 := attentionHash(base)
	if h1 != attentionHash(base) {
		t.Fatal("attentionHash not stable for identical input")
	}

	changed := base
	changed.CheckResults = []project.CheckResult{{Name: "build", OK: false}}
	if attentionHash(changed) == h1 {
		t.Error("attentionHash unchanged when a check flipped to failing")
	}

	withReview := base
	withReview.GH = &project.GHStatus{AwaitingMyReview: 1}
	if attentionHash(withReview) == h1 {
		t.Error("attentionHash unchanged when gh review-request appeared")
	}
}

func TestIsMuted(t *testing.T) {
	now := time.Now()
	p := project.Project{
		Name:         "Foo",
		IsPeriodic:   true,
		CheckResults: []project.CheckResult{{Name: "build", OK: true}},
	}
	hash := attentionHash(p)

	t.Run("snoozed until future", func(t *testing.T) {
		s := &State{Snoozed: map[string]SnoozeEntry{
			"Foo": {Until: now.Add(time.Hour)}}}
		muted, reason := isMuted(p, s, now)
		if !muted || reason != "snoozed" {
			t.Errorf("got (%v,%q), want (true,snoozed)", muted, reason)
		}
	})

	t.Run("snooze expired", func(t *testing.T) {
		s := &State{Snoozed: map[string]SnoozeEntry{
			"Foo": {Until: now.Add(-time.Hour)}}}
		if muted, _ := isMuted(p, s, now); muted {
			t.Error("expired snooze should not mute")
		}
	})

	t.Run("ack hash matches", func(t *testing.T) {
		s := &State{Acked: map[string]AckEntry{
			"Foo": {TS: now, Hash: hash}}}
		muted, reason := isMuted(p, s, now)
		if !muted || reason != "acked" {
			t.Errorf("got (%v,%q), want (true,acked)", muted, reason)
		}
	})

	t.Run("ack hash stale (state changed)", func(t *testing.T) {
		s := &State{Acked: map[string]AckEntry{
			"Foo": {TS: now, Hash: "deadbeef"}}}
		if muted, _ := isMuted(p, s, now); muted {
			t.Error("ack with mismatched hash should not mute")
		}
	})
}

func TestLogSlug(t *testing.T) {
	tests := []struct{ in, want string }{
		{"RunSmoke", "runsmoke"},
		{"Berkeley Bot", "berkeley-bot"},
		{"a/b.c", "a-b-c"},
		{"Stellar Research", "stellar-research"},
	}
	for _, tc := range tests {
		if got := logSlug(tc.in); got != tc.want {
			t.Errorf("logSlug(%q) = %q, want %q", tc.in, got, tc.want)
		}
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
			if got := agentTag(tc.p); got != tc.want {
				t.Errorf("agentTag() = %q, want %q", got, tc.want)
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
	if got := attentionBucket(p); got != "attention" {
		t.Fatalf("planned-agent project bucketed %q, want attention", got)
	}
	// Executed agent is a quiet post-state, must NOT force attention.
	p.Agent.Phase = "executed"
	if got := attentionBucket(p); got != "quiet" {
		t.Errorf("executed-agent passing project = %q, want quiet", got)
	}
}

func TestAttentionHash_AgentSensitive(t *testing.T) {
	base := project.Project{IsPeriodic: true,
		CheckResults: []project.CheckResult{{Name: "b", OK: true}}}
	h0 := attentionHash(base)
	withPlan := base
	withPlan.Agent = &project.AgentStatus{Phase: "planned", Task: "do x"}
	if attentionHash(withPlan) == h0 {
		t.Error("hash unchanged when an agent plan appeared (ack would not re-surface)")
	}
	executed := withPlan
	executed.Agent = &project.AgentStatus{Phase: "executed", Task: "do x"}
	if attentionHash(executed) == attentionHash(withPlan) {
		t.Error("hash unchanged across planned->executed phase transition")
	}
}
