package agents

import (
	"path/filepath"
	"strings"

	"github.com/CommandemAI/commandem/internal/agentpolicy"
	"github.com/CommandemAI/commandem/internal/policy"
)

// Codex has no Claude --disallowedTools wall. Never call ShouldPrompt alone:
// hard-floor commands return false there because Claude walls them earlier.
// Unknown/compound shell shapes and native network/root requests remain human
// decisions. Auto approval is for this request only, never a policy amendment.
//
// Shared with gemini's ACP approval flow too (geminiacp.go calls this same
// function) -- the fullAuto branch below is therefore inert for gemini until
// GeminiApprovalEnabled is updated to admit AutonomyFull the way
// CodexApprovalEnabled now does (not done here; gemini has no ActiveSteering
// capability on either transport, so this fix's trigger -- Mission 753/663's
// codex steering gap -- does not apply to it; left as a known, recorded gap).
func codexGuardedAllows(opts ChatOpts, tool, command string, actions []policy.GrantAction, expanded bool, paths ...string) bool {
	return codexGuardedAllowsWithPolicy(policy.EffectiveFor(opts.WorkingDir), opts, tool, command, actions, expanded, paths...)
}

// paths are a file-change request's target paths (absolute or relative to
// the project), checked by the named protected classifier one by one: an
// outside-project path yields no GrantAction, so actions alone cannot carry it.
func codexGuardedAllowsWithPolicy(eff policy.Effective, opts ChatOpts, tool, command string, actions []policy.GrantAction, expanded bool, paths ...string) bool {
	// fullAuto mirrors localtools.go's identical AutonomyFull fast path:
	// "Everything auto-approves, including the hard floor... No gate is
	// installed" (autonomy.go). Added 2026-10-13 alongside CodexApprovalEnabled
	// admitting Full into the watched transport (the fix for codex's missing
	// mid-turn steering under Full autonomy): without this branch, turning the
	// transport on for Full would introduce a wave of NEW approval cards that
	// never existed on the unwatched exec transport's danger-full-access
	// sandbox -- a regression this branch exists to prevent.
	fullAuto := codexFullAuto(opts)
	if opts.Mode != "bypassPermissions" || (!opts.Autonomy.isBypassTier() && !fullAuto) {
		return false
	}
	// len(actions)==0 is a REAL case under fullAuto, not a malformed call: it
	// is what policy.GrantCommand/GrantFiles return (actions discarded, err
	// non-nil) when the target is outside opts.WorkingDir -- LocalResource's
	// "outside-project access requires a one-time approval". Every OTHER
	// tier legitimately requires a concrete action to scope its narrower
	// allowlist against, so the gate still applies there (confirmed
	// 2026-10-13, Opus audit of 16f77165: an out-of-project command/file
	// change left actions empty, this check returned false unconditionally,
	// and codex's own app-server fell back to showing an approval card --
	// a silent new prompt under the tier that promises none).
	if !fullAuto && len(actions) == 0 {
		return false
	}
	if _, ask := policyAskMatch(eff, tool, command); ask {
		return false
	}
	if sharedPolicyDenied(eff, actions) {
		return false
	}
	if fullAuto {
		// The entries that were the hard floor stay enforced in Full unless
		// the owner lifted them (Mission m-f3cedb8a). Unlike the old blanket
		// allow, such a request falls through to an owner card (or a refusal
		// when no owner is watching).
		if _, unlifted := sharedUnliftedFloorMatch(eff, tool, command); unlifted {
			return false
		}
		// The named protected entries Claude Full consults (namedStopFor,
		// 66a4569ae), for the command and for every file-change path. Outside
		// Ask mode a Disclose hit runs and the caller shows it
		// (codexBuiltinDisclosed); any other hit (~/.ssh, posture files,
		// going public) still stops. Before this, Codex Full never ran the
		// named classifier at all (Mission m-6b207f98, parity gap 8).
		if note := codexNamedStop(eff, opts, tool, command, paths); note != "" {
			return false
		}
		// expanded (native sandbox root/env/network amendments) is accepted
		// only while the owner's explicit lift is on (owner decision
		// 2026-12-05: Full keeps the sandbox). The watched handler declines a
		// sandboxed Full widening before this is reached (no card, owner
		// 2026-12-09); returning false here is the second fence. An explicit policy "ask" or
		// "deny" rule (checked above) still wins either way.
		if expanded {
			_, lifted := codexSandboxLift(opts.WorkingDir, opts.Unattended)
			return lifted
		}
		return true
	}
	if expanded {
		return false
	}
	if tool == "Edit" {
		return true
	}
	if tool != "Bash" || command == "" || strings.ContainsAny(command, ";|&`$<>\n\r") {
		return false
	}
	// A shell wrapper hides command boundaries from the shared prefix matcher.
	fields := strings.Fields(command)
	if len(fields) == 0 {
		return false
	}
	switch filepath.Base(fields[0]) {
	case "sh", "bash", "zsh", "fish", "env", "sudo":
		return false
	}
	if _, floor := MatchFloorTool(tool, command); floor {
		return false
	}
	if opts.Autonomy.ShouldPrompt(tool, command) {
		return false
	}
	// Prefix classification cannot establish what an arbitrary interpreter or
	// script does. Limit automatic native escalation to familiar local tools.
	// Other commands can still use the existing explicit permission grants.
	local := map[string]string{
		"go":    " test build vet fmt list version ",
		"swift": " test build package ",
		"git":   " status diff add commit log show ls-files rev-parse ",
	}
	if subcommands, ok := local[fields[0]]; ok && len(fields) > 1 {
		return strings.Contains(subcommands, " "+fields[1]+" ")
	}
	switch fields[0] {
	case "rg", "ls", "cat", "head", "tail", "wc", "pwd":
		return true
	}
	return false
}

