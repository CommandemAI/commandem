package squadron

import (
	"testing"
	"time"
)

// Roadmap m-d881024a task 20, option (2) (Admiral, 2026-12-09): sub-agents a
// chat starts keep enrolling so parallel work shows on the Bridge, but an
// in-process sub-agent must never hold the squadron's auto-close open.
// Evidence: sq-772945f9 (2026-11-30) enrolled 12 unrelated Admiral sub-agents
// whose silence kept auto-close from ever firing.
func TestInProcessSubagentNeverHoldsAutoCloseOpen(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	s := New("t", "Proj", now)
	if _, err := s.Join(JoinInput{ID: "builder", Agent: "claude"}, now); err != nil {
		t.Fatal(err)
	}
	if err := s.Leave("builder", true, "landed", now); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Join(JoinInput{ID: "subagent-a", Role: "sub-agent", Agent: "claude",
		InProcess: true, EnrolledBy: "dispatch", Status: StatusRunning}, now); err != nil {
		t.Fatal(err)
	}
	if !s.MayAutoClose() {
		t.Fatal("a running in-process sub-agent kept MayAutoClose false")
	}
	ok, blockers := deriveAutoClose(s, func(Member) string { return "" })
	if !ok || len(blockers) != 0 {
		t.Fatalf("a running in-process sub-agent blocked auto-close: %+v", blockers)
	}

	// Control: an ordinary running member still holds it open, so the
	// check above is not vacuous.
	if _, err := s.Join(JoinInput{ID: "lane-b", Agent: "claude", Status: StatusRunning}, now); err != nil {
		t.Fatal(err)
	}
	if s.MayAutoClose() {
		t.Fatal("an ordinary running member no longer holds auto-close open")
	}
	if ok, _ := deriveAutoClose(s, func(Member) string { return "" }); ok {
		t.Fatal("deriveAutoClose ignored an ordinary running member")
	}
}
