package main

import (
	"testing"

	"github.com/CommandemAI/commandem/internal/agents"
)

func TestFilterFleetAttention(t *testing.T) {
	runs := []*agents.AgentRun{
		{RunID: "vps:1", Node: "vps", Project: "api", Phase: agents.Failed, Err: "boom"},
		{RunID: "vps:2", Node: "vps", Project: "web", Phase: agents.AwaitingApproval},
		{RunID: "vps:3", Node: "vps", Project: "cli", Phase: agents.Planned},
		{RunID: "vps:4", Node: "vps", Project: "svc", Phase: agents.Running}, // dropped
		{RunID: "vps:5", Node: "vps", Project: "lib", Phase: agents.Done},    // dropped
		{RunID: "vps:6", Node: "vps", Project: "app", Phase: agents.Queued},  // dropped
		nil, // tolerated
	}
	got := filterFleetAttention(runs)
	if len(got) != 3 {
		t.Fatalf("want 3 attention items, got %d: %+v", len(got), got)
	}
	byRun := map[string]fleetAttnItem{}
	for _, f := range got {
		byRun[f.Run] = f
	}
	if byRun["vps:1"].Reason != "failed" {
		t.Errorf("failed run reason = %q, want failed", byRun["vps:1"].Reason)
	}
	if byRun["vps:1"].Err != "boom" {
		t.Errorf("failed run should carry err, got %q", byRun["vps:1"].Err)
	}
	if byRun["vps:2"].Reason != "awaiting approval" {
		t.Errorf("awaiting run reason = %q", byRun["vps:2"].Reason)
	}
	if byRun["vps:3"].Reason != "awaiting approval" {
		t.Errorf("planned run should read as awaiting approval, got %q", byRun["vps:3"].Reason)
	}
}

func TestFilterFleetAttentionEmpty(t *testing.T) {
	if got := filterFleetAttention(nil); got != nil {
		t.Errorf("nil runs -> nil, got %+v", got)
	}
}
