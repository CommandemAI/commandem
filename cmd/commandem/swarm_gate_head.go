package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/squadron"
	"github.com/CommandemAI/commandem/internal/worktree"
)

// observeGateHead watches the existing gate without rerunning it or changing
// its result. A pass rejected by the guard must never call the recorder.
func (l *swarmLaunch) observeGateHead(ctx context.Context, run *agents.AgentRun, w *worktree.Worktree, command string) func(error) {
	if l == nil || run == nil || run.SwarmWorker == "" {
		return func(error) {}
	}
	l.teamMu.Lock()
	id := l.teams[run.Project]
	l.teamMu.Unlock()
	if id == "" {
		return func(error) {}
	}
	readCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	before, captureErr := squadron.CaptureGateHead(readCtx, w.Dir, w.Branch)
	cancel()
	return func(gateErr error) {
		err := captureErr
		if err == nil {
			writeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			err = squadron.Open().RecordGateHead(writeCtx, id, run.SwarmWorker, run.RunID, w.Dir, w.Repo, command, before, gateErr, time.Now())
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: squadron %s: %s gate head was not recorded: %v\n", id, run.SwarmWorker, err)
		}
	}
}
