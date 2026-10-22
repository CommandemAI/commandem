package rules

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/project"
)

// Mission 702: the baseline left explanation and rendering branches untested.
// These independent cases pin observable policy behavior without changing the
// attention precision corpus or its regression floors.
func isolateRules(t *testing.T) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_FOCUS_WINDOW", "30m")
	t.Setenv("COMMANDEM_STALL_WINDOW", "30m")
}

func TestHardeningPolicyExplanations(t *testing.T) {
	isolateRules(t)
	failed := false
	pid := 12
	cases := []struct {
		name    string
		p       project.Project
		bucket  string
		urgency int
		suggest string
	}{
		{"quiet", project.Project{}, BucketQuiet, 10, "no action suggested"},
		{"running hides completion", project.Project{RunningPID: &pid, LastCompletion: "run.log"}, BucketActive, 10, "no action suggested"},
		{"approvals outrank error", project.Project{PendingApprovals: 2, Error: "broken"}, BucketAttention, 100, "2 tool approvals waiting for your answer. Open the chat or the Approvals inbox."},
		{"monitor outranks error", project.Project{Monitor: &project.MonitorInfo{Status: "down", ConsecutiveDown: 3}, Error: "broken"}, BucketAttention, 80, "service is down (check deployment) - `commandem monitor --history demo`"},
		{"one vulnerability", project.Project{Vuln: &project.VulnInfo{High: 1}}, BucketAttention, 78, "1 critical/high dependency vulnerability - `commandem vulns demo`"},
		{"multiple vulnerabilities", project.Project{Vuln: &project.VulnInfo{Critical: 1, High: 2}}, BucketAttention, 78, "3 critical/high dependency vulnerabilities - `commandem vulns demo`"},
		{"context review", project.Project{Agent: &project.AgentStatus{Phase: "awaiting_context_review", RunID: "run-1"}}, BucketAttention, 70, "choose task-only, reviewed Matrix context, or cancel for run run-1"},
		{"plan", project.Project{Agent: &project.AgentStatus{Phase: "planned"}}, BucketAttention, 70, "review the agent plan, then `commandem approve demo`"},
		{"killed", project.Project{Agent: &project.AgentStatus{Phase: "killed"}}, BucketAttention, 65, "agent run was killed - review the partial diff in demo"},
		{"one review", project.Project{GH: &project.GHStatus{AwaitingMyReview: 1}}, BucketAttention, 60, "review 1 PR requesting your review in demo"},
		{"multiple reviews", project.Project{GH: &project.GHStatus{AwaitingMyReview: 2}}, BucketAttention, 60, "review 2 PRs requesting your review in demo"},
		{"unnamed failed checks", project.Project{IsPeriodic: true, CheckOK: &failed}, BucketAttention, 50, "checks are failing - `commandem check demo`"},
		{"only failed check names", project.Project{IsPeriodic: true, CheckOK: &failed, CheckResults: []project.CheckResult{{Name: "lint", OK: true}, {Name: "test"}, {Name: "build"}}}, BucketAttention, 50, "investigate failing check(s): test, build - `commandem check demo`"},
		{"custom dirty threshold", project.Project{Git: &project.GitStatus{DirtyFileCount: 3}, AttentionRules: project.AttentionRules{MaxUncommittedFiles: 2}}, BucketAttention, 30, "3 uncommitted files exceeds threshold of 2"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tc.p.Name = "demo"
			if got := Bucket(tc.p); got != tc.bucket {
				t.Errorf("Bucket = %q, want %q", got, tc.bucket)
			}
			if got := Urgency(tc.p); got != tc.urgency {
				t.Errorf("Urgency = %d, want %d", got, tc.urgency)
			}
			if got := Suggest(tc.p); got != tc.suggest {
				t.Errorf("Suggest = %q, want %q", got, tc.suggest)
			}
		})
	}
}

