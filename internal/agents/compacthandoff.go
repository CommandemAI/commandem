package agents

import (
	"strings"

	"github.com/CommandemAI/commandem/internal/contract"
)

// startHandoff says whether this chat start is a role or account handoff of a
// session that already has context: an account switch that carried the session
// to the new account, or a resumed session whose lane role differs from the one
// it last ran under. A fresh session has nothing to hand off, and an unknown
// prior role is never read as a change. Deterministic: no model output.
func startHandoff(opts ChatOpts, carry carryPlan) (bool, string) {
	if carry.Handled {
		return true, "account"
	}
	if opts.ResumeID != "" && opts.ResumeID != ResumeLatest &&
		opts.PriorLaneRole != "" && opts.PriorLaneRole != opts.LaneRole {
		return true, "role"
	}
	return false, ""
}

// noteStartHandoff arms the tracker when this chat start is a handoff, so the
// first turn end past the boundary size restarts with the brief. It reports
// what armed it ("account" or "role").
func noteStartHandoff(t *compactTracker, opts ChatOpts, carry carryPlan) (string, bool) {
	ok, why := startHandoff(opts, carry)
	if ok {
		t.NoteHandoff()
	}
	return why, ok
}

// LanePriorRoleFromEnv reads the role the resumed session last ran under, which
// the app exports as COMMANDEM_CHAT_PRIOR_LANE_ROLE when it restarts a lane
// under a different role. Unknown values read as unset.
func LanePriorRoleFromEnv(getenv func(string) string) contract.OperationalLaneRole {
	v := contract.OperationalLaneRole(strings.ToLower(strings.TrimSpace(getenv("COMMANDEM_CHAT_PRIOR_LANE_ROLE"))))
	for _, r := range contract.OperationalLaneRoles() {
		if r == v {
			return v
		}
	}
	return ""
}
