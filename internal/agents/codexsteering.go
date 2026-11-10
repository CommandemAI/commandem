package agents

import (
	"encoding/json"
	"strings"
)

type codexSteerDisposition uint8

const (
	codexSteerQueued codexSteerDisposition = iota // no write, or explicit rejection
	codexSteerAccepted
	codexSteerHeld // write may have reached Codex, or the privacy gate refused
)

type codexSteerResult struct {
	disposition    codexSteerDisposition
	turnID         string
	sessionID      string
	message        string // fixed, content-free explanation; never raw provider errors
	privacyFailure error  // exact typed refusal retained until the real final event
}

type codexSteerRequest struct {
	message  userTurn
	sequence int
	reply    chan codexSteerResult // buffered; the RPC owner never waits on the input loop
}

// Steering is explicit and text-only. A plain line remains a next-turn send,
// including from old clients; queued metadata/commands keep their own turn.
func codexSteerMessage(line []byte) (userTurn, bool) {
	var wire struct {
		userTurn
		Type string `json:"type"`
	}
	if json.Unmarshal(line, &wire) != nil || wire.Type != "steer" ||
		wire.ID == "" || len(wire.ID) > 128 || strings.TrimSpace(wire.Text) == "" ||
		len(wire.Images) != 0 || wire.RoadmapRef != "" || strings.HasPrefix(strings.TrimSpace(wire.Text), "/") {
		return userTurn{}, false
	}
	return wire.userTurn, true
}

// An error RESPONSE proves rejection. A missing response, write failure or
// malformed success does not; automatically replaying those can duplicate
// model work and side effects. The old queue remains only for known rejection.
type codexRPCRejection struct{ message string }

func (e *codexRPCRejection) Error() string { return e.message }
