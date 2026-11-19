package telemetry

import (
	"testing"

	"github.com/CommandemAI/commandem/internal/sessiontrace"
)

func ev(kind, role, tool, detail string, isErr bool, durMS int64) sessiontrace.Event {
	return sessiontrace.Event{Kind: kind, Role: role, Tool: tool, Detail: detail, IsError: isErr, DurMS: durMS}
}

// A two-turn run: turn 1 reads + edits a file cleanly; turn 2 re-edits the same
// file (loop signal) and hits a tool error. The per-turn cumulative snapshots
// must reflect exactly that, with no look-ahead.
func TestExtractTwoTurns(t *testing.T) {
	tr := sessiontrace.Trace{
		SessionID: "sess-1",
		Events: []sessiontrace.Event{
			ev("prompt", "user", "", "", false, 0),
			ev("tool", "assistant", "Read", "a.go", false, 100),
			ev("tool", "assistant", "Edit", "a.go", false, 200),
			ev("prompt", "user", "", "", false, 0),
			ev("tool", "assistant", "Edit", "a.go", false, 150),   // repeat edit of a.go
			ev("tool", "assistant", "Bash", "go test", true, 500), // an error
		},
	}
	rows := Extract(tr)
	if len(rows) != 2 {
		t.Fatalf("want 2 turn rows, got %d", len(rows))
	}

	r1 := rows[0]
	if r1.TurnIdx != 1 || r1.ToolCallsCum != 2 || r1.ToolErrorsCum != 0 {
		t.Errorf("turn 1 = %+v", r1)
	}
	if r1.DistinctFiles != 1 || r1.RepeatEditsCum != 0 || r1.ErrorRate != 0 {
		t.Errorf("turn 1 files/repeat/rate = %+v", r1)
	}
	if r1.ElapsedMsCum != 300 {
		t.Errorf("turn 1 elapsed = %d, want 300", r1.ElapsedMsCum)
	}

	r2 := rows[1]
	if r2.TurnIdx != 2 || r2.ToolCallsCum != 4 || r2.ToolErrorsCum != 1 {
		t.Errorf("turn 2 = %+v", r2)
	}
	if r2.RepeatEditsCum != 1 {
		t.Errorf("turn 2 should record 1 repeat-edit of a.go, got %d", r2.RepeatEditsCum)
	}
	if r2.DistinctTools != 3 { // Read, Edit, Bash
		t.Errorf("turn 2 distinct tools = %d, want 3", r2.DistinctTools)
	}
	if r2.ToolCallsThisTurn != 2 || r2.ToolErrorsThisTurn != 1 {
		t.Errorf("turn 2 this-turn counts = %+v", r2)
	}
	if r2.ErrorRate <= 0.24 || r2.ErrorRate >= 0.26 { // 1/4
		t.Errorf("turn 2 error rate = %.3f, want ~0.25", r2.ErrorRate)
	}
}

func TestExtractNoToolsNoRows(t *testing.T) {
	tr := sessiontrace.Trace{SessionID: "s", Events: []sessiontrace.Event{
		ev("prompt", "user", "", "", false, 0),
	}}
	// A turn with a prompt but no tools still emits one row (the turn happened),
	// with zero tool activity -- a real signal (a run that stalls without acting).
	rows := Extract(tr)
	if len(rows) != 1 || rows[0].ToolCallsCum != 0 {
		t.Fatalf("prompt-only turn should emit one zero-activity row, got %+v", rows)
	}
	if _, ok := Last(rows); !ok {
		t.Error("Last should report ok on a non-empty run")
	}
	if _, ok := Last(nil); ok {
		t.Error("Last(nil) must report not-ok")
	}
}

func TestExtractEmpty(t *testing.T) {
	if rows := Extract(sessiontrace.Trace{SessionID: "x"}); len(rows) != 0 {
		t.Errorf("an empty trace yields no rows, got %d", len(rows))
	}
}
