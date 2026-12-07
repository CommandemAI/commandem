package agents

import (
	"context"
	"io"
	"strings"
	"sync"
	"testing"
	"time"
)

type lockedBuf struct {
	mu sync.Mutex
	sb strings.Builder
}

func (b *lockedBuf) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.sb.Write(p)
}
func (b *lockedBuf) results() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return strings.Count(b.sb.String(), `"event":"result"`)
}

// Lane-stall hypothesis (Mission 1328): a note written to a resume-per-turn
// lane while it is IDLE must start a turn. The pipe stays open (the live app
// shape), so a turn can only start from the idle loop, never from EOF.
func TestIdleNoteStartsExactlyOneTurn(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	f := &fakeAgent{}
	pr, pw := io.Pipe()
	out := &lockedBuf{}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- ChatViaAgent(ctx, f, ChatOpts{Project: "p-idle", WorkingDir: t.TempDir()}, pr, out) }()
	wait := func(n int) {
		t.Helper()
		for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
			if out.results() >= n {
				return
			}
		}
		t.Fatalf("waited for %d results, have %d (the idle note never started a turn)", n, out.results())
	}
	_, _ = pw.Write([]byte("{\"text\":\"first\"}\n"))
	wait(1)
	time.Sleep(500 * time.Millisecond) // the lane is now idle
	_, _ = pw.Write([]byte("{\"text\":\"a note\"}\n"))
	wait(2)
	time.Sleep(300 * time.Millisecond)
	if n := out.results(); n != 2 {
		t.Fatalf("results = %d, want exactly 2", n)
	}
	if len(f.seenResume) != 2 {
		t.Fatalf("turns = %d, want 2", len(f.seenResume))
	}
	_ = pw.Close()
	<-done
}
