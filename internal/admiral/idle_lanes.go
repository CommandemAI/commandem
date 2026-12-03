package admiral

import (
	"time"

	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/laneid"
	"github.com/CommandemAI/commandem/internal/rules"
	"github.com/CommandemAI/commandem/internal/squadron"
)

// IdleLanes projects the chat ledger onto live lanes in state idle. A lane
// counts only with a verified process, a known project and a parseable last
// turn end. A running background child on an open squadron excludes its
// exact parent address and session. nameFor and baseOf map a ledger row to
// its current lane name and base project's roadmap.
func IdleLanes(lanes []chatlanes.Entry, boards []*squadron.Squadron, processMatches func(int, string) bool,
	nameFor func(chatlanes.Entry) string, baseOf func(string) string) []rules.AdmIdleLane {
	waiting := runningSubagentParents(boards, baseOf)
	var out []rules.AdmIdleLane
	for _, l := range lanes {
		if l.State != chatlanes.StateIdle || l.Project == nil || *l.Project == "" || l.LastTurnEnd == nil ||
			!laneid.MatchesProcess(l, processMatches) {
			continue
		}
		project := baseOf(*l.Project)
		if l.Address != nil && l.SessionID != nil && waiting[subagentParent{project, *l.Address, *l.SessionID}] {
			continue
		}
		ended, err := time.Parse(time.RFC3339, *l.LastTurnEnd)
		if err != nil {
			continue
		}
		key := ""
		switch {
		case l.Address != nil && *l.Address != "":
			key = *l.Address
		case l.SessionID != nil:
			key = *l.SessionID
		}
		agent := ""
		if l.Agent != nil {
			agent = *l.Agent
		}
		out = append(out, rules.AdmIdleLane{Key: key, Name: nameFor(l), Project: project, Agent: agent, IdleSince: ended})
	}
	return out
}

type subagentParent struct{ project, address, session string }

func runningSubagentParents(boards []*squadron.Squadron, baseOf func(string) string) map[subagentParent]bool {
	waiting := make(map[subagentParent]bool)
	for _, board := range boards {
		if board.Closed() {
			continue
		}
		project := baseOf(board.Project)
		for _, member := range board.Members {
			if !member.InProcess || member.SubagentKey == "" || member.Dismissed || !member.Live() ||
				member.ChatAddress == "" || member.SessionID == "" {
				continue
			}
			if member.Status == squadron.StatusRunning || member.Status == squadron.StatusWaitingBuildSlot {
				waiting[subagentParent{project, member.ChatAddress, member.SessionID}] = true
			}
		}
	}
	return waiting
}
