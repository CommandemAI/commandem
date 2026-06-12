package snapshot

import (
	"testing"

	"github.com/example-org/private-repo/internal/monitor"
)

// --- latencyFromHistory ---

func TestLatencyFromHistory_Empty(t *testing.T) {
	ps := monitor.ProjectState{
		History: nil,
	}
	got := latencyFromHistory(ps)
	if got != 0 {
		t.Errorf("latencyFromHistory(empty) = %d, want 0", got)
	}
}

func TestLatencyFromHistory_Single(t *testing.T) {
	ps := monitor.ProjectState{
		History: []monitor.HistoryEntry{
			{Status: monitor.StatusUp, Latency: 42},
		},
	}
	got := latencyFromHistory(ps)
	if got != 42 {
		t.Errorf("latencyFromHistory(single) = %d, want 42", got)
	}
}

func TestLatencyFromHistory_Multiple(t *testing.T) {
	ps := monitor.ProjectState{
		History: []monitor.HistoryEntry{
			{Status: monitor.StatusUp, Latency: 100},
			{Status: monitor.StatusUp, Latency: 200},
			{Status: monitor.StatusDown, Latency: 350},
		},
	}
	got := latencyFromHistory(ps)
	if got != 350 {
		t.Errorf("latencyFromHistory(multiple) = %d, want 350 (most recent)", got)
	}
}
