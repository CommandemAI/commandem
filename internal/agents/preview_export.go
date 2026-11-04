package agents

import "time"

// Read-only views of the spawn-time logic for `commandem launch`'s preview.
// They return what the real code computes, so the preview cannot drift from
// the spawn by restating it. None of them start anything.

// ClaudeArgsFor returns the argv a headless claude turn would receive for
// workingDir and mode (task, model, effort and per-run flags left empty). The
// --disallowedTools value inside it is built from the project's effective
// policy exactly as the real spawn builds it.
func ClaudeArgsFor(workingDir, mode string) []string {
	return claudeArgs(workingDir, "task", mode, "", "", false, nil)
}

// ExecuteModeFor is the permission mode a human-approved enqueued run executes
// in for a stored mode ("plan", "" and "default" become acceptEdits).
// runner --auto-execute uses executeMode, which leaves "default" alone.
func ExecuteModeFor(mode string) string { return ApprovedExecuteMode(mode) }

// RunnerExecuteModeFor is the mode runner --auto-execute uses for a stored mode.
func RunnerExecuteModeFor(mode string) string { return executeMode(mode) }

// TurnTimeout is the per-turn wall-clock cap for a headless claude turn.
func TurnTimeout() time.Duration { return turnTimeout() }
