package admiral

import (
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/chatlanes"
)

func TestIdleLanesPrefersVerifiedBusyDuplicate(t *testing.T) {
	project, birth, session := "fixture", "recorded process birth", "fixture-session"
	agent, otherAgent, otherProject := "claude", "codex", "unrelated-project"
	otherSession := "unrelated-session"
	end := time.Now().Add(-time.Hour).Format(time.RFC3339)
	pid, otherPID := int64(123), int64(456)
	idle := chatlanes.Entry{Project: &project, Agent: &agent, SessionID: &session, PID: &pid, Lstart: &birth, State: chatlanes.StateIdle, LastTurnEnd: &end}
	busy := idle
	busy.State = chatlanes.StateBusy
	names := func(chatlanes.Entry) string { return "fixture" }
	baseOf := func(project string) string { return project }
	for _, tc := range []struct {
		name    string
		session *string
		agent   *string
		project *string
		pid     *int64
		want    int
	}{
		{"same verified session", &session, &agent, &project, &pid, 0},
		{"unverified duplicate", &session, &agent, &project, &otherPID, 1},
		{"different verified session", &otherSession, &agent, &project, &pid, 1},
		{"same label from a different provider", &session, &otherAgent, &project, &pid, 1},
		{"same label from a different project", &session, &agent, &otherProject, &pid, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			row := busy
			row.SessionID, row.Agent, row.Project, row.PID = tc.session, tc.agent, tc.project, tc.pid
			got := IdleLanes([]chatlanes.Entry{idle, row}, nil, nil, func(pid int, start string) bool {
				return pid == 123 && start == birth
			}, names, baseOf)
			if len(got) != tc.want {
				t.Fatalf("idle lanes = %d, want %d", len(got), tc.want)
			}
		})
	}
}
