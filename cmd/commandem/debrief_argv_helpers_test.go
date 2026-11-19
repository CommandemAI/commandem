package main

import (
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/registry"
)

func debriefNow() time.Time { return time.Date(2026, 11, 4, 12, 0, 0, 0, time.UTC) }

func debriefRun(ref string) *agents.AgentRun {
	return &agents.AgentRun{RunID: "r1", Project: "Demo", Task: "t", Phase: agents.Done, MissionRef: ref}
}

func debriefMissions() []registry.Mission {
	return []registry.Mission{{Id: "m-aaaaaaaa", Title: "T", Status: "now"}}
}
