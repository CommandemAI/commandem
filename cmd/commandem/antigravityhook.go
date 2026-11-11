package main

// cmdAntigravityPermissionHook is the hidden `commandem
// __agy-permission-hook` subcommand: the PreToolUse hook Commandem
// installs into a project's `.agents/hooks.json` (internal/agents.
// InstallAntigravityHook) for an approval-active Antigravity chat turn. agy
// invokes it once per tool call (matcher "*": every tool; the gate allows an
// explicit read-only allowlist and asks for everything else -- see
// internal/agents/antigravitytoolmap.go), BLOCKING its
// own agent loop until this process prints a decision on stdout and exits 0
// (verified against the installed agy 1.4.7 binary; see
// antigravity-hooks-canary-20261027).
//
// Reuses the EXACT claude hook's wire-forwarding helper (askProxy,
// chathook.go) once the agy-native payload is translated into that same
// {cwd, tool_name, tool_input, tool_use_id} shape
// (internal/agents.BuildAntigravityHookForward) -- this file adds only the
// Antigravity-specific scoping check and output encoding, not a second
// socket protocol.
//
// Scoping (fail-closed, never silent): the hook acts ONLY when Commandem's
// own per-turn approval socket (COMMANDEM_ANTIGRAVITY_APPROVAL_SOCK) is set
// in ITS environment -- inherited from the agy process Commandem spawned
// (proven: antigravity-hooks-canary-20261027-followup-bypass's
// marker_COMMANDEM_APPROVAL_SOCK_present fixture). Absent, the hook no-ops
// "allow": that agy process was never passed --dangerously-skip-permissions
// by Commandem in that case (a manual owner session, or a hooks.json left
// installed from an earlier chat), so agy's OWN native permission layer
// still gates the call -- the canary's turn6 proved a hook "allow" is NOT a
// bypass by itself when the native sandbox is still active. If
// COMMANDEM_AGENT_RUN=1 (the existing unattended-run marker) is ALSO
// present, the hook denies outright rather than ever present a card nobody
// can answer; by construction (capUnattendedModeFor) this combination
// should never occur, but failing closed costs nothing.
import (
	"encoding/json"
	"fmt"
	"io"
	"os"

	"github.com/CommandemAI/commandem/internal/agents"
)

func cmdAntigravityPermissionHook(args []string) int {
	payload, _ := io.ReadAll(io.LimitReader(os.Stdin, 1<<20))
	decision, reason := decideAntigravityHook(payload)
	emitAntigravityHookDecision(decision, reason)
	return 0
}

// decideAntigravityHook is the pure decision function (no I/O besides the
// socket round-trip), kept separate from cmdAntigravityPermissionHook so it
// is directly unit-testable.
func decideAntigravityHook(payload []byte) (decision, reason string) {
	sock := os.Getenv("COMMANDEM_ANTIGRAVITY_APPROVAL_SOCK")
	if sock == "" {
		return "allow", ""
	}
	// A plan-mode turn's gate never prompts, so consult it even unattended.
	if os.Getenv("COMMANDEM_AGENT_RUN") == "1" && os.Getenv("COMMANDEM_ANTIGRAVITY_PLAN_GATE") != "1" {
		return "deny", "commandem: unattended run has no live approver"
	}
	forward, ok := agents.BuildAntigravityHookForward(payload)
	if !ok {
		return "deny", "commandem: unreadable antigravity hook payload"
	}
	return askProxy(sock, forward)
}

// emitAntigravityHookDecision writes the one JSON object agy expects on
// this hook's stdout (its documented PreToolUse decision -- "allow"|"deny",
// an optional "reason"; Commandem never emits "ask"/"force_ask", since
// there is no unattended human to fall back to prompting).
func emitAntigravityHookDecision(decision, reason string) {
	out := map[string]any{"decision": decision}
	if reason != "" {
		out["reason"] = reason
	}
	b, _ := json.Marshal(out)
	fmt.Fprintln(os.Stdout, string(b))
}
