package rules

import (
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/project"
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
		{"queued", project.Project{Agent: &project.AgentStatus{Phase: "queued"}},
			"  <agent: queued>"},
		{"awaiting-approval", project.Project{Agent: &project.AgentStatus{Phase: "awaiting-approval"}},
			"  <agent: plan awaiting approval>"},
		{"awaiting-context-review", project.Project{Agent: &project.AgentStatus{Phase: "awaiting_context_review"}},
			"  <agent: quota context awaiting review>"},
		{"done", project.Project{Agent: &project.AgentStatus{Phase: "done"}},
			"  <agent: executed>"},
		{"killed", project.Project{Agent: &project.AgentStatus{Phase: "killed"}},
			"  <agent: killed>"},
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

// C1: the long-run branch of Hash (last_completion / error / running_pid)
// was unpinned -- a regression there would stop an acked finished-run from
// re-surfacing when it changes.
func TestAttentionHash_LongRunSensitive(t *testing.T) {
	base := project.Project{IsPeriodic: false, LastCompletion: "run1.log"}
	h0 := Hash(base)

	newCompletion := base
	newCompletion.LastCompletion = "run2.log"
	if Hash(newCompletion) == h0 {
		t.Error("hash unchanged when last_completion changed")
	}

	withErr := base
	withErr.Error = "boom"
	if Hash(withErr) == h0 {
		t.Error("hash unchanged when error appeared")
	}

	pid := 4321
	running := base
	running.RunningPID = &pid
	if Hash(running) == h0 {
		t.Error("hash unchanged when running_pid appeared")
	}
}

// Golden hash pins the EXACT wire format of Hash. Acks are stored by this
// hash; a silent change to the format (field order, separators, a new
// folded-in field) would invalidate every stored ack across a binary
// upgrade -- a fail-safe but invisible regression. If this test fails
// because of a deliberate format change, update the constant AND note in
// the commit that existing acks will re-surface once.
func TestBucket_PendingApprovals(t *testing.T) {
	// A tool gate waiting for an answer blocks the turn -> attention.
	p := project.Project{Name: "pathem", PendingApprovals: 1}
	if got := Bucket(p); got != BucketAttention {
		t.Errorf("pending approval bucket = %q, want %q", got, BucketAttention)
	}
	if s := Suggest(p); !strings.Contains(s, "waiting for your answer") {
		t.Errorf("suggest should headline the approval: %q", s)
	}
	// Zero -> not surfaced by this signal.
	if got := Bucket(project.Project{Name: "pathem"}); got == BucketAttention {
		t.Errorf("no pending approvals should not be attention, got %q", got)
	}
	// The hash folds the count in so an ack invalidates when a new gate lands.
	if Hash(p) == Hash(project.Project{Name: "pathem"}) {
		t.Error("pending-approval count should change the ack hash")
	}
}

func TestBucket_BrokenLinks(t *testing.T) {
	// Broken links on the last run -> attention.
	if got := Bucket(project.Project{Name: "x", Links: &project.LinksInfo{OK: false, BrokenCount: 2}}); got != BucketAttention {
		t.Errorf("broken links bucket = %q, want %q", got, BucketAttention)
	}
	// Clean -> not surfaced by the links signal.
	if got := Bucket(project.Project{Name: "x", Links: &project.LinksInfo{OK: true}}); got == BucketAttention {
		t.Errorf("clean links should not be attention, got %q", got)
	}
	// Errored hook (couldn't run) is an infra hiccup, not a finding.
	if got := Bucket(project.Project{Name: "x", Links: &project.LinksInfo{OK: false, Errored: true}}); got == BucketAttention {
		t.Errorf("errored link-check should not be attention, got %q", got)
	}
	// Suggested action points at the verb.
	want := "broken links found - `commandem links site`"
	if s := Suggest(project.Project{Name: "site", Links: &project.LinksInfo{OK: false, BrokenCount: 1}}); s != want {
		t.Errorf("suggest = %q, want %q", s, want)
	}
}

func TestAttentionHash_Golden(t *testing.T) {
	p := project.Project{
		IsPeriodic:   true,
		CheckResults: []project.CheckResult{{Name: "build", OK: true}, {Name: "test", OK: false}},
		GH:           &project.GHStatus{AwaitingMyReview: 2},
		Agent:        &project.AgentStatus{Phase: "planned", Task: "do x"},
		Monitor:      &project.MonitorInfo{Status: "down", ConsecutiveDown: 3},
	}
	// DELIBERATE, disclosed hash-format change (CLAUDE.md phase 4, "attention
	// names the environment"): Hash's monitor line gained the environment
	// name ("monitor=%s:%s:%d" instead of "monitor=%s:%d") so an ack on one
	// environment's down episode doesn't silently suppress a LATER, DIFFERENT
	// environment going down. One-time, disclosed side effect: any
	// outstanding monitor-down ack re-surfaces once after this upgrade (the
	// hash no longer matches what was stored) -- exactly the behavior this
	// golden test exists to make visible rather than silent.
	const golden = "908adca3eaec6c1a12f20128f57fe6e359c617a682dac74dfb2e5669c3e264e2"
	if got := Hash(p); got != golden {
		t.Errorf("Hash format changed (stored acks will re-surface):\n got:    %s\n golden: %s", got, golden)
	}
}

func TestFocus(t *testing.T) {
	now := time.Date(2026, 5, 17, 12, 0, 0, 0, time.UTC)
	cl := func(ago time.Duration) project.Project {
		return project.Project{Claude: &project.ClaudeStatus{
			SessionCount: 1, LastActivity: now.Add(-ago)}}
	}
	tests := []struct {
		name string
		p    project.Project
		want bool
	}{
		{"nil claude", project.Project{}, false},
		{"zero LastActivity", project.Project{Claude: &project.ClaudeStatus{SessionCount: 2}}, false},
		{"5m ago: focused", cl(5 * time.Minute), true},
		{"just under window (29m)", cl(29 * time.Minute), true},
		{"just over window (31m)", cl(31 * time.Minute), false},
		{"hours ago: not focused", cl(6 * time.Hour), false},
		{"small future skew (10m): tolerated", cl(-10 * time.Minute), true},
		{"garbage far-future: not focused", cl(-48 * time.Hour), false},
		{"vscode open: focused regardless of claude",
			project.Project{VSCodeOpen: true}, true},
		{"vscode open overrides stale claude",
			project.Project{VSCodeOpen: true, Claude: &project.ClaudeStatus{
				LastActivity: now.Add(-99 * time.Hour)}}, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := Focus(tc.p, now); got != tc.want {
				t.Errorf("Focus() = %v, want %v", got, tc.want)
			}
		})
	}

	// COMMANDEM_FOCUS_WINDOW widens/narrows the window; invalid falls back.
	old := cl(45 * time.Minute) // outside the 30m default
	if Focus(old, now) {
		t.Fatal("45m should be outside the default 30m window")
	}
	t.Setenv("COMMANDEM_FOCUS_WINDOW", "2h")
	if !Focus(old, now) {
		t.Error("45m should be inside an overridden 2h window")
	}
	t.Setenv("COMMANDEM_FOCUS_WINDOW", "nonsense")
	if Focus(old, now) {
		t.Error("invalid COMMANDEM_FOCUS_WINDOW must fall back to the 30m default")
	}
}

