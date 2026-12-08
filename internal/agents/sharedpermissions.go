package agents

// Gate-side glue for the policy-owned grant store (policy/grants.go): turn a
// hook payload or Codex approval request into exact GrantActions, consult
// deny rules + grants, and record a card's scoped Allow through the RIGHT
// mechanism. This file is deliberately thin adapter code -- the store,
// matching and path canonicalization live in internal/policy, and the
// disclosed standing-lift paths live in alwaysAllow (chatperm.go).

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/CommandemAI/commandem/internal/agentpolicy"
	"github.com/CommandemAI/commandem/internal/policy"
	"github.com/CommandemAI/commandem/internal/support"
)

func approvalConversation() string {
	if id := os.Getenv("COMMANDEM_APPROVAL_CONVERSATION"); len(id) >= 16 && len(id) <= 128 {
		return id
	}
	return randomNonce()
}

func sharedActions(root string, p hookPayload) []policy.GrantAction {
	var input struct {
		Command  string `json:"command"`
		FilePath string `json:"file_path"`
	}
	if json.Unmarshal(p.ToolInput, &input) != nil {
		return nil
	}
	var actions []policy.GrantAction
	var err error
	switch p.ToolName {
	case "Bash":
		actions, err = policy.GrantCommand(root, p.Cwd, input.Command)
	case "Write", "Edit":
		actions, err = policy.GrantFiles(root, []string{input.FilePath})
	}
	if err != nil {
		return nil
	}
	return actions
}

func sharedPattern(actions []policy.GrantAction) string {
	if len(actions) == 0 {
		return ""
	}
	out := []string{}
	for _, a := range actions {
		out = append(out, a.Kind+": "+a.Resource)
	}
	return strings.Join(out, "; ")
}

// Explicit user denies remain authoritative. Grants never rewrite floor mode,
// sandbox policy, or native rule files as a side effect of clicking Allow.
//
// Every command-kind action is tested against its FULL candidate set
// (codexDenyCandidates: the literal string, one sh/bash/zsh -c|-lc shell
// unwrap, and that body's &&/||/;/|/newline segments), not just the literal
// resource string. This generalizes a fix that was codex-only in `1f4585db`
// (codex's own wire transport wraps every command in `/bin/zsh -lc '...'`,
// which defeated a literal-string deny match until codexapproval.go started
// expanding candidates before calling this function): claude-hook,
// gemini-acp, and local route through this SAME check, and an agent on any
// of them can equally wrap its own command (`sh -c "..."`) or chain it
// (`cmd1 && cmd2`) with no transport forcing it, so the gap was never
// codex-specific -- only codex's call site had been patched. Centralizing
// the expansion here (rather than at each of the four call sites) is what
// makes it apply uniformly instead of needing four synchronized fixes; see
// docs/guardrail-parity.md for the measured before/after per adapter.
// Splitting only adds candidates, so it can make a deny match more often,
// never less -- the fail-closed direction for an explicit deny. Still
// best-effort against deliberate evasion (nested wrappers, eval, variable
// indirection, env/exec prefixes) -- the same documented class as the
// claude --disallowedTools floor.
func sharedDenied(root string, actions []policy.GrantAction) bool {
	return sharedPolicyDenied(policy.EffectiveFor(root), actions)
}

func sharedPolicyDenied(eff policy.Effective, actions []policy.GrantAction) bool {
	// Availability precedes the action loop, including file-only approvals.
	// An unreadable source is never authority to reuse a saved permission.
	if eff.ApprovalSourceError() != nil {
		return true
	}
	explicit := explicitPolicyView(eff)
	for _, a := range actions {
		if a.Kind != "command" {
			continue
		}
		for _, candidate := range codexDenyCandidates(a.Resource) {
			verdict, rule := explicit.Test(candidate)
			if verdict == "deny" && rule.Source != "floor" {
				return true
			}
		}
	}
	return false
}

