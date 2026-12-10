package admiral

import (
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/rules"
)

func TestIdleLaneSlotRequesterStillLetsUnrelatedLaneAlert(t *testing.T) {
	now := time.Now()
	end := now.Add(-time.Hour).Format(time.RFC3339)
	project, birth, provider := "Fixture", "process birth", "claude"
	working, idle := "claude@working", "claude@idle"
	workingSession, idleSession := "working-session", "idle-session"
	pid := int64(123)
	lane := chatlanes.Entry{Project: &project, Agent: &provider, PID: &pid, Lstart: &birth, State: chatlanes.StateIdle, LastTurnEnd: &end}
	first, second := lane, lane
	first.Address, first.SessionID = &working, &workingSession
	second.Address, second.SessionID = &idle, &idleSession
	candidates := IdleLanes([]chatlanes.Entry{first, second}, nil, map[string]bool{working: true},
		func(int, string) bool { return true }, func(l chatlanes.Entry) string { return *l.Address },
		func(project string) string { return project })
	alerts := rules.IdleLaneTriggers(now, 10, candidates, []rules.AdmReadyWork{{Project: project, Count: 1, Top: "Fixture task"}})
	if len(alerts) != 1 || !strings.Contains(alerts[0].Evidence, idle) {
		t.Fatalf("only the lane without a slot requester should alert, got %+v", alerts)
	}
}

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
