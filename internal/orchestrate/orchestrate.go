// Package orchestrate is commandem's DELIBERATE, BOUNDED parallel fan-out: when a
// goal genuinely decomposes into independent sub-tasks, you invoke it to run
// them concurrently instead of grinding through them serially. It is explicitly
// NOT an always-on agent swarm -- it is a one-shot, user-invoked, capped fan-out
// that holds every autopilot guardrail:
//
//   - BOUNDED: at most Fanout sub-tasks run at once (a hard cap, never
//     unbounded); the kill switch (ShouldStop) halts further launches.
//   - ISOLATED: the caller runs each sub-task in its own git worktree, so
//     parallel agents never touch each other's files or your live tree.
//   - GUARDED: each sub-task is an ordinary autopilot run -- same
//     RiskyToolDenylist floor, same per-run turn/budget caps, same receipts.
//
// The loop is pure: the actual agent execution is injected via RunFunc, so the
// concurrency + stop + ordering logic is unit-tested without spawning claude
// (the same design as internal/autopilot).
package orchestrate

import (
	"context"
	"sync"
)

const defaultFanout = 3

// SubTask is one independent unit of work.
type SubTask struct {
	ID   int
	Task string
}

// SubResult is one sub-task's outcome (mirrors the fields of an autopilot
// Outcome plus the worktree branch the changes landed on).
type SubResult struct {
	ID       int     `json:"id"`
	Task     string  `json:"task"`
	Reason   string  `json:"reason"` // autopilot stop reason, or "skipped" / "error"
	Turns    int     `json:"turns"`
	CostUSD  float64 `json:"cost_usd"`
	Branch   string  `json:"branch,omitempty"`
	DiffStat string  `json:"diffstat,omitempty"`
	Skipped  bool    `json:"skipped,omitempty"`
	Err      string  `json:"error,omitempty"`
	Note     string  `json:"note,omitempty"` // non-fatal warning (e.g. a kept worktree)
	// Graded is the post-run verdict of the project's check_command run against
	// the worktree BEFORE teardown (phase 383): "pass" | "fail" | "" (skipped:
	// no check_command, or an empty/no-change branch). The fan-out lesson
	// (2026-09-05) was that a receipt can read "error $0" while the branch holds
	// a clean, buildable 400-line diff -- so review must start from the branch's
	// real state, not the run's stop reason. GradeDetail is a short output tail.
	Graded      string `json:"graded,omitempty"`
	GradeDetail string `json:"grade_detail,omitempty"`
	// Join keys carried through to the receipt (additive): the worker's
	// queue-visible AgentRun id + the claude session id of its transcript.
	RunID              string   `json:"run_id,omitempty"`
	SessionID          string   `json:"session_id,omitempty"`
	Account            string   `json:"account,omitempty"`
	FallbackAccount    string   `json:"fallback_account,omitempty"`
	FailoverFrom       string   `json:"failover_from,omitempty"`
	QuotaResetAt       string   `json:"quota_reset_at,omitempty"`
	ReadOnlyBase       string   `json:"read_only_base,omitempty"`
	ReadOnlyDivergence []string `json:"read_only_divergence,omitempty"`
}

// Config bounds the fan-out.
type Config struct {
	Fanout int // max concurrent sub-tasks (default 3)
}

// Hooks are injected side-effects, kept out of the loop so it stays pure.
type Hooks struct {
	Log        func(string) // progress line
	ShouldStop func() bool  // kill-switch poll; halts FURTHER launches (nil = never)
}

// RunFunc executes ONE sub-task to completion and returns its result.
type RunFunc func(ctx context.Context, t SubTask) SubResult

// Run executes the sub-tasks with bounded concurrency and returns all results
// in task order. Before launching each sub-task it checks ShouldStop / ctx: if
// either signals, the remaining sub-tasks are marked skipped (in-flight ones
// finish). The total agent fan-out is therefore capped at Fanout regardless of
// how many sub-tasks are passed.
func Run(ctx context.Context, cfg Config, tasks []SubTask, run RunFunc, h Hooks) []SubResult {
	fanout := cfg.Fanout
	if fanout <= 0 {
		fanout = defaultFanout
	}
	results := make([]SubResult, len(tasks))
	sem := make(chan struct{}, fanout)
	var wg sync.WaitGroup
	stopped := false

	for i, t := range tasks {
		if ctx.Err() != nil || (h.ShouldStop != nil && h.ShouldStop()) {
			stopped = true
		}
		if stopped {
			results[i] = SubResult{ID: t.ID, Task: t.Task, Reason: "skipped", Skipped: true}
			continue
		}
		wg.Add(1)
		sem <- struct{}{} // blocks once Fanout are in flight
		go func(idx int, task SubTask) {
			defer wg.Done()
			defer func() { <-sem }()
			if h.Log != nil {
				h.Log("start: " + task.Task)
			}
			res := run(ctx, task)
			res.ID = task.ID
			res.Task = task.Task
			results[idx] = res
			if h.Log != nil {
				h.Log("done: " + task.Task + " (" + res.Reason + ")")
			}
		}(i, t)
	}
	wg.Wait()
	return results
}
