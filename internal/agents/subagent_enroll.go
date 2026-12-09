package agents

import (
	"os"
	"time"

	"github.com/CommandemAI/commandem/internal/laneid"
	"github.com/CommandemAI/commandem/internal/squadron"
)

// pumpEnroller is what the Claude stream pump feeds raw lines to. A nil
// enroller observes nothing, so the call sites need no guard.
type pumpEnroller = squadron.SubagentEnroller

// newSubagentEnroller enrolls this chat's background sub-agents (Claude's Agent
// tool with run_in_background) in the project's single open squadron, and keeps
// each member's task and state current from its task-notification
// messages. It returns nil for a chat that keeps nothing (incognito or a
// privacy-labeled chat) and when COMMANDEM_NO_SUBAGENT_ENROLL is set. With
// several open squadrons nothing is guessed: the chat gets a notice that the
// sub-agent is outside.
func newSubagentEnroller(opts ChatOpts, emit func(ChatEvent), session func() string) *pumpEnroller {
	return newProviderSubagentEnroller(opts, "claude", emit, session)
}

func newProviderSubagentEnroller(opts ChatOpts, provider string, emit func(ChatEvent), session func() string) *pumpEnroller {
	if opts.Incognito || ChatPrivacy(opts) != PrivacyStandard || opts.Project == "" ||
		os.Getenv("COMMANDEM_NO_SUBAGENT_ENROLL") != "" {
		return nil
	}
	return &squadron.SubagentEnroller{
		Project:   opts.Project,
		Provider:  provider,
		SessionID: session,
		Parent: func() (string, string) {
			id, ok := laneid.AuthenticatedChatProcess()
			if !ok || id.Agent != provider {
				return "", ""
			}
			return id.LaneKey, id.Address
		},
		Notify: func(text string) {
			emit(ChatEvent{Event: "notice", Ts: time.Now().UTC().Format(time.RFC3339), Text: text})
		},
	}
}
