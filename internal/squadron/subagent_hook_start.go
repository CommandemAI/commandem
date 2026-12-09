package squadron

import (
	"fmt"
	"time"
)

// HookSubagentStart enrolls a sub-agent that a raw Claude lane (one with no
// Commandem chat stream) just started, so the Bridge shows it without the
// agent running `squadron join`. It enrolls only under a verified parent: an
// open squadron holding an active, non-sub-agent member whose session id is
// the hook's session id. A lane with a chat address is owned by the stream
// enroller, and an unknown session (incognito, privacy-gated, spoofed) matches
// nothing, so the hook writes nothing. With no open squadron for the lane it
// is a no-op. The member carries no agent-written text: its task is the
// provider's agent type, a fixed label.
func HookSubagentStart(st *Store, sessionID, agentID, agentType string, now time.Time) error {
	if sessionID == "" || agentID == "" {
		return nil
	}
	if st == nil {
		st = Open()
	}
	all, err := st.List()
	if err != nil {
		return err
	}
	for _, sq := range all {
		if sq.Closed() {
			continue
		}
		var dup, parent bool
		for _, m := range sq.Members {
			if (m.Agent != "" && m.Agent != "claude") || m.SessionID != sessionID || m.LeftAt != nil {
				continue
			}
			switch {
			case m.SubagentKey != "":
				if m.SubagentTaskID == agentID {
					dup = true
				}
			case m.ChatAddress == "":
				parent = true
			}
		}
		if dup {
			return nil
		}
		if !parent {
			continue
		}
		key := "hook:" + sessionID + ":" + agentID
		name := "subagent-" + agentID
		if len(name) > 28 {
			name = name[:28]
		}
		task := "background agent"
		if agentType != "" {
			task = "sub-agent: " + capLine(agentType, 60)
		}
		return st.Update(sq.ID, func(s *Squadron) error {
			if s.Closed() || s.subagentByKey(key) != nil {
				return ErrSkipWrite
			}
			if s.Member(name) != nil {
				return fmt.Errorf("sub-agent member name %q already exists", name)
			}
			if _, err := s.Join(JoinInput{
				ID: name, Role: "sub-agent", Agent: "claude", Task: task,
				SessionID: sessionID, InProcess: true, EnrolledBy: "dispatch", Status: StatusRunning,
			}, now); err != nil {
				return err
			}
			m := s.Member(name)
			m.SubagentKey, m.SubagentTaskID = key, agentID
			return nil
		})
	}
	return nil
}
