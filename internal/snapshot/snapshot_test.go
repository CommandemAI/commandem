package snapshot

import (
	"testing"

	"github.com/example-org/private-repo/internal/monitor"
	"github.com/example-org/private-repo/internal/project"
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

// B2: the fan-out merge must fold each source's data onto the RIGHT
// project (keyed by working_dir) and leave a project with no data for a
// source degraded (nil/false), never crash or cross-wire. This is the
// load-bearing property of the pipeline's nine consumers.
func TestMergeSourceData(t *testing.T) {
	s := &Snapshot{
		Projects: []project.Project{
			{Name: "A", WorkingDir: "/a"},
			{Name: "B", WorkingDir: "/b"},
			{Name: "C", WorkingDir: "/c"}, // no source data at all
		},
		GitData:    map[string]project.GitStatus{"/a": {Branch: "main"}},
		GHData:     map[string]project.GHStatus{"/b": {AwaitingMyReview: 2}},
		ClaudeData: map[string]project.ClaudeStatus{"/a": {SessionCount: 3}},
		VSCodeData: map[string]bool{"/b": true},
	}
	s.mergeSourceData()

	// A got git + claude (its working_dir), NOT gh/vscode (B's).
	if s.Projects[0].Git == nil || s.Projects[0].Git.Branch != "main" {
		t.Errorf("A.Git not merged: %+v", s.Projects[0].Git)
	}
	if s.Projects[0].Claude == nil || s.Projects[0].Claude.SessionCount != 3 {
		t.Error("A.Claude not merged")
	}
	if s.Projects[0].GH != nil || s.Projects[0].VSCodeOpen {
		t.Error("A picked up B's gh/vscode data (cross-wired by something other than working_dir)")
	}
	// B got gh + vscode, not git/claude.
	if s.Projects[1].GH == nil || s.Projects[1].GH.AwaitingMyReview != 2 {
		t.Error("B.GH not merged")
	}
	if !s.Projects[1].VSCodeOpen {
		t.Error("B.VSCodeOpen not set")
	}
	if s.Projects[1].Git != nil {
		t.Error("B picked up A's git data")
	}
	// C had no data from any source: every source field stays zero --
	// degraded, not a crash.
	c := s.Projects[2]
	if c.Git != nil || c.GH != nil || c.Claude != nil || c.VSCodeOpen {
		t.Errorf("C with no source data should keep nil/false fields: %+v", c)
	}
}

// A missing source map (one source returned nothing -- the partial-fan-out
// case) must merge cleanly as "no data", never panic on a nil map read.
func TestMergeSourceDataNilMaps(t *testing.T) {
	s := &Snapshot{
		Projects: []project.Project{{Name: "A", WorkingDir: "/a"}},
		// All source maps nil (every augmentation source failed/empty).
	}
	s.mergeSourceData() // must not panic
	if s.Projects[0].Git != nil || s.Projects[0].VSCodeOpen {
		t.Error("nil source maps should leave fields zero")
	}
}
