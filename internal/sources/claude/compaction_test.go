package claude

import (
	"os"
	"path/filepath"
	"testing"
)

// writeTranscript writes lines to a temp .jsonl and returns its path.
func writeTranscript(t *testing.T, lines []string) string {
	t.Helper()
	dir := t.TempDir()
	p := filepath.Join(dir, "sess.jsonl")
	var buf string
	for _, l := range lines {
		buf += l + "\n"
	}
	if err := os.WriteFile(p, []byte(buf), 0o644); err != nil {
		t.Fatalf("write transcript: %v", err)
	}
	return p
}

func texts(turns []Turn) []string {
	out := make([]string, len(turns))
	for i, tn := range turns {
		out[i] = tn.Text
	}
	return out
}

// A compacted session: the dropped window is the pre-boundary turns claude did
// NOT preserve. The preserved turn and the post-boundary turn are excluded, and
// the injected isCompactSummary line is never treated as conversation.
func TestDroppedTurnsBasic(t *testing.T) {
	p := writeTranscript(t, []string{
		`{"type":"user","uuid":"a","timestamp":"2026-07-07T10:00:00Z","message":{"role":"user","content":"first question"}}`,
		`{"type":"assistant","uuid":"b","timestamp":"2026-07-07T10:00:01Z","message":{"role":"assistant","content":"first answer"}}`,
		`{"type":"user","uuid":"c","timestamp":"2026-07-07T10:00:02Z","message":{"role":"user","content":"kept question"}}`,
		`{"type":"system","subtype":"compact_boundary","timestamp":"2026-07-07T10:00:03Z","compactMetadata":{"trigger":"auto","preTokens":1000,"postTokens":100,"preservedMessages":{"uuids":["c"]}}}`,
		`{"type":"user","isCompactSummary":true,"uuid":"s","timestamp":"2026-07-07T10:00:03Z","message":{"role":"user","content":"[summary of prior context]"}}`,
		`{"type":"user","uuid":"d","timestamp":"2026-07-07T10:00:04Z","message":{"role":"user","content":"post compaction"}}`,
	})

	dropped, comp, err := DroppedTurns(p)
	if err != nil {
		t.Fatalf("DroppedTurns: %v", err)
	}
	if comp == nil {
		t.Fatal("expected a compaction, got nil")
	}
	if comp.Trigger != "auto" || comp.PreTokens != 1000 || comp.PostTokens != 100 {
		t.Errorf("metadata = %+v, want auto/1000/100", comp)
	}
	got := texts(dropped)
	want := []string{"first question", "first answer"} // c preserved, d post-boundary, s summary
	if len(got) != len(want) {
		t.Fatalf("dropped = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("dropped[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

// A session that never compacted yields no dropped window (nil, nil).
func TestDroppedTurnsNeverCompacted(t *testing.T) {
	p := writeTranscript(t, []string{
		`{"type":"user","uuid":"a","timestamp":"2026-07-07T10:00:00Z","message":{"role":"user","content":"hi"}}`,
		`{"type":"assistant","uuid":"b","timestamp":"2026-07-07T10:00:01Z","message":{"role":"assistant","content":"hello"}}`,
	})
	dropped, comp, err := DroppedTurns(p)
	if err != nil {
		t.Fatalf("DroppedTurns: %v", err)
	}
	if comp != nil || dropped != nil {
		t.Errorf("expected no compaction, got comp=%v dropped=%v", comp, dropped)
	}
}

// With TWO compactions, only the LAST one's window is distilled (turns since the
// previous boundary), so an earlier boundary's already-handled drops don't
// reappear.
func TestDroppedTurnsMultipleBoundariesUsesLastWindow(t *testing.T) {
	p := writeTranscript(t, []string{
		`{"type":"user","uuid":"a","timestamp":"2026-07-07T10:00:00Z","message":{"role":"user","content":"old dropped"}}`,
		`{"type":"system","subtype":"compact_boundary","timestamp":"2026-07-07T10:00:01Z","compactMetadata":{"trigger":"auto","preTokens":900,"postTokens":50,"preservedMessages":{"uuids":[]}}}`,
		`{"type":"assistant","uuid":"b","timestamp":"2026-07-07T10:00:02Z","message":{"role":"assistant","content":"between boundaries dropped"}}`,
		`{"type":"user","uuid":"c","timestamp":"2026-07-07T10:00:03Z","message":{"role":"user","content":"between kept"}}`,
		`{"type":"system","subtype":"compact_boundary","timestamp":"2026-07-07T10:00:04Z","compactMetadata":{"trigger":"manual","preTokens":800,"postTokens":40,"preservedMessages":{"uuids":["c"]}}}`,
	})
	dropped, comp, err := DroppedTurns(p)
	if err != nil {
		t.Fatalf("DroppedTurns: %v", err)
	}
	if comp == nil || comp.Trigger != "manual" {
		t.Fatalf("expected the last (manual) compaction, got %+v", comp)
	}
	got := texts(dropped)
	// Only the window since the previous boundary: b (dropped), c (preserved).
	// "old dropped" belongs to the earlier boundary and must NOT reappear.
	want := []string{"between boundaries dropped"}
	if len(got) != len(want) || got[0] != want[0] {
		t.Errorf("dropped = %v, want %v", got, want)
	}
}
