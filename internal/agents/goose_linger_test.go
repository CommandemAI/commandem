package agents

import (
	"context"
	"os/exec"
	"testing"
	"time"
)

// gooseLingerAgent models goose 1.57: the turn's complete line arrives, the
// main process exits, but a helper inherits stdout and keeps the pipe open.
type gooseLingerAgent struct{}

func (gooseLingerAgent) Name() string { return "goose" }
func (gooseLingerAgent) Command(ctx context.Context, dir, sid, prompt, model, mode, effort string) *exec.Cmd {
	return exec.CommandContext(ctx, "/bin/sh", "-c", "echo DONE; sleep 30 & exit 0")
}
func (gooseLingerAgent) MapEvent(line []byte, now time.Time) ([]ChatEvent, string) {
	if string(line) == "DONE" {
		return []ChatEvent{{Event: "result", Text: "ok"}}, "sess-1"
	}
	return nil, ""
}

func TestGooseTurnCompletesWhenHelperHoldsStdoutOpen(t *testing.T) {
	old := turnLingerGraceForGoose
	turnLingerGraceForGoose = 300 * time.Millisecond
	defer func() { turnLingerGraceForGoose = old }()
	done := make(chan error, 1)
	var got []ChatEvent
	go func() {
		cmd := gooseLingerAgent{}.Command(t.Context(), t.TempDir(), "", "", "", "", "")
		_, err := runResumePerTurnCmd(t.Context(), gooseLingerAgent{}, cmd, "", func(e ChatEvent) { got = append(got, e) })
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("turn error: %v", err)
		}
		if len(got) == 0 || got[len(got)-1].Event != "result" {
			t.Fatalf("no result event: %+v", got)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("turn did not complete: a lingering helper holds stdout open")
	}
}

func TestGooseSessionNamesAreUniqueWithinOneSecond(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 50; i++ {
		n := gooseSessionName()
		if seen[n] {
			t.Fatalf("duplicate goose session name %q", n)
		}
		seen[n] = true
	}
}
