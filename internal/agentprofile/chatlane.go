package agentprofile

import (
	"fmt"
	"hash/fnv"
)

// ChatLane is one live chat tab as the lane ledger records it. Only the fields
// that decide identity and display are kept.
type ChatLane struct {
	Agent         string
	Project       string
	PreferenceKey string
	State         string // busy, idle, awaiting-approval, or empty
	Account       string
	// Address is the lane address now (claude@<uuid>). It changes on resume, so
	// it is shown for matching a lane at read time and never keys a profile.
	Address string
}

// ID is the stable profile id of the lane's tab.
//
// The key is (project, preference key), the durable tab namespace the app
// stores per chat tab. A lane address (claude@<uuid>) and the provider session
// id both change when a chat resumes or the app relaunches, so neither can name
// an agent people have come to know; the tab key survives both, and so does
// the profile. A switch of the tab's agent keeps the same profile too (the
// agent is a tag, not part of the id). A ledger row written before the key
// existed falls back to (project, agent), which is the best the row allows.
func (l ChatLane) ID() string {
	h := fnv.New64a()
	_, _ = h.Write([]byte(l.Project))
	_, _ = h.Write([]byte{0})
	if l.PreferenceKey != "" {
		_, _ = h.Write([]byte(l.PreferenceKey))
	} else {
		_, _ = h.Write([]byte{0})
		_, _ = h.Write([]byte(l.Agent))
	}
	return fmt.Sprintf("chat:%012x", h.Sum64()&0xffffffffffff)
}

func (l ChatLane) ring() string {
	switch l.State {
	case "busy":
		return RingBusy
	case "awaiting-approval":
		return RingWaiting
	}
	return RingIdle
}
