package squadron

import "time"

// SubagentHookKind is a Claude Code sub-agent lifecycle hook event.
type SubagentHookKind string

const (
	SubagentHookStart SubagentHookKind = "SubagentStart"
	SubagentHookStop  SubagentHookKind = "SubagentStop"
)

// HookSubagent applies a SubagentStart or SubagentStop hook event to the
// member the stream enroller already created. It never enrolls: the stream path
// owns identity (parent lane, thread, tool-use id) and applies the privacy gate,
// so a hook from an incognito or privacy-labeled chat finds no member and
// writes nothing. A member is matched only on both the hook's session id and the
// provider agent id the stream recorded, within Claude members.
// A stop marks the member done and carries no text, so nothing the agent said
// reaches the squadron. A start is a no-op for a known member (no duplicates).
func HookSubagent(st *Store, kind SubagentHookKind, sessionID, agentID string, now time.Time) error {
	if st == nil {
		st = Open()
	}
	if sessionID == "" || agentID == "" || kind != SubagentHookStop {
		return nil
	}
	all, err := st.List()
	if err != nil {
		return err
	}
	for _, sq := range all {
		if sq.Closed() {
			continue
		}
		for _, m := range sq.Members {
			if (m.Agent != "" && m.Agent != "claude") || m.SubagentKey == "" || m.SubagentTaskID != agentID || m.SessionID != sessionID || m.LeftAt != nil {
				continue
			}
			id := m.ID
			return st.Update(sq.ID, func(s *Squadron) error {
				cur := s.Member(id)
				if cur == nil || cur.LeftAt != nil || s.Closed() || cur.SubagentTaskID != agentID || cur.SessionID != sessionID || (cur.Agent != "" && cur.Agent != "claude") {
					return ErrSkipWrite
				}
				changed, _, err := s.Beat(BeatInput{ID: id, Status: StatusDone}, now)
				if err == nil && !changed {
					return ErrSkipWrite
				}
				return err
			})
		}
	}
	return nil
}
