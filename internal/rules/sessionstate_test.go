package rules

import (
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/project"
)

// TestSessionStateIdleAfterReply pins the three-valued state over a fixture.
// It exists because the OLD boolean had exactly one blind spot -- the agent
// spoke last and nothing moved -- and that is the case auto-continue targets,
// so a regression here silently re-blinds the loop.
func TestSessionStateIdleAfterReply(t *testing.T) {
	now := time.Date(2026, 9, 23, 12, 0, 0, 0, time.UTC)
	// Well past the widest tiered window, well inside stallMaxAge.
	idle := now.Add(-4 * time.Hour)

	base := func() *project.ClaudeStatus {
		return &project.ClaudeStatus{
			LastRole:          "assistant",
			LastTurnAt:        idle,
			LastModel:         "claude-sonnet-5",
			OwnedSession:      "sess-1",
			StandingGoal:      "make the policy tests pass",
			LastAssistantTail: "I updated the matcher and re-ran the package.",
		}
	}

	cases := []struct {
		name  string
		mut   func(*project.ClaudeStatus)
		inRun bool
		want  string
	}{
		{name: "agent finished a step and nothing moved", want: StateIdleAfterReply},
		{
			name: "you spoke last and the agent went silent",
			mut:  func(c *project.ClaudeStatus) { c.LastRole = "user" },
			want: StateWaitingOnAgent,
		},
		{
			name: "the agent asked YOU something",
			mut:  func(c *project.ClaudeStatus) { c.LastAssistantTail = "Should I bump the major version?" },
			want: StateParked,
		},
		{
			name: "the agent offered options",
			mut: func(c *project.ClaudeStatus) {
				c.LastAssistantTail = "Pick one:\n\n```options\nAdd tests\nRefactor\n```"
			},
			want: StateParked,
		},
		{
			name: "the agent declared it finished",
			mut:  func(c *project.ClaudeStatus) { c.LastAssistantTail = "All tests pass. There is nothing else to do." },
			want: StateParked,
		},
		{
			name: "no standing goal to continue toward",
			mut:  func(c *project.ClaudeStatus) { c.StandingGoal = "" },
			want: StateParked,
		},
		{
			name: "tail never stamped (absent evidence, not weak evidence)",
			mut:  func(c *project.ClaudeStatus) { c.LastAssistantTail = "" },
			want: StateParked,
		},
		{
			name: "still inside the tiered window",
			mut:  func(c *project.ClaudeStatus) { c.LastTurnAt = now.Add(-1 * time.Minute) },
			want: StateParked,
		},
		{
			name: "quiet longer than stallMaxAge",
			mut:  func(c *project.ClaudeStatus) { c.LastTurnAt = now.Add(-24 * time.Hour) },
			want: StateParked,
		},
		{
			name:  "a run is in flight",
			inRun: true,
			want:  StateParked,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := base()
			if tc.mut != nil {
				tc.mut(c)
			}
			p := project.Project{Name: "demo", Claude: c}
			if tc.inRun {
				p.Agent = &project.AgentStatus{Phase: string(agents.Running)}
			}
			if got := SessionState(p, now); got != tc.want {
				t.Fatalf("SessionState = %q, want %q", got, tc.want)
			}
		})
	}

	if SessionState(project.Project{Name: "no-claude"}, now) != StateParked {
		t.Fatal("a project with no claude session must be parked")
	}
}

// TestIdleAfterReplyUrgencyBelowWaiting pins the design's ordering: the agent's
// silence after finishing a step needs a NUDGE, while your unanswered message
// needs the agent itself, so idle_after_reply must rank below waiting_on_agent.
func TestIdleAfterReplyUrgencyBelowWaiting(t *testing.T) {
	now := time.Now()
	idle := now.Add(-4 * time.Hour)
	waiting := project.Project{Name: "w", Claude: &project.ClaudeStatus{
		LastRole: "user", LastTurnAt: idle, LastModel: "claude-sonnet-5", OwnedSession: "s",
	}}
	after := project.Project{Name: "i", Claude: &project.ClaudeStatus{
		LastRole: "assistant", LastTurnAt: idle, LastModel: "claude-sonnet-5", OwnedSession: "s",
		StandingGoal: "finish the migration", LastAssistantTail: "I moved the first three call sites over.",
	}}
	if got := SessionState(waiting, now); got != StateWaitingOnAgent {
		t.Fatalf("fixture drift: waiting project is %q", got)
	}
	if got := SessionState(after, now); got != StateIdleAfterReply {
		t.Fatalf("fixture drift: idle project is %q", got)
	}
	asked := after
	asked.Claude = &project.ClaudeStatus{}
	*asked.Claude = *after.Claude
	asked.Claude.LastAssistantTail = "Should I bump the major version?"
	uw, ua := Urgency(waiting), Urgency(asked)
	if !(ua < uw) {
		t.Fatalf("an ask urgency %d must sit below waiting_on_agent %d", ua, uw)
	}
	// A finished reply that asks nothing is a quiet "your turn", not attention.
	if Bucket(after) != BucketActive {
		t.Fatalf("idle_after_reply is Active, got %q", Bucket(after))
	}
}
