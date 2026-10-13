package main

import (
	"time"

	"github.com/CommandemAI/commandem/internal/autopilot"
	"github.com/CommandemAI/commandem/internal/steer"
)

// operatorNoteBlock formats one human steer note for the next turn's prompt.
// Operator notes are TRUSTED (a human typed them), so they carry the
// [operator] marker rather than the untrusted A2A envelope. Shared by bare
// autopilot and every fleet/swarm worker so the two can never drift.
func operatorNoteBlock(message string) string {
	return "--- OPERATOR NOTE (sent mid-run via `commandem steer`) ---\n[operator] " + message
}

// fleetWorkerHooks builds the between-turn hooks every fan-out worker
// (conduct, orchestrate, recipe broadcast, swarm) starts from:
//
//   - ShouldStop: the caller's stop poll (global sentinel + this run's own
//     terminal phase, i.e. `kill --run` / `kill --swarm`).
//   - Steer: drains operator notes staged for THIS run (`steer --run <id>`,
//     `swarm steer`) plus project-wide notes, delivered on the next turn.
//
// Before this existed, fleet workers set only ShouldStop, so a `steer --run`
// aimed at a conduct/orchestrate worker was staged, never delivered, and
// silently expired after steer.TTL (Mission 771, Defect A). runID is a func
// because the run record is created inside the worker closure.
//
// A2A peer delivery is deliberately NOT wired here: it stays scoped to bare
// claude autopilot by its own measured-route gate (phase 388); widening it to
// fleet workers is a separate governed decision.
func fleetWorkerHooks(project string, runID func() string, shouldStop func() bool) autopilot.Hooks {
	return autopilot.Hooks{
		ShouldStop: shouldStop,
		Steer: func() []string {
			id := ""
			if runID != nil {
				id = runID()
			}
			var blocks []string
			for _, r := range steer.Drain(project, id, time.Now().UTC()) {
				blocks = append(blocks, operatorNoteBlock(r.Message))
			}
			return blocks
		},
	}
}