// WebFetch is the policy's supported named atom. It has no command grant
// action, so adapters must query it before their automatic approval paths.
// The query never becomes grant data or changes the shipped floor posture.
func sharedPolicyNamedToolDenyReason(eff policy.Effective, tool string) string {
	if tool != "WebFetch" {
		return ""
	}
	if err := eff.ApprovalSourceError(); err != nil {
		return err.Error()
	}
	if verdict, rule := explicitPolicyView(eff).Test(tool); verdict == "deny" {
		source := "owner"
		if rule.Source == "project" {
			source = "project"
		}
		return fmt.Sprintf("WebFetch is denied by the %s policy rule %q", source, policy.FriendlyName(rule.Entry))
	}
	return ""
}

// Admission differs from the static grant classifier: an actual disclosed
// owner lift may authorize a floor entry, but it cannot lift a second entry
// elsewhere in the request. Keep every recognized candidate in the check.
func sharedUnliftedFloorMatch(eff policy.Effective, tool, command string) (string, bool) {
	if tool != "Bash" {
		return "", false
	}
	for _, candidate := range codexDenyCandidates(command) {
		if note, floor := MatchFloorTool(tool, candidate); floor && !floorDisclosedLift(eff, tool, candidate) {
			return note, true
		}
	}
	return "", false
}

// fullOutwardAllowed reports whether Full access may run a command that is
// restricted only by the shipped floor: every recognized candidate is either
// not on the floor or lifted by the OWNER's policy (git push, gh, curl, wget
// stay allowed in Full; the protected entries need a lift), and no explicit
// owner or repository rule denies or asks about it (Mission m-f3cedb8a).
func fullOutwardAllowed(eff policy.Effective, command string) bool {
	if strings.TrimSpace(command) == "" {
		return false
	}
	if _, unlifted := sharedUnliftedFloorMatch(eff, "Bash", command); unlifted {
		return false
	}
	explicit := explicitPolicyView(eff)
	for _, candidate := range codexDenyCandidates(command) {
		if verdict, _ := explicit.Test(candidate); verdict != "allow" {
			return false
		}
	}
	return true
}

// sharedCommandRestriction classifies only the existing recognized candidates.
// A hard-floor match wins across the complete command, even if an earlier
// candidate is merely elevated. It never rewrites the exact stored action and
// inherits codexDenyCandidates' best-effort, one-wrapper/segment limitations.
func sharedCommandRestriction(command string) string {
	elevated := false
	for _, candidate := range codexDenyCandidates(command) {
		if _, floor := MatchFloorTool("Bash", candidate); floor {
			return "floor"
		}
		if _, match := MatchElevatedTool("Bash", candidate); match {
			elevated = true
		}
	}
	if elevated {
		return "elevated"
	}
	return ""
}

// grantsRestricted reports whether these actions carry a LIFTABLE or
// HARD-FLOOR command, whose grant matching must be conversation-only (the
// standing scopes belong to the disclosed policy paths; see GrantsAllow).
func grantsRestricted(actions []policy.GrantAction) bool {
	for _, a := range actions {
		if a.Kind == "command" && sharedCommandRestriction(a.Resource) != "" {
			return true
		}
	}
	return false
}

// sharedGrantMatch distinguishes an ignored matching legacy record from a plain
// store miss. An ignored record must not fall through to automatic allowances.
type sharedGrantMatch struct {
	allowed        bool
	inactiveReason string
}

const sharedGrantInactiveReason = "A matching saved permission cannot be reused because the request or the saved permission includes a hard-guardrail command. Request a fresh approval."

// sharedActionsHaveHardFloor classifies command resources only. Elevated
// session grants retain their existing reuse semantics; file paths are data.
func sharedActionsHaveHardFloor(actions []policy.GrantAction) bool {
	for _, action := range actions {
		if action.Kind == "command" && sharedCommandRestriction(action.Resource) == "floor" {
			return true
		}
	}
	return false
}

// SharedGrantReusable is a pure predicate over the actual stored record for
// the matcher and text listing. A floor command anywhere in a mixed record
// makes that record inactive; the matcher owns scope, identity and coverage.
func SharedGrantReusable(record policy.Grant) bool {
	return !sharedActionsHaveHardFloor(record.Actions)
}

