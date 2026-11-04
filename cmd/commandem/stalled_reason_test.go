package main

import (
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/project"
	"github.com/CommandemAI/commandem/internal/snapshot"
)

// A stalled row must say why it reads as stalled, from the detector's own
// state: "you spoke last, agent silent" is reason_kind agent_silent.
func TestCollectStalledCarriesReason(t *testing.T) {
	now := time.Now()
	snap := &snapshot.Snapshot{Projects: []project.Project{{
		Name: "alpha",
		Claude: &project.ClaudeStatus{
			LastRole: "user", LastTurnAt: now.Add(-90 * time.Minute), LastActivity: now.Add(-90 * time.Minute),
		},
	}}}
	st := &State{Acked: map[string]AckEntry{}, Snoozed: map[string]SnoozeEntry{}}
	rows := collectStalled(snap, st, now)
	if len(rows) != 1 {
		t.Fatalf("rows = %d, want 1", len(rows))
	}
	if rows[0].ReasonKind != "agent_silent" || rows[0].Reason == "" {
		t.Errorf("reason = %q kind = %q", rows[0].Reason, rows[0].ReasonKind)
	}
}
