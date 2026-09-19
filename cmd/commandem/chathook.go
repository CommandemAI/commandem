package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/roles"
	"io"
	"net"
	"os"
	"time"
)

// cmdChatPermissionHook is the hidden `commandem __chat-permission-hook`
// subcommand: the PreToolUse hook the chat proxy registers with claude
// (via --settings) for interactive per-tool approval. It is NOT a
// user-facing verb — claude spawns it, once per gated tool call.
//
// Contract (verified against claude 2.1.50, see the hook-contract
// memory): claude writes the tool request as JSON on this process's
// stdin and BLOCKS its turn until this process prints a decision on
// stdout and exits 0. We forward claude's payload verbatim to the
// running proxy over its unix socket, wait for the user's Allow/Deny,
// and emit the documented hookSpecificOutput decision.
//
// Fail-closed by construction: ANY error (no socket, refused, timeout,
// malformed) yields a deny. stdout carries ONLY the decision JSON
// (claude parses it); everything else is silence. Always exits 0 so
// claude reads the decision rather than treating a non-zero exit as a
// hook failure.
func cmdChatPermissionHook(args []string) int {
	fs := flag.NewFlagSet("__chat-permission-hook", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	tierOnly := fs.Bool("tier-only", false, "apply token tiering without overriding native permissions")
	sock := fs.String("sock", "", "proxy permission socket path")
	if err := fs.Parse(args); err != nil {
		emitHookDecision("deny", "commandem: bad hook invocation")
		return 0
	}

	payload, _ := io.ReadAll(io.LimitReader(os.Stdin, 1<<20))

	if *tierOnly {
		var in struct {
			ToolName       string          `json:"tool_name"`
			ToolInput      map[string]any  `json:"tool_input"`
			PermissionMode string          `json:"permission_mode"`
			AgentID        json.RawMessage `json:"agent_id"`
			AgentType      json.RawMessage `json:"agent_type"`
			TranscriptPath string          `json:"transcript_path"`
			SessionID      string          `json:"session_id"`
			Cwd            string          `json:"cwd"`
		}
		if json.Unmarshal(payload, &in) != nil {
			emitHookDecision("deny", "commandem: invalid tier hook payload")
			return 0
		}
		dir := os.Getenv("COMMANDEM_TIER_PROJECT")
		if dir == "" {
			dir = in.Cwd
		}
		if dir == "" {
			dir, _ = os.Getwd()
		}
		cfg := agents.LoadTierConfig(dir)
		model := os.Getenv("COMMANDEM_CHAT_MODEL")
		if roles.ModelFamily(model) == "" {
			model = agents.TranscriptModel(in.TranscriptPath)
		}
		if cfg.Mode == "delegate" && roles.ModelFamily(model) == "" {
			agents.LogUnknownTierModelOnce(in.SessionID)
		}
		deny, reason := agents.TierDecision(agents.TierInput{Pref: cfg.Mode, Super: cfg.Super, Worker: cfg.Worker, SessionModel: model, Subagent: len(in.AgentID) > 0 || len(in.AgentType) > 0, PermissionMode: in.PermissionMode, ToolName: in.ToolName, ToolInput: in.ToolInput})
		if deny {
			// Commandem-managed sessions create this at spawn. A raw Claude
			// session reaches us through `commandem hooks --install`, so prepare
			// the same exclusive, never-overwrite worker definition when the
			// first denied edit proves it is needed.
			if _, err := agents.EnsureWorkerSubagent(dir, cfg.Worker); err != nil {
				reason += "; could not prepare the worker definition: " + err.Error()
			}
			agents.AuditTierDeny(dir, in.ToolName, reason)
			emitHookDecision("deny", reason)
			return 0
		}
		if warning := agents.TierReadWarning(dir, in.ToolName, in.ToolInput, cfg.ReadCap); warning != "" {
			_ = json.NewEncoder(os.Stdout).Encode(map[string]any{"systemMessage": warning, "hookSpecificOutput": map[string]any{"hookEventName": "PreToolUse", "additionalContext": warning}})
		}
		return 0
	}
	decision, reason := askProxy(*sock, payload)
	emitHookDecision(decision, reason)
	return 0
}

// askProxy round-trips the claude payload to the proxy and returns its
// decision. Any failure -> deny (fail-closed).
func askProxy(sock string, payload []byte) (decision, reason string) {
	if sock == "" {
		return "deny", "commandem: no permission socket"
	}
	conn, err := net.DialTimeout("unix", sock, 5*time.Second)
	if err != nil {
		return "deny", "commandem: chat proxy not reachable"
	}
	defer conn.Close()
	// Generous ceiling: the proxy is authoritative at ~5min and the
	// claude hook `timeout` is 600s; 9min keeps us inside both so we
	// return a clean decision rather than being killed.
	conn.SetDeadline(time.Now().Add(9 * time.Minute))

	if _, err := conn.Write(append(trimNL(payload), '\n')); err != nil {
		return "deny", fmt.Sprintf("commandem: could not relay permission request: %v", err)
	}
	line, err := bufio.NewReader(conn).ReadBytes('\n')
	if err != nil && len(line) == 0 {
		return "deny", "commandem: no decision from chat proxy"
	}
	var d struct {
		Decision string `json:"decision"`
		Reason   string `json:"reason"`
	}
	if json.Unmarshal(line, &d) != nil {
		return "deny", "commandem: unreadable decision"
	}
	if d.Decision != "allow" { // fail-closed: only explicit allow allows
		if d.Reason == "" {
			d.Reason = "commandem: denied"
		}
		return "deny", d.Reason
	}
	return "allow", d.Reason
}

// emitHookDecision writes the one JSON object claude expects on the
// hook's stdout for a PreToolUse decision.
func emitHookDecision(decision, reason string) {
	out := map[string]any{
		"hookSpecificOutput": map[string]any{
			"hookEventName":            "PreToolUse",
			"permissionDecision":       decision,
			"permissionDecisionReason": reason,
		},
	}
	b, _ := json.Marshal(out)
	fmt.Fprintln(os.Stdout, string(b))
}

func trimNL(b []byte) []byte {
	for len(b) > 0 && (b[len(b)-1] == '\n' || b[len(b)-1] == '\r') {
		b = b[:len(b)-1]
	}
	return b
}
