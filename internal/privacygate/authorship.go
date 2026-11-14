package privacygate

import (
	"os"
	"strings"
)

// Authorship says who composed the text a gate request carries. It is a closed
// wire vocabulary (contract/vocab.json chat_privacy_authorship). It is a noise
// filter for the owner's own typing, NOT a security boundary: a same-UID agent
// with event-post rights can click Send, and that counts as the owner. So it
// never lifts a block, never applies to unattended runs and never covers a
// credential.
type Authorship string

const (
	AuthorOwnerComposed Authorship = "owner_composed"
	AuthorOwnerRelayed  Authorship = "owner_relayed"
	AuthorAutomatic     Authorship = "automatic"
	AuthorRelayed       Authorship = "relayed"
	AuthorAgent         Authorship = "agent"
	AuthorUnknown       Authorship = "unknown"
)

// AuthorshipValues is the closed list shared with the contract.
var AuthorshipValues = []Authorship{AuthorOwnerComposed, AuthorOwnerRelayed, AuthorAutomatic, AuthorRelayed, AuthorAgent, AuthorUnknown}

// Trigger kinds recorded on receipts (contract/vocab.json privacy_trigger_kinds).
const (
	TriggerProviderLaunch   = "provider_launch"
	TriggerIncognitoEnd     = "incognito_end"
	TriggerChatTurn         = "chat_turn"
	TriggerChatStartup      = "chat_startup"
	TriggerChatSteer        = "chat_steer"
	TriggerChatContinuation = "chat_continuation"
	TriggerRunLaunch        = "run_launch"
	TriggerLLMQuery         = "llm_query"
)

// TriggerKinds is the closed list shared with the contract.
var TriggerKinds = []string{TriggerProviderLaunch, TriggerIncognitoEnd, TriggerChatTurn, TriggerChatStartup,
	TriggerChatSteer, TriggerChatContinuation, TriggerRunLaunch, TriggerLLMQuery}

// AgentProcess reports whether this process runs inside an unattended agent
// run or a plugin. Nothing it sends may claim owner authorship or an ack.
func AgentProcess() bool {
	return os.Getenv("COMMANDEM_AGENT_RUN") != "" || os.Getenv("COMMANDEM_PLUGIN") != ""
}

// ResolveAuthorship maps a client's declaration to a trusted value. Missing or
// unrecognised declarations are unknown, never owner. An unattended request or
// a process inside an agent run or plugin is forced to agent whatever it claims.
func ResolveAuthorship(declared string, unattended bool) Authorship {
	if unattended || AgentProcess() {
		return AuthorAgent
	}
	d := Authorship(strings.TrimSpace(declared))
	for _, v := range AuthorshipValues {
		if d == v && d != AuthorAgent {
			return d
		}
	}
	return AuthorUnknown
}

func (a Authorship) owner() bool { return a == AuthorOwnerComposed || a == AuthorOwnerRelayed }