func TestHardeningFocusBoundaries(t *testing.T) {
	isolateRules(t)
	now := time.Date(2026, 10, 8, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name string
		age  time.Duration
		want bool
	}{
		{"inside", 30*time.Minute - time.Nanosecond, true},
		{"at window", 30 * time.Minute, false},
		{"future grace", -time.Hour + time.Nanosecond, true},
		{"future boundary", -time.Hour, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := project.Project{Claude: &project.ClaudeStatus{LastActivity: now.Add(-tc.age)}}
			if got := Focus(p, now); got != tc.want {
				t.Fatalf("Focus = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestHardeningTags(t *testing.T) {
	isolateRules(t)
	for _, tc := range []struct {
		name  string
		links *project.LinksInfo
		want  string
	}{
		{"absent", nil, ""}, {"healthy", &project.LinksInfo{OK: true}, ""},
		{"errored", &project.LinksInfo{Errored: true}, ""},
		{"uncounted", &project.LinksInfo{}, "  [broken links]"},
		{"counted", &project.LinksInfo{BrokenCount: 4}, "  [4 broken links]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := LinksTag(project.Project{Links: tc.links}); got != tc.want {
				t.Errorf("LinksTag = %q, want %q", got, tc.want)
			}
		})
	}
	for _, tc := range []struct{ phase, want string }{
		{"", ""}, {"unknown", ""}, {"running", "  <agent: running ?>"},
		{"planning", "  <agent: planning ?>"}, {"executing", "  <agent: executing ?>"},
		{"waiting_quota", "  <agent: waiting_quota ?>"}, {"queued", "  <agent: queued>"},
		{"planned", "  <agent: plan awaiting approval>"}, {"awaiting-approval", "  <agent: plan awaiting approval>"},
		{"awaiting_context_review", "  <agent: quota context awaiting review>"},
		{"executed", "  <agent: executed>"}, {"done", "  <agent: executed>"},
		{"failed", "  <agent: failed>"}, {"killed", "  <agent: killed>"},
	} {
		t.Run("agent/"+tc.phase, func(t *testing.T) {
			if got := AgentTag(project.Project{Agent: &project.AgentStatus{Phase: tc.phase}}); got != tc.want {
				t.Errorf("AgentTag = %q, want %q", got, tc.want)
			}
		})
	}
	p := project.Project{VSCodeOpen: true, Claude: &project.ClaudeStatus{WaitingInput: true, SessionCount: 1}, Links: &project.LinksInfo{BrokenCount: 2}, Git: &project.GitStatus{Branch: "main", Dirty: true}, GH: &project.GHStatus{OpenPRs: 2}, Agent: &project.AgentStatus{Phase: "queued"}}
	want := "  working (vs code)  (waiting for input)  [2 broken links]  [main dirty]  [PR: 2 open]  {claude: 1 session, ? ago}  <agent: queued>"
	if got := Tags(p); got != want {
		t.Errorf("Tags = %q, want %q", got, want)
	}
	for _, tc := range []struct {
		d    time.Duration
		want string
	}{{59 * time.Second, "59s"}, {time.Minute, "1m"}, {time.Hour, "1h"}, {24 * time.Hour, "1d"}, {49 * time.Hour, "2d"}} {
		if got := CompactSince(tc.d); got != tc.want {
			t.Errorf("CompactSince(%v) = %q, want %q", tc.d, got, tc.want)
		}
	}
}

func TestHardeningHashInputs(t *testing.T) {
	isolateRules(t)
	base := project.Project{Git: &project.GitStatus{LastCommitTime: time.Date(2026, 10, 8, 12, 0, 1, 0, time.UTC), DirtyFileCount: 1}, Vuln: &project.VulnInfo{High: 1}}
	h := Hash(base)
	same := base
	same.Git = &project.GitStatus{LastCommitTime: base.Git.LastCommitTime.Add(10 * time.Second), DirtyFileCount: 1}
	same.Vuln = &project.VulnInfo{High: 1, Medium: 10}
	same.VSCodeOpen = true
	if Hash(same) != h {
		t.Fatal("sub-minute commit times, medium findings and ambient focus must preserve the hash")
	}
	for _, tc := range []struct {
		name   string
		mutate func(*project.Project)
	}{
		{"commit minute", func(p *project.Project) {
			p.Git = &project.GitStatus{LastCommitTime: base.Git.LastCommitTime.Add(time.Minute), DirtyFileCount: 1}
		}},
		{"dirty count", func(p *project.Project) {
			p.Git = &project.GitStatus{LastCommitTime: base.Git.LastCommitTime, DirtyFileCount: 2}
		}},
		{"high finding", func(p *project.Project) { p.Vuln = &project.VulnInfo{High: 2} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := base
			tc.mutate(&p)
			if Hash(p) == h {
				t.Fatal("actionable state change must invalidate the hash")
			}
		})
	}
}

func TestHardeningAttentionRendering(t *testing.T) {
	isolateRules(t)
	// A separate tiny corpus exercises real scoring and both renderer verdicts.
	for _, noisy := range []bool{false, true} {
		cases := []AttnCase{
			{Name: "healthy", Project: project.Project{}, WantReason: ReasonNone, Note: "quiet control"},
			{Name: "approval", Project: project.Project{PendingApprovals: 1}, WantReason: ReasonApprovals, Relevant: true},
		}
		if noisy {
			cases = append(cases, AttnCase{Name: "noise", Project: project.Project{LastCompletion: "run.log"}, WantReason: ReasonFinishedRun})
		}
		rep := ScoreAttention(cases)
		md := RenderAttnMarkdown(rep, cases)
		for _, want := range []string{"Overall attention recall: 100.0%", "False attention on true negatives: 0/1", "| `healthy` | (none) | true-neg | (none) | quiet control |", "| `approvals` | 1 | 1 | 0 | 0 | 100.0% | 100.0% |"} {
			if !strings.Contains(md, want) {
				t.Errorf("rendered report missing %q", want)
			}
		}
		if noisy {
			for _, want := range []string{"Overall attention precision: 50.0%", "| `finished-run` | 1 | 0 | 1 | 0 | 0.0% | n/a |", "| `noise` | finished-run | NOISE | finished-run |", "demotion candidate"} {
				if !strings.Contains(md, want) {
					t.Errorf("noisy report missing %q", want)
				}
			}
		} else if !strings.Contains(md, "every reason that fired fired only on relevant items") {
			t.Error("perfect report missing its verdict")
		}
	}
	if got := (AttnReport{}).OrderedReasons(); len(got) != 0 {
		t.Errorf("empty report reasons = %v", got)
	}
	if got := (AttnReport{ByReason: map[Reason]*Metric{ReasonError: {TP: 1}, ReasonApprovals: {TP: 1}}}).OrderedReasons(); !reflect.DeepEqual(got, []Reason{ReasonApprovals, ReasonError}) {
		t.Errorf("reasons out of priority order: %v", got)
	}
}
