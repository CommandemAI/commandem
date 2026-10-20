package agents

import "fmt"

const (
	codexRPCBacklogEvents = 64
	codexRPCBacklogBytes  = 16 * 1024 * 1024
)

// This is a local protocol guard, not a provider rejection or evidence that
// input was unadmitted. Keep it distinct so steering remains held and cannot
// acquire automatic retry semantics from provider error classification.
type codexRPCBacklogLimitError struct {
	method        string
	proposedCount int
	proposedBytes int
}

func (e *codexRPCBacklogLimitError) Error() string {
	phase := "rpc"
	switch e.method {
	case "initialize", "thread/start", "thread/resume", "turn/start", "turn/steer",
		"thread/increment_elicitation", "thread/decrement_elicitation":
		phase = e.method
	}
	cause := "payload_bytes"
	if e.proposedCount > codexRPCBacklogEvents {
		cause = "events"
		if e.proposedBytes > codexRPCBacklogBytes {
			cause = "events_and_payload_bytes"
		}
	}
	// Counts include the crossing candidate, which has NOT been appended.
	// Never retain or format incoming IDs, methods, payloads or stderr here.
	return fmt.Sprintf("Codex %s event limit exceeded (proposed events %d/%d; proposed Params+Result bytes %d/%d; limit: %s)",
		phase, e.proposedCount, codexRPCBacklogEvents, e.proposedBytes, codexRPCBacklogBytes, cause)
}
