package brief

import (
	"strings"

	"github.com/BurntSushi/toml"
)

// Chat-facing directives: the modules that shape how an agent talks to the
// owner (how to ask, spelling, reply format). Every supported agent must
// follow them for a seamless chat, so this file is the ONE source of their
// composed text and of how each agent receives it. Project-workflow modules
// (workbench, roadmap and the rest) are not chat-facing and stay on the
// instruction-file path.

// ChatFacingModuleIDs lists the chat-facing module ids.
var ChatFacingModuleIDs = []string{
	"ask-options", "american-spelling", "reply-headings", "no-publish",
	"causal", "name-subagents-by-role", "name-things-not-ids", "scannable-replies",
}

// chatRulesMigration is the one-time migration that turns the chat rules on
// for an install whose config was saved before they existed.
const chatRulesMigration = "chat-rules-2026-12-08"

// chatRuleKeys maps each chat rule to its config table name, to tell a rule
// the owner saved (set) from one the file never mentioned (unset).
var chatRuleKeys = map[string]string{
	"ask-options": "ask_options", "american-spelling": "american_spelling",
	"reply-headings": "reply_headings", "no-publish": "no_publish", "causal": "causal",
	"name-subagents-by-role": "name_subagents_by_role", "name-things-not-ids": "name_things_not_ids",
	"scannable-replies": "scannable_replies",
}

// applyChatRulesMigration runs chat-rules-2026-12-08 once on a stored config.
// no-publish and causal are forced on even if saved off (a safety rule and the
// causal chain should not stay off by accident). The other six come on only
// when the file never mentioned them. The stamp makes it a one-time change, so
// a later off by the owner stays off. It reports whether it changed anything.
func applyChatRulesMigration(c *ModuleConfig, md toml.MetaData) bool {
	for _, done := range strings.Fields(c.Migrations) {
		if done == chatRulesMigration {
			return false
		}
	}
	for _, id := range ChatFacingModuleIDs {
		m, ok := extraByID(id)
		if !ok {
			continue
		}
		forced := id == "no-publish" || id == "causal"
		if forced || !md.IsDefined(chatRuleKeys[id]) {
			m.get(c).Enabled = true
		}
	}
	c.Migrations = strings.TrimSpace(c.Migrations + " " + chatRulesMigration)
	return true
}

// ChatDirectiveText is the composed text of the enabled chat-facing modules,
// in module order; "" when none is enabled.
func (c ModuleConfig) ChatDirectiveText() string {
	var parts []string
	for _, m := range extraModules {
		if !isChatFacing(m.ID) || !m.get(&c).Enabled {
			continue
		}
		parts = append(parts, m.renderChat())
	}
	return strings.Join(parts, "\n\n")
}

func isChatFacing(id string) bool {
	for _, c := range ChatFacingModuleIDs {
		if c == id {
			return true
		}
	}
	return false
}

const preambleHead = "Standing chat directives from the owner. They apply to every reply in this conversation.\n\n"

// FirstTurnPreambleFor is the text to put before the first user turn of a
// chat process for an agent that reads no instruction file. Agents that read
// a file brief writes get "" (they already have it), and so does an agent with
// no chat-facing module enabled.
func FirstTurnPreambleFor(c ModuleConfig, agent string) string {
	d, ok := DeliveryFor(agent)
	if !ok || d.Channel != ChannelFirstTurnPreamble {
		return ""
	}
	text := c.ChatDirectiveText()
	if text == "" {
		return ""
	}
	return preambleHead + text + "\n\n---\n\n"
}

// FirstTurnPreamble is FirstTurnPreambleFor with the saved module config.
func FirstTurnPreamble(agent string) string {
	return FirstTurnPreambleFor(LoadModuleConfig(), agent)
}

// Delivery channels.
const (
	ChannelInstructionFile   = "instruction-file"
	ChannelFirstTurnPreamble = "first-turn-preamble"
	// ChannelPendingFile: the agent reads an instruction file brief does not
	// write yet. A new brief target would write a new file into every project,
	// so it needs an owner decision; it stays a visible gap until then.
	ChannelPendingFile = "pending-instruction-file"
)

// Delivery says how one agent receives the chat-facing directives.
type Delivery struct {
	Channel  string
	File     string // instruction-file: the file brief writes
	Wired    bool   // first-turn-preamble: the proxy hook is in place
	HookFile string // pending hook: the reserved file that needs it
	HookLine string // pending hook: the exact change
}

// proxyHook is the one hook every resume-per-turn chat adapter needs. It lives
// in a reserved file, so it is listed here as pending instead of edited.
var proxyHook = Delivery{
	Channel:  ChannelFirstTurnPreamble,
	HookFile: "internal/agents/agentproxy.go",
	HookLine: "ChatViaAgent: before the turn loop add `preamble := brief.FirstTurnPreamble(agent.Name())`; " +
		"at `runAgentTurnWithRetry(turnCtx, agent, turnOpts, sid, prompt, emitTurn)` pass `preamble + prompt` " +
		"and then set `preamble = \"\"`",
}

// deliveries is the decision for every registered agent. Agents that read no
// instruction file today (antigravity, goose, grok, muse, local, api:, acp:)
// are treated as not reading one unless repo evidence says otherwise.
var deliveries = map[string]Delivery{
	"claude":      {Channel: ChannelInstructionFile, File: "CLAUDE.md"},
	"codex":       {Channel: ChannelInstructionFile, File: "AGENTS.md"},
	"gemini":      {Channel: ChannelInstructionFile, File: "GEMINI.md"},
	"antigravity": proxyHook,
	"goose":       proxyHook,
	"grok":        proxyHook,
	"muse":        proxyHook,
	"local":       proxyHook,
	"api:":        proxyHook, // user-declared HTTP profiles
	"acp:":        proxyHook, // user-declared custom ACP agents
	// Terminal dispatch only today (no Commandem chat adapter). Each reads a
	// project instruction file that brief does not write; adding the target
	// is an owner decision (it writes a new file into every project).
	"copilot": {Channel: ChannelPendingFile, File: ".github/copilot-instructions.md",
		HookFile: "internal/brief/targets.go",
		HookLine: "proposed: add .github/copilot-instructions.md as a brief target (Copilot CLI reads it)"},
	"aider": {Channel: ChannelPendingFile, File: "a conventions file passed with --read or set in .aider.conf.yml",
		HookFile: "internal/brief/targets.go",
		HookLine: "proposed: add a conventions file target and a --read entry in .aider.conf.yml"},
}

// DeliveryFor resolves an agent id: exact first, then the api: and acp:
// classes. The bool is false for an agent with no decision.
func DeliveryFor(agent string) (Delivery, bool) {
	a := strings.ToLower(strings.TrimSpace(agent))
	if d, ok := deliveries[a]; ok {
		return d, true
	}
	for _, class := range []string{"api:", "acp:"} {
		if strings.HasPrefix(a, class) {
			return deliveries[class], true
		}
	}
	return Delivery{}, false
}