// sharedGrantsAllow is the sole runtime grant-store read boundary. The pure
// eligibility callback captures only an immutable query classification. Scope
// identity and real coverage are checked before it, and before conversationOnly
// can skip a matching legacy project/global record. Only hard-floor queries
// reject every record: elevated queries still reuse an eligible session grant.
func sharedGrantsAllow(project, conversation string, requested []policy.GrantAction) (sharedGrantMatch, error) {
	queryHasHardFloor := sharedActionsHaveHardFloor(requested)
	result, err := policy.GrantsAllowFiltered(project, conversation, requested, grantsRestricted(requested),
		func(record policy.Grant) bool {
			return !queryHasHardFloor && SharedGrantReusable(record)
		})
	if err != nil {
		return sharedGrantMatch{}, err
	}
	match := sharedGrantMatch{allowed: result.Allowed}
	if !result.Allowed && result.IgnoredMatchingRecord {
		match.inactiveReason = sharedGrantInactiveReason
	}
	return match, nil
}

// sharedApprovalPosture is copied by a trusted producer before serve. It has
// no pointers, setters, wire representation or relationship to a saved record.
// A default/unbound gate is not proof that a human can answer a fresh request.
type sharedApprovalPosture struct {
	interactive bool
	unattended  bool
}

// sharedGrantCanAsk is consulted only after a matching record was rejected.
// A stored record never supplies the live-owner channel or unattended posture.
func sharedGrantCanAsk(interactive, unattended bool) bool {
	return interactive && !unattended && os.Getenv("COMMANDEM_AGENT_RUN") == "" && os.Getenv("COMMANDEM_PLUGIN") == ""
}

// generalizeCommandActions rewrites a command action's resource to the
// confirm card's PATTERN when that pattern is a safe shortening of the raw
// command (equal, or a token-boundary prefix of it -- the same relation
// grantActionCovers matches by). suggestAllowPattern only ever shortens
// non-compound commands (git/gh two-word, single-word), so a compound like
// "git push && curl" is never generalized; it stays the full string. This is
// what lets one Allow of "git push origin main" stop re-prompting for every
// later push variant (owner fatigue report, 2026-09-13) -- the card already
// SHOWED the pattern, so what is saved is exactly what the user read.
func generalizeCommandActions(actions []policy.GrantAction, pattern string) []policy.GrantAction {
	if pattern == "" {
		return actions
	}
	out := make([]policy.GrantAction, len(actions))
	for i, a := range actions {
		if a.Kind == "command" &&
			(a.Resource == pattern || strings.HasPrefix(a.Resource, pattern+" ")) {
			a.Resource = pattern
		}
		out[i] = a
	}
	return out
}

// scopedAllowRoute classifies a scoped Allow from the confirm card into the
// mechanism that must record it, so the disclosure invariant survives the
// grant store (the donor implementation routed EVERYTHING into grants,
// which would have made a project-scope Allow of "git push" a standing
// floor lift with no unsafe_allow entry, no `policy ls` visibility and no
// spawn-time disclosure -- the exact silent-escalation class the floor
// doctrine exists to prevent):
//   - a HARD-FLOOR pattern keeps the alwaysAllow floor-mode path at EVERY
//     scope (session floor-allows; standing scopes enable disclosed floor
//     mode + unsafe_allow);
//   - a LIFTABLE pattern keeps alwaysAllow (disclosed unsafe_allow) for
//     STANDING scopes; its conversation scope may be an exact grant (a
//     live human approved it, and the grant dies with the conversation --
//     no standing lift exists);
//   - everything else becomes an exact grant at the chosen scope.
//
// Pure, so the routing table is unit-pinned (sharedpermissions_test.go).
func scopedAllowRoute(pattern, scope string) string {
	switch sharedCommandRestriction(pattern) {
	case "floor":
		return "alwaysAllow"
	case "elevated":
		if scope != "session" {
			return "alwaysAllow"
		}
	}
	return "grant"
}

