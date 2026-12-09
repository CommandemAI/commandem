package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"github.com/CommandemAI/commandem/internal/brief"
	"github.com/CommandemAI/commandem/internal/squadron"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// directiveHookMarker identifies the Commandem directive-injection hook in
// Claude settings (install and uninstall match on it).
const directiveHookMarker = "__chat-permission-hook --directives"

// directiveHookEvents are the Claude hook events that carry the digest.
var directiveHookEvents = []string{"SubagentStart", "SubagentStop", "UserPromptSubmit"}

// emitDirectiveDigest is `__chat-permission-hook --directives`: it hands the
// owner's chat directives to a Task subagent (SubagentStart) and to a session
// on its first prompt (UserPromptSubmit, once per session id).
//
// Trigger: persona and chat directives reached Claude only through
// --append-system-prompt, so subagents and resumed or raw sessions missed them
// (owner rule 2026-11-17, "chat directives reach all agents"). The digest is
// brief.ChatDirectiveText, the same single source the other agents use.
// Fail open: any problem prints nothing and exits 0, so a turn is never
// blocked by this hook.
func emitDirectiveDigest(payload []byte) {
	var in struct {
		Event     string `json:"hook_event_name"`
		SessionID string `json:"session_id"`
		AgentID   string `json:"agent_id"`
		AgentType string `json:"agent_type"`
	}
	if json.Unmarshal(payload, &in) != nil {
		return
	}
	switch in.Event {
	case "SubagentStop":
		// Lifecycle only: mark the enrolled sub-agent done. No digest output.
		_ = squadron.HookSubagent(nil, squadron.SubagentHookStop, in.SessionID, in.AgentID, time.Now())
		return
	case "SubagentStart":
		// A chat's stream enroller owns its sub-agents; a raw lane's parent is
		// verified by session id (no match, no write).
		_ = squadron.HookSubagentStart(nil, in.SessionID, in.AgentID, in.AgentType, time.Now())
	case "UserPromptSubmit":
		if in.SessionID == "" || !claimDirectiveSession(in.SessionID) {
			return
		}
	default:
		return
	}
	text := brief.LoadModuleConfig().ChatDirectiveText()
	if text == "" {
		return
	}
	digest := "Standing chat directives from the owner. They apply to every reply in this conversation.\n\n" + text
	_ = json.NewEncoder(os.Stdout).Encode(map[string]any{"hookSpecificOutput": map[string]any{
		"hookEventName": in.Event, "additionalContext": digest,
	}})
}

// claimDirectiveSession records that this session got the digest and reports
// whether this call is the first. A write failure counts as not first, so a
// broken support directory cannot repeat the digest on every prompt.
func claimDirectiveSession(session string) bool {
	sum := sha256.Sum256([]byte(session))
	path := filepath.Join(support.Path("directive-hook"), hex.EncodeToString(sum[:8]))
	if _, err := os.Stat(path); err == nil {
		return false
	}
	return store.WriteAtomic(path, []byte("1\n"), 0o600) == nil
}
