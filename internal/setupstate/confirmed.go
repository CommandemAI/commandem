package setupstate

import (
	"sort"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
)

// ConfirmedAuthFailure names one agent profile whose most recent attributed
// real use recorded an authentication failure -- the single evidence class
// Inventory() already treats as an unambiguous negative for every vendor
// (state needs_attention / reason last_real_use_auth_failed). It carries no
// fix text: callers that need a remedy (e.g. the profile-aware SignInFix a
// live agent run already shows via agents.AuthFailureNotice.Remedy) compute
// it from Agent/Profile themselves, so this stays a pure identity projection.
type ConfirmedAuthFailure struct {
	Agent   string
	Profile string
}

// ConfirmedAuthFailures is the no-probe counterpart to Inventory(): it never
// calls a native status command (no claude/codex subprocess, no gemini file
// read beyond what receipts already carry), so a caller that polls often --
// `commandem status`/`stream`, unlike the user-invoked `setup`/`doctor`/
// `clis` -- never pays a probe's cost or risks a sign-in/spend side effect
// just by asking "does anything need me". It reuses LastUse so the signal is
// identical to Inventory()'s own last_real_use_auth_failed override, and the
// same InheritedDefault skip Inventory() applies (an inherited default
// identity's physical home is ambiguous; a bare "default" receipt must never
// be joined to it -- see TestSetupInheritedDefaultNeverJoinsUnboundHome).
func ConfirmedAuthFailures(profiles []AgentProfile, receipts []UseEvidence, now time.Time) []ConfirmedAuthFailure {
	var out []ConfirmedAuthFailure
	for _, p := range profiles {
		if p.InheritedDefault || !agentaccount.Supports(p.Agent) || p.Profile.Name == "" {
			continue
		}
		if LastUse(p.Agent, p.Profile.Name, receipts, now).State != "auth_failed" {
			continue
		}
		out = append(out, ConfirmedAuthFailure{Agent: p.Agent, Profile: p.Profile.Name})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Agent != out[j].Agent {
			return out[i].Agent < out[j].Agent
		}
		return out[i].Profile < out[j].Profile
	})
	return out
}
