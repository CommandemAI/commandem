package correction

import (
	"strings"

	"github.com/CommandemAI/commandem/internal/memory"
	"github.com/CommandemAI/commandem/internal/privacy"
	"github.com/CommandemAI/commandem/internal/registry"
)

// OwnerChatTurn is evidence from the authenticated owner-turn boundary. The
// caller supplies the live binding and designation; transcript contents do
// not establish either.
type OwnerChatTurn struct {
	Project, Agent, Account, SessionID string
	Text                               string
	Mode                               privacy.Mode
	Authenticated                      bool
	OwnerComposed                      bool
	Designated                         bool
}

// LiveChatRecipient is an exact live chat binding with current privacy.
type LiveChatRecipient struct {
	Project, Address string
	Mode             privacy.Mode
}

type OwnerChatCapture struct {
	Entry      memory.Entry
	Recipients []LiveChatRecipient
}

// PlanOwnerChatCapture admits and routes one designated owner correction.
func PlanOwnerChatCapture(configs []registry.ProjectConfig, turn OwnerChatTurn, live []LiveChatRecipient) (OwnerChatCapture, bool) {
	body := strings.TrimSpace(turn.Text)
	if !turn.Authenticated || !turn.OwnerComposed || !turn.Designated || turn.Mode != privacy.ModeStandard ||
		body == "" || strings.TrimSpace(turn.SessionID) == "" {
		return OwnerChatCapture{}, false
	}
	plan, err := Resolve(configs, turn.Project, false)
	if err != nil || plan.Scope != ScopeProject {
		return OwnerChatCapture{}, false
	}
	eligible := make(map[string]bool, len(plan.Recipients))
	for _, project := range configs {
		if BaseOf(project.Name, configs) == plan.Base && shares(configs, project) {
			eligible[project.Name] = true
		}
	}
	capture := OwnerChatCapture{Entry: memory.Entry{
		Kind: memory.KindCorrection, Project: plan.Base, BaseProject: plan.Base, Scope: plan.Scope,
		Agent: turn.Agent, Account: turn.Account, SessionID: turn.SessionID, Text: body,
	}}
	seen := make(map[string]bool, len(live))
	for _, candidate := range live {
		if candidate.Mode == privacy.ModeStandard && eligible[candidate.Project] &&
			strings.TrimSpace(candidate.Address) != "" && !seen[candidate.Address] {
			seen[candidate.Address] = true
			capture.Recipients = append(capture.Recipients, candidate)
		}
	}
	return capture, true
}
