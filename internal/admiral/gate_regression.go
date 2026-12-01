package admiral

import (
	"github.com/CommandemAI/commandem/internal/rules"
	"github.com/CommandemAI/commandem/internal/squadron"
)

// GateRegressions projects the durable observations for active squadrons.
func GateRegressions(boards []*squadron.Squadron) []rules.AdmGateRegression {
	var out []rules.AdmGateRegression
	for _, s := range boards {
		if s.Closed() {
			continue
		}
		leader := s.CurrentCoordinator()
		for _, m := range s.Members {
			if m.Leader && m.Live() && !m.Dismissed {
				leader = m.ID
				break
			}
		}
		for _, m := range s.Members {
			if r := m.GateRegression; r != nil && !m.Dismissed {
				out = append(out, rules.AdmGateRegression{
					Squadron: s.ID, Project: s.Project, Member: m.ID, Leader: leader,
					LastPassHead: m.LastPassHead, FailedHead: r.Head, DiffStat: r.DiffStat, At: r.At,
				})
			}
		}
	}
	return out
}