// FocusTag is the standalone, reason-aware "working" marker (no
// glyph - a glyph collided with the sidebar status dot). ClaudeTag
// is now always the neutral session/recency detail; Tags leads with
// FocusTag so the CLI row needs no change.
func TestFocusTagAndNeutralClaude(t *testing.T) {
	recentClaude := project.Project{Claude: &project.ClaudeStatus{
		SessionCount: 3, LastActivity: time.Now().Add(-5 * time.Minute)}}
	if ft := FocusTag(recentClaude); !strings.Contains(ft, "working ") ||
		strings.Contains(ft, "vs code") || strings.Contains(ft, "●") {
		t.Errorf("recent-claude FocusTag = %q, want plain 'working <ago> ago'", ft)
	}
	vsc := project.Project{VSCodeOpen: true} // no Claude history at all
	if ft := FocusTag(vsc); ft != "  working (vs code)" {
		t.Errorf("vscode-open FocusTag = %q, want '  working (vs code)'", ft)
	}
	stale := project.Project{Claude: &project.ClaudeStatus{
		SessionCount: 3, LastActivity: time.Now().Add(-25 * time.Hour)}}
	if ft := FocusTag(stale); ft != "" {
		t.Errorf("stale, not open: FocusTag = %q, want empty", ft)
	}

	// ClaudeTag is ALWAYS neutral now (no marker, regardless of focus).
	for _, p := range []project.Project{recentClaude, stale} {
		if tag := ClaudeTag(p); strings.Contains(tag, "working") ||
			!strings.Contains(tag, "{claude: 3 sessions,") {
			t.Errorf("ClaudeTag must be neutral, got %q", tag)
		}
	}
	// Tags carries the marker inline (vscode case: zero Claude).
	if got := Tags(vsc); !strings.Contains(got, "working (vs code)") {
		t.Errorf("Tags() must carry the focus marker, got %q", got)
	}
}

