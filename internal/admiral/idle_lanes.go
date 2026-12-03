package admiral

import (
	"time"

	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/laneid"
	"github.com/CommandemAI/commandem/internal/rules"
)

// IdleLanes projects the chat ledger onto live lanes in state idle. A lane
// counts only with a verified process, a known project and a parseable last
// turn end; nameFor and baseOf map a ledger row to its current lane name and
// its base project (a workbench lane works in its base project's roadmap).
func IdleLanes(lanes []chatlanes.Entry, processMatches func(int, string) bool,
	nameFor func(chatlanes.Entry) string, baseOf func(string) string) []rules.AdmIdleLane {
	var out []rules.AdmIdleLane
	for _, l := range lanes {
		if l.State != chatlanes.StateIdle || l.Project == nil || *l.Project == "" || l.LastTurnEnd == nil ||
			!laneid.MatchesProcess(l, processMatches) {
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
		out = append(out, rules.AdmIdleLane{Key: key, Name: nameFor(l), Project: baseOf(*l.Project), Agent: agent, IdleSince: ended})
	}
	return out
}