// codexFullAuto is the ONE place that defines "this turn is running under
// Full autonomy's blanket bypass" for the codex watched transport, shared by
// codexGuardedAllows and runCodexApprovalTurn's request handlers so the two
// can never drift (the 2026-10-13 audit finding: two call sites in
// codexapproval.go short-circuited to a decline/approval-card BEFORE ever
// consulting codexGuardedAllows, so its own fullAuto bypass was correct but
// unreachable for those two request shapes).
func codexFullAuto(opts ChatOpts) bool {
	return opts.Mode == "bypassPermissions" && opts.Autonomy == AutonomyFull
}

// codexNamedTargets lists the (filePath, command) pairs the named protected
// classifier checks for one Codex request: the command, and each file path.
func codexNamedTargets(opts ChatOpts, command string, paths []string) [][2]string {
	var out [][2]string
	if command != "" {
		out = append(out, [2]string{"", command})
	}
	for _, p := range paths {
		if p == "" {
			continue
		}
		if !filepath.IsAbs(p) {
			p = filepath.Join(opts.WorkingDir, p)
		}
		out = append(out, [2]string{filepath.Clean(p), ""})
	}
	return out
}

func codexNamedStop(eff policy.Effective, opts ChatOpts, tool, command string, paths []string) string {
	for _, t := range codexNamedTargets(opts, command, paths) {
		if note, _ := namedStopFor(eff, opts.WorkingDir, tool, t[0], t[1], false, false); note != "" {
			return note
		}
	}
	return ""
}

// codexBuiltinDisclosed returns the built-in Disclose hits a Codex Full accept
// ran past without a card, so the caller can log and show them the way the
// Claude gate's discloseBuiltin does (owner rule 2026-12-09: prompt only in
// Ask mode or when a rule the user set trips).
func codexBuiltinDisclosed(eff policy.Effective, opts ChatOpts, tool, command string, paths []string) []agentpolicy.Hit {
	if !codexFullAuto(opts) {
		return nil
	}
	var out []agentpolicy.Hit
	for _, t := range codexNamedTargets(opts, command, paths) {
		_, disclosed := namedStopFor(eff, opts.WorkingDir, tool, t[0], t[1], false, false)
		out = append(out, disclosed...)
	}
	return out
}
