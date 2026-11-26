package rules

import (
	"fmt"
	"sort"
	"time"
)

const TriggerRegressedAfterPass = "regressed_after_pass"

// AdmGateRegression carries a member's recorded behavioral failure and its
// last pass for the same gate. It grants no verification or landing grade.
type AdmGateRegression struct {
	Squadron, Project, Member, Leader  string
	LastPassHead, FailedHead, DiffStat string
	At                                 time.Time
}

// GateRegressionTriggers turns the stored observations into stable episodes
// for the Lookout. Rechecking a single failing head does not create new wakes.
func GateRegressionTriggers(rows []AdmGateRegression) []AdmiralEscalation {
	var out []AdmiralEscalation
	for _, r := range rows {
		if r.LastPassHead == "" || r.FailedHead == "" || r.FailedHead == r.LastPassHead {
			continue
		}
		ref := "squadron:" + r.Squadron + "/" + r.Member
		evidence := fmt.Sprintf("Member %s's gate failed at %s. Last passing head %s. If your change broke the gate, return to %s.", r.Member, r.FailedHead, r.LastPassHead, r.LastPassHead)
		if r.Leader != "" && r.Leader != r.Member {
			evidence += " Notify member " + r.Member + " and leader " + r.Leader + "."
		}
		if r.DiffStat != "" {
			evidence += "\nDiffstat " + r.LastPassHead + ".." + r.FailedHead + "\n" + r.DiffStat
		}
		out = append(out, AdmiralEscalation{
			ID:      TriggerRegressedAfterPass + ":" + ref + ":" + r.FailedHead,
			Trigger: TriggerRegressedAfterPass, Level: 1, Project: r.Project, Subject: r.Member,
			Evidence: evidence, Since: r.At.UTC(), SourceRef: ref,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}
