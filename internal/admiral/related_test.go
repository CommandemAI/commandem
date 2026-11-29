package admiral

import (
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/memory"
)

// A T7 wake cites a past note about the same trigger and squadron (the
// 2026-11-28 wake 29 lesson: a coordinator waiting on a working builder is not
// silent). The lookup is deterministic term overlap; an unrelated note stays out.
func TestWakeCitesRelatedPastNotes(t *testing.T) {
	r := newRig(t)
	if _, err := memory.Add(memory.Entry{Project: "Commandem", Kind: "lesson",
		Text:      "T7 coordinator silent wake 29 on Plan speed squadron was a false alarm: the coordinator was waiting on a builder",
		CreatedAt: time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)}); err != nil {
		t.Fatal(err)
	}
	if _, err := memory.Add(memory.Entry{Project: "Commandem", Kind: "fix", Text: "snapshot harness steals window focus"}); err != nil {
		t.Fatal(err)
	}
	e := Escalation{ID: "T7:squadron:sq-1/coordinator", Trigger: "T7", Project: "Commandem",
		Subject: "Plan speed, release check", Evidence: "coordinator silent 29m"}
	got := RelatedNotes(e, 2)
	if len(got) != 1 || !strings.Contains(got[0].Text, "wake 29") {
		t.Fatalf("T7 wake must cite the seeded note and only it: %+v", got)
	}
	// Ordinary wake text carries the citation.
	text := WakesText([]WakeRecord{{Seq: 1, At: r.clock, Escalations: []Escalation{e}, Related: map[string][]RelatedNote{e.ID: got}}})
	if !strings.Contains(text, "related note") || !strings.Contains(text, "wake 29") {
		t.Fatalf("wake text lacks the related note:\n%s", text)
	}
}

// The wake record written by a tick carries the related note, and a wake with
// no match stays exactly as before (no related key).
func TestTickRecordsRelatedNoteOnWake(t *testing.T) {
	r := newRig(t)
	if _, err := memory.Add(memory.Entry{Project: "Commandem", Kind: "lesson",
		Text: "T1 queue paused after three failures on sq-a: fix the failing gate before resuming"}); err != nil {
		t.Fatal(err)
	}
	r.paused["sq-a"] = true
	res := r.tick()
	if res.Wake == nil || len(res.Wake.Related) != 1 {
		t.Fatalf("the T1 wake must carry the seeded note: %+v", res.Wake)
	}
	ws, err := ReadWakes(r.w.Dir, 0)
	if err != nil || len(ws) != 1 || len(ws[0].Related) != 1 {
		t.Fatalf("the persisted wake lost the note: %+v %v", ws, err)
	}
}
