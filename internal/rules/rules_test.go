package rules

import (
	"strings"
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

	// POLARIS_FOCUS_WINDOW widens/narrows the window; invalid falls back.
	old := cl(45 * time.Minute) // outside the 30m default
	if Focus(old, now) {
		t.Fatal("45m should be outside the default 30m window")
	}
	t.Setenv("POLARIS_FOCUS_WINDOW", "2h")
	if !Focus(old, now) {
		t.Error("45m should be inside an overridden 2h window")
	}
	t.Setenv("POLARIS_FOCUS_WINDOW", "nonsense")
	if Focus(old, now) {
		t.Error("invalid POLARIS_FOCUS_WINDOW must fall back to the 30m default")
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
	if !strings.Contains(got, "polaris monitor --history api-server") {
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

func TestBucketRuntimePhases(t *testing.T) {
	mk := func(ph string) project.Project {
		return project.Project{Name: "P", Agent: &project.AgentStatus{Phase: ph, Task: "t"}}
	}
	cases := map[string]string{
		"awaiting-approval": "attention", // needs the human approve
		"killed":            "attention", // review the partial diff
		"queued":            "active",    // in motion, not actionable
		"planning":          "active",
		"executing":         "active",
		"done":              "quiet", // terminal, like executed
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
	if s := Suggest(mk("killed")); s == "" {
		t.Error("killed must yield a review suggestion")
	}
}