// Bucket promotes a FOCUSED project (open in VS Code / recent Claude
// or chat) from quiet to active, but never demotes an actionable
// (attention) project - actionable wins.
func TestBucketFocusPromotion(t *testing.T) {
	recent := &project.ClaudeStatus{LastActivity: time.Now().Add(-3 * time.Minute)}

	tests := []struct {
		name string
		p    project.Project
		want string
	}{
		{"periodic-passing + vscode open -> active",
			project.Project{IsPeriodic: true, CheckOK: boolp(true), VSCodeOpen: true}, "active"},
		{"periodic-passing + recent chat/claude -> active",
			project.Project{IsPeriodic: true, CheckOK: boolp(true), Claude: recent}, "active"},
		{"long-run idle + vscode open -> active",
			project.Project{VSCodeOpen: true}, "active"},
		{"periodic-passing, not focused -> still quiet",
			project.Project{IsPeriodic: true, CheckOK: boolp(true)}, "quiet"},
		{"failing check + vscode open -> STILL attention (actionable wins)",
			project.Project{IsPeriodic: true, CheckOK: boolp(false), VSCodeOpen: true}, "attention"},
		{"finished long-run + recent claude -> STILL attention",
			project.Project{LastCompletion: "run.log", Claude: recent}, "attention"},
		{"running long-run (focused or not) -> active",
			project.Project{RunningPID: intp(9), VSCodeOpen: true}, "active"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := Bucket(tc.p); got != tc.want {
				t.Errorf("Bucket() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestMonitorBucket(t *testing.T) {
	tests := []struct {
		name string
		p    project.Project
		want string
	}{
		{"down 3x -> attention",
			project.Project{Monitor: &project.MonitorInfo{
				Status: "down", ConsecutiveDown: 3}}, "attention"},
		{"down 5x -> attention",
			project.Project{Monitor: &project.MonitorInfo{
				Status: "down", ConsecutiveDown: 5}}, "attention"},
		{"down 2x -> not attention (transient)",
			project.Project{Monitor: &project.MonitorInfo{
				Status: "down", ConsecutiveDown: 2}}, "quiet"},
		{"down 1x -> not attention",
			project.Project{Monitor: &project.MonitorInfo{
				Status: "down", ConsecutiveDown: 1}}, "quiet"},
		{"down 0x -> not attention",
			project.Project{Monitor: &project.MonitorInfo{
				Status: "down", ConsecutiveDown: 0}}, "quiet"},
		{"up -> quiet",
			project.Project{Monitor: &project.MonitorInfo{
				Status: "up", Latency: 42}}, "quiet"},
		{"unknown -> quiet",
			project.Project{Monitor: &project.MonitorInfo{
				Status: "unknown"}}, "quiet"},
		{"nil monitor -> quiet",
			project.Project{}, "quiet"},
		{"down 3x on periodic passing -> attention (monitor wins)",
			project.Project{IsPeriodic: true, CheckOK: boolp(true),
				Monitor: &project.MonitorInfo{
					Status: "down", ConsecutiveDown: 3}}, "attention"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := Bucket(tc.p); got != tc.want {
				t.Errorf("Bucket() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestMonitorSuggest(t *testing.T) {
	down3 := project.Project{
		Name: "api-server",
		Monitor: &project.MonitorInfo{
			Status: "down", ConsecutiveDown: 3,
		},
	}
	got := Suggest(down3)
	if !strings.Contains(got, "service is down") {
		t.Errorf("Suggest(down 3x) = %q, want 'service is down ...'", got)
	}
	if !strings.Contains(got, "commandem monitor --history api-server") {
		t.Errorf("Suggest(down 3x) = %q, should mention history command", got)
	}

	// A project that's up should not suggest the monitor action.
	up := project.Project{
		Name:    "api-server",
		Monitor: &project.MonitorInfo{Status: "up", Latency: 50},
	}
	if s := Suggest(up); strings.Contains(s, "service is down") {
		t.Errorf("Suggest(up) = %q, should not mention down", s)
	}

	// Down but < 3 consecutive should also not suggest.
	down2 := project.Project{
		Name:    "api-server",
		Monitor: &project.MonitorInfo{Status: "down", ConsecutiveDown: 2},
	}
	if s := Suggest(down2); strings.Contains(s, "service is down") {
		t.Errorf("Suggest(down 2x) = %q, should not trigger at <3", s)
	}
}

func TestMonitorTag(t *testing.T) {
	tests := []struct {
		name string
		p    project.Project
		want string
	}{
		{"nil monitor", project.Project{}, ""},
		{"up with latency",
			project.Project{Monitor: &project.MonitorInfo{
				Status: "up", Latency: 203}}, "  [up 203ms]"},
		{"up zero latency",
			project.Project{Monitor: &project.MonitorInfo{
				Status: "up", Latency: 0}}, "  [up 0ms]"},
		{"down 1x (no count suffix)",
			project.Project{Monitor: &project.MonitorInfo{
				Status: "down", ConsecutiveDown: 1}}, "  [DOWN]"},
		{"down 3x (shows count)",
			project.Project{Monitor: &project.MonitorInfo{
				Status: "down", ConsecutiveDown: 3}}, "  [DOWN 3x]"},
		{"down 10x",
			project.Project{Monitor: &project.MonitorInfo{
				Status: "down", ConsecutiveDown: 10}}, "  [DOWN 10x]"},
		{"unknown",
			project.Project{Monitor: &project.MonitorInfo{
				Status: "unknown"}}, "  [monitor: unchecked]"},
		{"unrecognized status",
			project.Project{Monitor: &project.MonitorInfo{
				Status: "weird"}}, ""},
		// "attention names the environment" (CLAUDE.md phase 4): a
		// project with declared [[environment]] blocks surfaces WHICH one
		// is down in the tag text, not just a bare "[DOWN]".
		{"down with environment name",
			project.Project{Monitor: &project.MonitorInfo{
				Status: "down", ConsecutiveDown: 3, Environment: "staging"}}, "  [DOWN staging 3x]"},
		{"down 1x with environment name (no count suffix)",
			project.Project{Monitor: &project.MonitorInfo{
				Status: "down", ConsecutiveDown: 1, Environment: "staging"}}, "  [DOWN staging]"},
		{"up with environment name is unaffected (legacy tag unchanged)",
			project.Project{Monitor: &project.MonitorInfo{
				Status: "up", Latency: 50, Environment: "production"}}, "  [up 50ms]"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := MonitorTag(tc.p); got != tc.want {
				t.Errorf("MonitorTag() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestMonitorTagInTags(t *testing.T) {
	// MonitorTag should appear in the concatenated Tags output.
	p := project.Project{Monitor: &project.MonitorInfo{
		Status: "down", ConsecutiveDown: 5}}
	tags := Tags(p)
	if !strings.Contains(tags, "[DOWN 5x]") {
		t.Errorf("Tags() = %q, should contain monitor tag", tags)
	}
}

func TestAttentionHash_MonitorSensitive(t *testing.T) {
	base := project.Project{
		IsPeriodic:   true,
		CheckResults: []project.CheckResult{{Name: "build", OK: true}},
	}
	h0 := Hash(base)

	// Adding monitor state should change the hash.
	withMonitor := base
	withMonitor.Monitor = &project.MonitorInfo{Status: "up", Latency: 42}
	hUp := Hash(withMonitor)
	if hUp == h0 {
		t.Error("hash unchanged when monitor appeared (ack would not re-surface)")
	}

	// Changing monitor status should change the hash.
	down := base
	down.Monitor = &project.MonitorInfo{Status: "down", ConsecutiveDown: 3}
	hDown := Hash(down)
	if hDown == hUp {
		t.Error("hash unchanged across up->down monitor transition")
	}

	// Changing consecutive down count should change the hash.
	down5 := base
	down5.Monitor = &project.MonitorInfo{Status: "down", ConsecutiveDown: 5}
	if Hash(down5) == hDown {
		t.Error("hash unchanged when consecutive_down changed (3->5)")
	}

	// Same monitor state should produce the same hash.
	same := base
	same.Monitor = &project.MonitorInfo{Status: "down", ConsecutiveDown: 3}
	if Hash(same) != hDown {
		t.Error("hash not stable for identical monitor state")
	}
}

func TestWaitingInputTag(t *testing.T) {
	tests := []struct {
		name string
		p    project.Project
		want string
	}{
		{"nil claude", project.Project{}, ""},
		{"claude without waiting", project.Project{Claude: &project.ClaudeStatus{
			SessionCount: 1}}, ""},
		{"claude with waiting=false", project.Project{Claude: &project.ClaudeStatus{
			SessionCount: 1, WaitingInput: false}}, ""},
		{"claude with waiting=true", project.Project{Claude: &project.ClaudeStatus{
			SessionCount: 1, WaitingInput: true}}, "  (waiting for input)"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := WaitingInputTag(tc.p); got != tc.want {
				t.Errorf("WaitingInputTag() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestWaitingInputTagInTags(t *testing.T) {
	p := project.Project{Claude: &project.ClaudeStatus{
		SessionCount: 1, WaitingInput: true}}
	tags := Tags(p)
	if !strings.Contains(tags, "(waiting for input)") {
		t.Errorf("Tags() = %q, should contain waiting tag", tags)
	}
}

func TestBucketWaitingInputPromotion(t *testing.T) {
	// A quiet project with WaitingInput=true should be promoted to active.
	waiting := project.Project{
		IsPeriodic: true, CheckOK: boolp(true),
		Claude: &project.ClaudeStatus{WaitingInput: true},
	}
	if got := Bucket(waiting); got != "active" {
		t.Errorf("Bucket(waiting-input) = %q, want active", got)
	}

	// An attention project with WaitingInput=true stays attention (actionable wins).
	attWaiting := project.Project{
		IsPeriodic: true, CheckOK: boolp(false),
		Claude: &project.ClaudeStatus{WaitingInput: true},
	}
	if got := Bucket(attWaiting); got != "attention" {
		t.Errorf("Bucket(attention+waiting-input) = %q, want attention", got)
	}

	// WaitingInput=false should NOT promote.
	notWaiting := project.Project{
		IsPeriodic: true, CheckOK: boolp(true),
		Claude: &project.ClaudeStatus{WaitingInput: false},
	}
	if got := Bucket(notWaiting); got != "quiet" {
		t.Errorf("Bucket(not-waiting) = %q, want quiet", got)
	}
}

// TestBucketChatWaitingInputPromotion is the provider-neutral sibling of
// TestBucketWaitingInputPromotion (Mission 111 follow-up): a codex/gemini/
// local chat has no claude transcript, so p.Claude is nil and only
// p.ChatWaitingInput can promote it. Red before the fix (Bucket only
// checked p.Claude.WaitingInput).
func TestBucketChatWaitingInputPromotion(t *testing.T) {
	waiting := project.Project{
		IsPeriodic: true, CheckOK: boolp(true),
		ChatWaitingInput: true, ChatWaitingAgent: "codex",
	}
	if got := Bucket(waiting); got != "active" {
		t.Errorf("Bucket(codex waiting, no claude status) = %q, want active", got)
	}

	// An attention project with ChatWaitingInput=true stays attention
	// (actionable wins, same as the claude case).
	attWaiting := project.Project{
		IsPeriodic: true, CheckOK: boolp(false),
		ChatWaitingInput: true, ChatWaitingAgent: "gemini",
	}
	if got := Bucket(attWaiting); got != "attention" {
		t.Errorf("Bucket(attention+codex-waiting) = %q, want attention", got)
	}

	// ChatWaitingInput=false should NOT promote.
	notWaiting := project.Project{
		IsPeriodic: true, CheckOK: boolp(true),
	}
	if got := Bucket(notWaiting); got != "quiet" {
		t.Errorf("Bucket(no chat waiting) = %q, want quiet", got)
	}
}

func TestBucketRuntimePhases(t *testing.T) {
	mk := func(ph string) project.Project {
		return project.Project{Name: "P", Agent: &project.AgentStatus{Phase: ph, Task: "t"}}
	}
	cases := map[string]string{
		"awaiting-approval":       "attention", // needs the human approve
		"awaiting_context_review": "attention", // needs an explicit context choice
		"killed":                  "attention", // review the partial diff
		"queued":                  "active",    // in motion, not actionable
		"planning":                "active",
		"executing":               "active",
		"done":                    "quiet", // terminal, like executed
	}
	for ph, want := range cases {
		if got := Bucket(mk(ph)); got != want {
			t.Errorf("Bucket(agent=%s) = %q, want %q", ph, got, want)
		}
	}
	// awaiting-approval suggests the approve action.
	if s := Suggest(mk("awaiting-approval")); s == "" {
		t.Error("awaiting-approval must yield a suggested action")
	}
	if s := Suggest(mk("awaiting_context_review")); !strings.Contains(s, "task-only") {
		t.Errorf("context review suggestion = %q", s)
	}
	if s := Suggest(mk("killed")); s == "" {
		t.Error("killed must yield a review suggestion")
	}
}

// TestKilledRunAgesOutOfAttention pins the 2026-10-29 demo-readiness audit's
// Finding 2: a killed run stayed in the attention bucket (and so status/
// the sidebar/Home/Notification Center) FOREVER, with no time-based decay,
// while `commandem inbox` already aged the identical run out after 48h
// (cmd/commandem/inbox.go's reviewQueueDefaultCutoff / inboxRuns' own
// agents.Killed case). Reuses that SAME 48h window via KilledAttentionMaxAge
// rather than a new number.
func TestKilledRunAgesOutOfAttention(t *testing.T) {
	mkAt := func(age time.Duration) project.Project {
		return project.Project{
			Name: "P",
			Agent: &project.AgentStatus{
				Phase: "killed", Task: "t",
				UpdatedAt: time.Now().Add(-age),
			},
		}
	}

	// RECENT: well inside the window -- still needs a look.
	recent := mkAt(1 * time.Hour)
	if got := Bucket(recent); got != BucketAttention {
		t.Errorf("Bucket(killed, 1h old) = %q, want %q", got, BucketAttention)
	}
	if s := Suggest(recent); s == "" {
		t.Error("Suggest(killed, 1h old) = \"\", want the review suggestion")
	}
	if got := Urgency(recent); got != 65 {
		t.Errorf("Urgency(killed, 1h old) = %d, want 65", got)
	}
	if got := SuggestAction(recent).Kind; got != SuggestActionReview {
		t.Errorf("SuggestAction(killed, 1h old).Kind = %q, want %q", got, SuggestActionReview)
	}

	// STALE: 18 days old, same shape as the audit's real finding -- must no
	// longer headline attention, and every sibling surface that shares the
	// same phaseIs(agents.Killed) check must agree (or this regresses into
	// the exact Suggest/Urgency/SuggestAction-vs-Bucket drift the fix also
	// closes for projectToWebJSON's unconditional Suggest call).
	stale := mkAt(18 * 24 * time.Hour)
	if got := Bucket(stale); got != BucketQuiet {
		t.Errorf("Bucket(killed, 18d old) = %q, want %q (aged out)", got, BucketQuiet)
	}
	if s := Suggest(stale); strings.Contains(s, "killed") {
		t.Errorf("Suggest(killed, 18d old) = %q, want no mention of the stale kill", s)
	}
	if got := Urgency(stale); got != 10 {
		t.Errorf("Urgency(killed, 18d old) = %d, want 10 (falls through to the no-reason default)", got)
	}
	if got := SuggestAction(stale).Kind; got != SuggestActionNone {
		t.Errorf("SuggestAction(killed, 18d old).Kind = %q, want %q", got, SuggestActionNone)
	}

	// EXACTLY AT THE BOUNDARY: just past the cutoff is stale.
	justPast := mkAt(KilledAttentionMaxAge + time.Minute)
	if got := Bucket(justPast); got != BucketQuiet {
		t.Errorf("Bucket(killed, just past %s) = %q, want %q", KilledAttentionMaxAge, got, BucketQuiet)
	}

	// UNKNOWN timestamp (older state predating the field) stays visible --
	// unknown must never read as "silently resolved".
	unknown := project.Project{Name: "P", Agent: &project.AgentStatus{Phase: "killed", Task: "t"}}
	if got := Bucket(unknown); got != BucketAttention {
		t.Errorf("Bucket(killed, no UpdatedAt) = %q, want %q (unknown stays visible)", got, BucketAttention)
	}
}

// --- Custom attention rules tests ---

func TestCustomAttention_StaleBranchDays(t *testing.T) {
	// A branch with no commits in 5 days triggers attention when
	// stale_branch_days = 3.
	stale := project.Project{
		Name:           "stale-proj",
		AttentionRules: project.AttentionRules{StaleBranchDays: 3},
		Git: &project.GitStatus{
			Branch:         "feat",
			LastCommitTime: time.Now().Add(-5 * 24 * time.Hour),
		},
	}
	if got := Bucket(stale); got != "attention" {
		t.Errorf("Bucket(stale 5d, threshold 3d) = %q, want attention", got)
	}

	// A recent commit (1 day) should NOT trigger.
	recent := stale
	recent.Git = &project.GitStatus{
		Branch:         "feat",
		LastCommitTime: time.Now().Add(-1 * 24 * time.Hour),
	}
	if got := Bucket(recent); got == "attention" {
		t.Errorf("Bucket(1d old, threshold 3d) = %q, want NOT attention", got)
	}

	// Zero threshold means disabled.
	disabled := stale
	disabled.AttentionRules.StaleBranchDays = 0
	if got := Bucket(disabled); got == "attention" {
		t.Errorf("Bucket(stale_branch_days=0) = %q, want NOT attention", got)
	}

	// Nil git: rule cannot fire.
	noGit := project.Project{
		AttentionRules: project.AttentionRules{StaleBranchDays: 3},
	}
	if got := Bucket(noGit); got == "attention" {
		t.Errorf("Bucket(no git, stale_branch_days=3) = %q, want NOT attention", got)
	}
}

func TestCustomAttention_MaxUncommittedFiles(t *testing.T) {
	// 15 dirty files with a threshold of 10 triggers attention.
	dirty := project.Project{
		Name:           "dirty-proj",
		AttentionRules: project.AttentionRules{MaxUncommittedFiles: 10},
		Git: &project.GitStatus{
			Branch:         "main",
			Dirty:          true,
			DirtyFileCount: 15,
		},
	}
	if got := Bucket(dirty); got != "attention" {
		t.Errorf("Bucket(15 dirty, threshold 10) = %q, want attention", got)
	}

	// Exactly at threshold should NOT trigger (> not >=).
	atThreshold := dirty
	atThreshold.Git = &project.GitStatus{
		Branch: "main", Dirty: true, DirtyFileCount: 10,
	}
	if got := Bucket(atThreshold); got == "attention" {
		t.Errorf("Bucket(10 dirty, threshold 10) = %q, want NOT attention", got)
	}

	// Below threshold.
	below := dirty
	below.Git = &project.GitStatus{
		Branch: "main", Dirty: true, DirtyFileCount: 5,
	}
	if got := Bucket(below); got == "attention" {
		t.Errorf("Bucket(5 dirty, threshold 10) = %q, want NOT attention", got)
	}

	// Zero threshold means disabled.
	disabled := dirty
	disabled.AttentionRules.MaxUncommittedFiles = 0
	if got := Bucket(disabled); got == "attention" {
		t.Errorf("Bucket(max_uncommitted=0) = %q, want NOT attention", got)
	}
}

func TestCustomAttention_RequireRecentCommit(t *testing.T) {
	// No commit in 72h with a threshold of 48h triggers attention.
	stale := project.Project{
		Name:           "stale-proj",
		AttentionRules: project.AttentionRules{RequireRecentCommit: "48h"},
		Git: &project.GitStatus{
			Branch:         "main",
			LastCommitTime: time.Now().Add(-72 * time.Hour),
		},
	}
	if got := Bucket(stale); got != "attention" {
		t.Errorf("Bucket(72h old, threshold 48h) = %q, want attention", got)
	}

	// A commit 24h ago should NOT trigger.
	recent := stale
	recent.Git = &project.GitStatus{
		Branch:         "main",
		LastCommitTime: time.Now().Add(-24 * time.Hour),
	}
	if got := Bucket(recent); got == "attention" {
		t.Errorf("Bucket(24h old, threshold 48h) = %q, want NOT attention", got)
	}

	// Empty string means disabled.
	disabled := stale
	disabled.AttentionRules.RequireRecentCommit = ""
	if got := Bucket(disabled); got == "attention" {
		t.Errorf("Bucket(require_recent_commit='') = %q, want NOT attention", got)
	}

	// Invalid duration is silently ignored (disabled).
	invalid := stale
	invalid.AttentionRules.RequireRecentCommit = "not-a-duration"
	if got := Bucket(invalid); got == "attention" {
		t.Errorf("Bucket(invalid duration) = %q, want NOT attention", got)
	}
}

func TestCustomAttention_DoesNotReplaceBuiltIn(t *testing.T) {
	// A project in attention from built-in rules stays in attention
	// even when custom rules are all disabled (zero values).
	p := project.Project{Error: "boom"}
	if got := Bucket(p); got != "attention" {
		t.Errorf("built-in attention not preserved, got %q", got)
	}

	// A project in attention from built-in rules AND custom rules
	// stays attention (additive).
	both := project.Project{
		Error:          "boom",
		AttentionRules: project.AttentionRules{StaleBranchDays: 1},
		Git: &project.GitStatus{
			Branch:         "main",
			LastCommitTime: time.Now().Add(-5 * 24 * time.Hour),
		},
	}
	if got := Bucket(both); got != "attention" {
		t.Errorf("both triggers: Bucket = %q, want attention", got)
	}
}

func TestCustomAttention_Suggest(t *testing.T) {
	stale := project.Project{
		Name:           "proj",
		AttentionRules: project.AttentionRules{StaleBranchDays: 3},
		Git: &project.GitStatus{
			Branch:         "feat",
			LastCommitTime: time.Now().Add(-5 * 24 * time.Hour),
		},
	}
	s := Suggest(stale)
	if !strings.Contains(s, "no commits in") {
		t.Errorf("Suggest(stale branch) = %q, want stale branch message", s)
	}

	dirty := project.Project{
		Name:           "proj",
		AttentionRules: project.AttentionRules{MaxUncommittedFiles: 5},
		Git: &project.GitStatus{
			Branch: "main", Dirty: true, DirtyFileCount: 12,
		},
	}
	s = Suggest(dirty)
	if !strings.Contains(s, "uncommitted files") {
		t.Errorf("Suggest(dirty) = %q, want uncommitted files message", s)
	}

	noCommit := project.Project{
		Name:           "proj",
		AttentionRules: project.AttentionRules{RequireRecentCommit: "48h"},
		Git: &project.GitStatus{
			Branch:         "main",
			LastCommitTime: time.Now().Add(-72 * time.Hour),
		},
	}
	s = Suggest(noCommit)
	if !strings.Contains(s, "no commit in") {
		t.Errorf("Suggest(no recent commit) = %q, want no commit message", s)
	}
}

// The shared attention predicates must keep baseBucket and Suggest in
// agreement: a project matching a predicate is in the attention bucket AND
// its suggestion reflects that signal. Pins that the extraction didn't let
// the two ladders drift.
func TestSharedPredicatesConsistency(t *testing.T) {
	down := func() project.Project {
		return project.Project{Name: "svc", Monitor: &project.MonitorInfo{Status: "down", ConsecutiveDown: 3}}
	}()
	if !monitorDown(down) {
		t.Fatal("monitorDown should fire for status=down, 3 consecutive")
	}
	if Bucket(down) != BucketAttention {
		t.Errorf("monitor-down project should be attention, got %q", Bucket(down))
	}
	if got := Suggest(down); !strings.Contains(got, "down") {
		t.Errorf("Suggest should mention the service is down, got %q", got)
	}

	// Below the 3-consecutive threshold: not actionable.
	blip := project.Project{Name: "svc", Monitor: &project.MonitorInfo{Status: "down", ConsecutiveDown: 1}}
	if monitorDown(blip) {
		t.Error("monitorDown must not fire on a transient blip (<3 consecutive)")
	}
}

// TestSuggestSharpened covers the sharper failing-check + finished-run
// suggestions (names the checks + gives the exact command).
func TestSuggestSharpened(t *testing.T) {
	failing := project.Project{
		Name: "api", IsPeriodic: true, CheckOK: boolp(false),
		CheckResults: []project.CheckResult{
			{Name: "build", OK: false}, {Name: "unit", OK: true}, {Name: "lint", OK: false},
		},
	}
	got := Suggest(failing)
	for _, want := range []string{"build", "lint", "commandem check api"} {
		if !strings.Contains(got, want) {
			t.Errorf("failing-checks Suggest = %q, missing %q", got, want)
		}
	}
	if strings.Contains(got, "unit") {
		t.Errorf("failing-checks Suggest listed a passing check: %q", got)
	}

	finished := project.Project{Name: "job", LastCompletion: "run.log"}
	g2 := Suggest(finished)
	for _, want := range []string{"commandem log job", "commandem next job"} {
		if !strings.Contains(g2, want) {
			t.Errorf("finished-run Suggest = %q, missing %q", g2, want)
		}
	}
}

// --- Per-check acknowledge (project.CheckResult.Acknowledged) -----------
//
// Stamped by cmd/commandem (state.go's applyCheckAcks), never by this
// package -- these tests drive it as a plain project.Project input, the
// same way every other augmentation source (Monitor, GH, ...) is tested.

// TestBucket_AcknowledgedCheckAloneClearsAttention: a periodic project's
// ONLY failing check, already stamped Acknowledged, must not raise
// attention -- the whole point of a per-check ack over the whole-project
// one (which could only mute everything).
func TestBucket_AcknowledgedCheckAloneClearsAttention(t *testing.T) {
	p := project.Project{
		IsPeriodic: true, CheckOK: boolp(false),
		CheckResults: []project.CheckResult{
			{Name: "patch-status", OK: false, Msg: "pending review", Acknowledged: true},
			{Name: "build", OK: true},
		},
	}
	if got := Bucket(p); got != BucketQuiet {
		t.Errorf("Bucket() = %q, want quiet (sole failing check acknowledged)", got)
	}
	if failingChecks(p) {
		t.Error("failingChecks() = true, want false (sole failing check acknowledged)")
	}
}

// TestBucket_AnotherFailingCheckStillAttention: acknowledging ONE check
// must not blind the project to a DIFFERENT, unacknowledged failing check
// -- the gap whole-project ack (mutes everything) can't close.
func TestBucket_AnotherFailingCheckStillAttention(t *testing.T) {
	p := project.Project{
		IsPeriodic: true, CheckOK: boolp(false),
		CheckResults: []project.CheckResult{
			{Name: "patch-status", OK: false, Msg: "pending review", Acknowledged: true},
			{Name: "build", OK: false}, // NOT acknowledged
		},
	}
	if got := Bucket(p); got != BucketAttention {
		t.Errorf("Bucket() = %q, want attention (build still failing, unacknowledged)", got)
	}
	if !failingChecks(p) {
		t.Error("failingChecks() = false, want true (an unacknowledged failing check remains)")
	}
}

// TestSuggest_AcknowledgedCheckExcludedFromFailedList: Suggest's "investigate
// failing check(s)" message names only the UNACKNOWLEDGED failures, so a
// known/triaged check doesn't clutter the one actionable thing left.
func TestSuggest_AcknowledgedCheckExcludedFromFailedList(t *testing.T) {
	p := project.Project{
		Name: "exampleapp", IsPeriodic: true, CheckOK: boolp(false),
		CheckResults: []project.CheckResult{
			{Name: "patch-status", OK: false, Msg: "pending review", Acknowledged: true},
			{Name: "build", OK: false},
		},
	}
	got := Suggest(p)
	if !strings.Contains(got, "build") {
		t.Errorf("Suggest() = %q, missing the unacknowledged failing check %q", got, "build")
	}
	if strings.Contains(got, "patch-status") {
		t.Errorf("Suggest() = %q, should not list the acknowledged check %q", got, "patch-status")
	}
}

// TestAttentionHash_IgnoresAcknowledged: project-level ack is UNCHANGED by
// this feature -- Hash must fold only check name:ok (never Msg or
// Acknowledged), so acking a check never perturbs the whole-project hash
// whole-project ack already relies on.
func TestAttentionHash_IgnoresAcknowledged(t *testing.T) {
	base := project.Project{
		IsPeriodic: true,
		CheckResults: []project.CheckResult{
			{Name: "patch-status", OK: false, Msg: "pending review"},
		},
	}
	acked := project.Project{
		IsPeriodic: true,
		CheckResults: []project.CheckResult{
			{Name: "patch-status", OK: false, Msg: "pending review", Acknowledged: true},
		},
	}
	if Hash(base) != Hash(acked) {
		t.Errorf("Hash should be identical regardless of Acknowledged: base=%s acked=%s", Hash(base), Hash(acked))
	}
}

// --- Stalled-session detection -------------------------------------------

func claudeProj(name string, cs *project.ClaudeStatus) project.Project {
	return project.Project{Name: name, Claude: cs}
}

func TestStalledSession_TruthTable(t *testing.T) {
	now := time.Date(2026, 7, 9, 12, 0, 0, 0, time.UTC)
	ago := func(d time.Duration) time.Time { return now.Add(-d) }

	cases := []struct {
		name string
		cs   *project.ClaudeStatus
		want bool
	}{
		{"nil claude", nil, false},
		{
			"fresh waiting-input is ambient, NOT stalled",
			&project.ClaudeStatus{WaitingInput: true, WaitingSince: ago(5 * time.Minute), LastActivity: ago(5 * time.Minute)},
			false,
		},
		{
			// PARKED: an owned chat waiting for your reply is NOT stalled, no
			// matter how long (the audit's #1 fix -- parked != needs-you).
			"aged owned wait is PARKED, NOT stalled",
			&project.ClaudeStatus{WaitingInput: true, WaitingSince: ago(45 * time.Minute), LastActivity: ago(45 * time.Minute)},
			false,
		},
		{
			"owned wait beyond maxAge is parked, NOT stalled",
			&project.ClaudeStatus{WaitingInput: true, WaitingSince: ago(20 * time.Hour), LastActivity: ago(20 * time.Hour)},
			false,
		},
		{
			// PARKED: the agent spoke last -> ball is in your court -> not stalled.
			"agent spoke last is PARKED, NOT stalled",
			&project.ClaudeStatus{LastRole: "assistant", LastTurnAt: ago(40 * time.Minute), LastActivity: ago(40 * time.Minute)},
			false,
		},
		{
			"agent spoke last, recent, also parked (NOT stalled)",
			&project.ClaudeStatus{LastRole: "assistant", LastTurnAt: ago(20 * time.Minute), LastActivity: ago(20 * time.Minute)},
			false,
		},
		{
			// You spoke, a HAIKU should respond; 20m of silence (> haiku's 15m
			// half-window) is suspicious even though it's under the 30m floor.
			"user spoke last on haiku, model-tiered (shorter) window fires",
			&project.ClaudeStatus{LastRole: "user", LastModel: "claude-haiku-4-5", LastTurnAt: ago(20 * time.Minute), LastActivity: ago(20 * time.Minute)},
			true,
		},
		{
			// Same 20m silence but OPUS legitimately thinks longer (45m window):
			// not yet stalled.
			"user spoke last on opus, model-tiered (longer) window not yet fired",
			&project.ClaudeStatus{LastRole: "user", LastModel: "claude-opus-4-8", LastTurnAt: ago(20 * time.Minute), LastActivity: ago(20 * time.Minute)},
			false,
		},
		{
			"opus does fire once past its longer window",
			&project.ClaudeStatus{LastRole: "user", LastModel: "claude-opus-4-8", LastTurnAt: ago(50 * time.Minute), LastActivity: ago(50 * time.Minute)},
			true,
		},
		{
			"no parsed last-turn is not stalled (no signal)",
			&project.ClaudeStatus{LastActivity: ago(40 * time.Minute)},
			false,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := stalledSession(claudeProj("p", c.cs), now); got != c.want {
				t.Errorf("stalledSession = %v, want %v", got, c.want)
			}
		})
	}
}

func TestStalledSession_InFlightAgentNotStalled(t *testing.T) {
	now := time.Now()
	p := claudeProj("p", &project.ClaudeStatus{
		LastRole: "user", LastModel: "claude-haiku-4-5",
		LastTurnAt: now.Add(-40 * time.Minute), LastActivity: now.Add(-40 * time.Minute),
	})
	// An actively-running agent is making progress, not stalled.
	p.Agent = &project.AgentStatus{Phase: "executing"}
	if stalledSession(p, now) {
		t.Error("a project with an in-flight agent run must not be flagged stalled")
	}
}

func TestStalled_ElevatesToAttentionBucket(t *testing.T) {
	// A genuinely STUCK session (YOU spoke last, the agent went silent past its
	// model window) must reach the attention bucket (so it rides notify/triggers).
	// A PARKED session (agent spoke last) must NOT -- the audit's de-noise fix.
	p := claudeProj("p", &project.ClaudeStatus{
		LastRole: "user", LastModel: "claude-opus-4-8",
		LastTurnAt: time.Now().Add(-50 * time.Minute), LastActivity: time.Now().Add(-50 * time.Minute),
	})
	if got := Bucket(p); got != BucketAttention {
		t.Errorf("Bucket = %q, want attention for a stuck (user-last) session", got)
	}
	parked := claudeProj("p", &project.ClaudeStatus{
		LastRole: "assistant", LastTurnAt: time.Now().Add(-45 * time.Minute), LastActivity: time.Now().Add(-45 * time.Minute),
	})
	if got := Bucket(parked); got == BucketAttention {
		t.Errorf("Bucket = %q, a parked session must NOT be attention", got)
	}
}

func TestStalled_SuggestOwnedVsExternal(t *testing.T) {
	// A STUCK session (user-last) commandem OWNS suggests a nudge; an external
	// one suggests adopt. (Both are user-last now that parked isn't stalled.)
	owned := claudeProj("proj", &project.ClaudeStatus{
		LastRole: "user", LastModel: "claude-opus-4-8", OwnedSession: "sess1",
		LastTurnAt: time.Now().Add(-50 * time.Minute), LastActivity: time.Now().Add(-50 * time.Minute),
	})
	if s := Suggest(owned); !strings.Contains(s, "nudge") {
		t.Errorf("owned suggest = %q, want a nudge hint", s)
	}
	external := claudeProj("proj", &project.ClaudeStatus{
		LastRole: "user", LastModel: "claude-opus-4-8",
		LastTurnAt: time.Now().Add(-50 * time.Minute), LastActivity: time.Now().Add(-50 * time.Minute),
	})
	if s := Suggest(external); !strings.Contains(s, "adopt") {
		t.Errorf("external suggest = %q, want an adopt hint", s)
	}
}

func TestStalled_HashStability(t *testing.T) {
	// A non-stalled project's hash must be byte-identical with the stall code in
	// place (the boolean fold is written only-when-true).
	quiet := project.Project{Name: "p", IsPeriodic: true, CheckOK: boolp(true)}
	quietClaude := project.Project{Name: "p", IsPeriodic: true, CheckOK: boolp(true),
		Claude: &project.ClaudeStatus{LastActivity: time.Now().Add(-5 * time.Minute)}}
	if Hash(quiet) != Hash(quietClaude) {
		t.Error("a non-stalled project's hash changed with a fresh Claude status present")
	}
	// A stalled project folds in "stalled" so its hash differs from the same
	// project not-yet-stalled, and an ack auto-invalidates when it un-stalls.
	stalled := claudeProj("p", &project.ClaudeStatus{
		LastRole: "user", LastModel: "claude-opus-4-8",
		LastTurnAt: time.Now().Add(-50 * time.Minute), LastActivity: time.Now().Add(-50 * time.Minute),
	})
	unstalled := claudeProj("p", &project.ClaudeStatus{ // parked (agent last) -> not stalled
		LastRole: "assistant", LastTurnAt: time.Now().Add(-50 * time.Minute), LastActivity: time.Now().Add(-50 * time.Minute),
	})
	if Hash(stalled) == Hash(unstalled) {
		t.Error("stalled and un-stalled hashes must differ (ack auto-invalidation)")
	}
}
