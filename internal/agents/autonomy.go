package agents

// Autonomy tiers: the user-set contract for what an INTERACTIVE chat in
// bypassPermissions ("Full auto") mode does when the agent reaches for an
// outward/irreversible tool. The default (Standard) is unchanged; the new tiers
// redefine "Full auto" from "no prompts, hard wall on egress" to "no prompts on
// anything REVERSIBLE, a human prompt only on outward actions" -- the design
// the user chose (roadmap: "Full auto redefined by reversibility").
//
// The safety doctrine is PRESERVED, not loosened:
//   - The protected floor (git history rewrite, ssh/scp/rsync/nc, package
//     publishers, cloud CLIs, agent CLIs -- denylistProtectedFloor) stays
//     WALLED in every guarded tier AND in Full: it is never offered as a
//     prompt. Only the owner lifting an entry in their own policy
//     (unsafe_allow, disclosed) opens it; no entry is non-liftable.
//   - The LIFTABLE outward set (git push / gh / curl / wget / WebFetch) is what
//     the guarded tiers route to a live human Allow/Deny instead of a silent
//     wall -- "guardrails before autonomy" held: an irreversible-ish action
//     still needs an explicit human yes, it's just a yes instead of a no.
//
// This is the INTERACTIVE chat contract only. The UNATTENDED runner/autopilot
// path is unchanged (no human to prompt -> the full RiskyToolDenylist wall).
type AutonomyTier int

const (
	// AutonomyStandard is the existing behavior: the full RiskyToolDenylist is
	// walled; interactive elevated approval (default mode) may separately route
	// the liftable set to the gate. The bypass tiers below do NOT apply.
	AutonomyStandard AutonomyTier = iota
	// AutonomyGuarded: bypass mode. Reversible/local work auto-approves; the
	// LIFTABLE outward set (git push / gh / curl / wget / WebFetch) PROMPTS; the
	// hard floor stays walled. The recommended "Full auto" for most users.
	AutonomyGuarded
	// AutonomyGuardedWeb: like Guarded, but the web-READ subset (curl / wget /
	// WebFetch) auto-approves too -- only the mutating outward set (git push /
	// gh) prompts. For a user who trusts web reads in a supervised session.
	AutonomyGuardedWeb
	// AutonomyFull: full auto. Everything auto-approves except the protected
	// floor entries (unless the owner lifted them), which every engine keeps
	// enforced; git push / gh / curl / wget / WebFetch stay allowed. Explicit,
	// disclosed opt-in; outward and lifted commands are logged.
	AutonomyFull
)

// String is the stable wire/pref token for a tier.
func (t AutonomyTier) String() string {
	switch t {
	case AutonomyGuarded:
		return "guarded"
	case AutonomyGuardedWeb:
		return "guarded-web"
	case AutonomyFull:
		return "full"
	default:
		return "standard"
	}
}

// ParseAutonomyTier maps a pref/flag token to a tier ("" / unknown -> Standard).
func ParseAutonomyTier(s string) AutonomyTier {
	switch s {
	case "guarded":
		return AutonomyGuarded
	case "guarded-web":
		return AutonomyGuardedWeb
	case "full":
		return AutonomyFull
	default:
		return AutonomyStandard
	}
}

// isBypassTier reports whether the tier installs the scoped bypass gate (i.e.
// the classify-then-prompt-or-allow behavior). Standard uses the legacy path;
// Full installs no gate at all.
func (t AutonomyTier) isBypassTier() bool {
	return t == AutonomyGuarded || t == AutonomyGuardedWeb
}

// shouldPromptWeb reports whether the web-READ subset prompts under this tier.
// Guarded prompts it; GuardedWeb auto-approves it. (Only meaningful for a
// bypass tier.)
func (t AutonomyTier) shouldPromptWeb() bool {
	return t == AutonomyGuarded
}

// ShouldPrompt classifies ONE tool call under a bypass tier: true => route to a
// human Allow/Deny; false => auto-approve (the reversible/local common case, and
// -- under GuardedWeb -- the web reads). The hard floor never reaches here (it
// stays in --disallowedTools), so a hard-floor command classified here would
// return false; callers MUST keep the hard floor walled via blockedTools().
//
// Reuses MatchElevatedTool (command -> liftable-entry match, hard floor
// excluded) so the classification can never drift from the denylist partition.
func (t AutonomyTier) ShouldPrompt(toolName, command string) bool {
	if !t.isBypassTier() {
		return false
	}
	_, liftable := MatchElevatedTool(toolName, command)
	if !liftable {
		return false // reversible/local -> auto-approve
	}
	// A liftable outward call. Web reads auto-approve under GuardedWeb.
	if !t.shouldPromptWeb() && isWebReadCall(toolName, command) {
		return false
	}
	return true
}

// blockedTools is the --disallowedTools set for a bypass tier: the hard floor
// stays walled (never even prompted). AutonomyFull blocks nothing (true full
// auto); non-bypass tiers return nil (the caller uses the legacy floor).
func (t AutonomyTier) blockedTools() []string {
	switch t {
	case AutonomyGuarded, AutonomyGuardedWeb:
		out := make([]string, 0, len(denylistProtectedFloor))
		// Emit in RiskyToolDenylist order for a stable, testable argv.
		for _, entry := range RiskyToolDenylist {
			if denylistProtectedFloor[entry] {
				out = append(out, entry)
			}
		}
		return out
	default:
		return nil
	}
}

// isWebReadCall reports whether a call is the web-READ subset (WebFetch / curl /
// wget) -- the tools GuardedWeb auto-approves.
func isWebReadCall(toolName, command string) bool {
	if toolName == "WebFetch" {
		return true
	}
	cmd := command
	for entry := range webFetchTools {
		if entry == "WebFetch" {
			continue
		}
		prefix := denylistFriendlyName(entry) // "curl", "wget"
		if cmd == prefix || (len(cmd) > len(prefix) && cmd[:len(prefix)+1] == prefix+" ") {
			return true
		}
	}
	return false
}