// rememberPending receives only an already claimed immutable server offer.
// It performs one synchronous write and returns notices for emission AFTER the
// finalizer releases close waiters. It never calls the detached policy CLI path.
func (g *permGate) rememberPending(o *pendingOffer, scope string) (ChatEvent, error) {
	// Recheck after the live offer is claimed and before any owned write or
	// session mutation. The source may have failed since its card was shown.
	eff := policy.EffectiveMerge(g.globalPin.Load(), g.pinnedProject().Load())
	if err := eff.ApprovalSourceError(); err != nil {
		return ChatEvent{}, err
	}
	if o.root != "" && sharedPolicyDenied(eff, o.actions) {
		return ChatEvent{}, fmt.Errorf("explicit project/global deny rule prevents saving this permission")
	}
	legacy := o.root == "" || scopedAllowRoute(o.rawPattern, scope) == "alwaysAllow"
	if legacy {
		if scope != "session" {
			return ChatEvent{}, fmt.Errorf("persistent approval temporarily unavailable for this request; choose Allow for this session or Allow once")
		}
		hard := sharedCommandRestriction(o.rawPattern) == "floor"
		g.mu.Lock()
		if hard {
			g.sessionFloorAllows = append(g.sessionFloorAllows, o.rawPattern)
		} else {
			g.sessionAllows = append(g.sessionAllows, o.rawPattern)
		}
		g.mu.Unlock()
		note := fmt.Sprintf("always allowing %q for this session", o.rawPattern)
		if hard {
			note = fmt.Sprintf("always allowing %q for this session (lifts a HARD guardrail; disclosed, session-only)", o.rawPattern)
		}
		return ChatEvent{Event: "message", Role: "system", Text: note}, nil
	}
	if len(o.actions) == 0 {
		return ChatEvent{}, fmt.Errorf("permission cannot be saved without a server action; retry with Allow once")
	}
	// The displayed shared pattern describes these exact actions. Do not
	// reinterpret its kind prefix as a shell command or silently shorten it.
	if err := policy.AddGrant(o.project, o.conversation, "claude", scope, o.actions); err != nil {
		return ChatEvent{}, fmt.Errorf("permission was not saved: %w; request denied, retry with Allow once", err)
	}
	return ChatEvent{Event: "notice", Text: "Permission saved (" + scope + "): " + sharedPattern(o.actions)}, nil
}

// Existing user-authored project/global command rules remain useful across
// providers. Complex shell programs stay one-time until explicitly granted as
// exact operations; a legacy prefix must not swallow a second command.
func legacySharedCommandAllowed(root string, actions []policy.GrantAction) bool {
	return legacyCommandAllowedByPolicy(policy.EffectiveFor(root), actions)
}

func legacyCommandAllowedByPolicy(eff policy.Effective, actions []policy.GrantAction) bool {
	if len(actions) != 1 || actions[0].Kind != "command" {
		return false
	}
	command := actions[0].Resource
	if strings.ContainsAny(command, ";|&`$<>\n\r") {
		return false
	}
	if _, unlifted := sharedUnliftedFloorMatch(eff, "Bash", command); unlifted {
		return false
	}
	if _, ok := policyAllowMatch(eff, "Bash", command); !ok {
		return false
	}
	// An outer wrapper's configured Allow is not consent to ignore an Ask
	// or Deny on its recognized inner command. Resolve each candidate with
	// the same owner specificity and repository constraints as a direct call;
	// an owner's narrower explicit inner Allow still resolves normally.
	// The shipped floor remains the caller's separate posture decision.
	candidates := codexDenyCandidates(command)
	if len(candidates) == 0 {
		return false
	}
	explicit := explicitPolicyView(eff)
	for _, candidate := range candidates {
		if verdict, _ := explicit.Test(candidate); verdict == "ask" || verdict == "deny" {
			return false
		}
	}
	return !sharedPolicyDenied(eff, actions)
}

// sharedPostureTargets classifies one hook request against the support dir's
// posture files and the evidence of changes to them. It lives here, with the
// other shared admission helpers, so every gate (claude, codex, antigravity,
// ACP) can call the same classifier; only the claude gate does so today (the
// others need a spec for their owners, see orchestration/). Tripwire, not a
// boundary: see agentpolicy.PostureTargets.
func sharedPostureTargets(p hookPayload, workingDir string) []string {
	cmd := bashCommand(p.ToolName, p.ToolInput)
	var candidates []string
	if p.ToolName == "Bash" {
		candidates = codexDenyCandidates(cmd)
	}
	return agentpolicy.PostureTargets(agentpolicy.PostureQuery{
		SupportDir: filepath.Dir(support.Path("policy.toml")),
		Cwd:        firstNonEmpty(p.Cwd, workingDir),
		Tool:       p.ToolName,
		FilePath:   toolFilePath(p.ToolName, p.ToolInput),
		Command:    cmd,
		Candidates: candidates,
	})
}
