package agents

import (
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/interactionevents"
)

func newApprovalEvidence(id, project, session, provider, account, actionClass string, incognito bool) *interactionevents.ApprovalLifecycle {
	return interactionevents.NewApprovalLifecycle(interactionevents.ApprovalContext{
		ID: id, ProjectID: contentFreeToken(project), SessionID: contentFreeToken(session),
		Provider: approvalProvider(provider), AccountID: account,
		ActionClass: approvalActionClass(actionClass), Incognito: incognito,
		StartedAt: time.Now(),
	})
}

// setApprovalCommand attaches the safe command summary (binary plus first
// subcommand, no arguments) to every later stage of this approval.
func setApprovalCommand(evidence *interactionevents.ApprovalLifecycle, command string) {
	if command != "" {
		evidence.SetCommandHead(interactionevents.CommandHead(command))
	}
}

// recordApprovalWhy is recordApproval with the categorical cause that made a
// card appear (a Cause* token), so the history can say why the owner was asked.
func recordApprovalWhy(evidence *interactionevents.ApprovalLifecycle, stage, outcome, source, scope, surface, cause string) {
	_ = evidence.RecordReason(stage, outcome, approvalDecisionSource(source), approvalScope(scope), surface, cause)
}

// recordEnginePresented journals the "presented" stage for an engine card
// (Codex, Grok, Gemini, custom ACP) like the Claude gate does: the safe
// command head (binary plus first subcommand, no arguments) and the
// categorical cause that made the card appear, so `approvals --history`
// covers every engine.
func recordEnginePresented(evidence *interactionevents.ApprovalLifecycle, card ChatEvent) {
	if card.Tool == "Bash" {
		setApprovalCommand(evidence, card.approvalAuditInput)
	}
	cause := CauseUnknown
	switch {
	case card.Floor:
		cause = CauseHardFloor
	case card.approvalPolicyCause != "":
		cause = card.approvalPolicyCause
	}
	recordApprovalWhy(evidence, "presented", "", "provider", "", "chat", cause)
}

func approvalProvider(provider string) string {
	switch strings.ToLower(strings.TrimSpace(provider)) {
	case "claude", "codex", "gemini", "grok", "local", "apple", "antigravity":
		return strings.ToLower(strings.TrimSpace(provider))
	}
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(provider)), "api:") {
		return "api"
	}
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(provider)), "acp:") {
		return "acp"
	}
	return "other"
}

func recordApproval(evidence *interactionevents.ApprovalLifecycle, stage, outcome, source, scope, surface string) {
	normalizedSource := approvalDecisionSource(source)
	normalizedScope := approvalScope(scope)
	if normalizedScope == "" && stage == "resolved" && (outcome == "allow" || outcome == "deny") &&
		normalizedSource != "policy" && normalizedSource != "provider" && normalizedSource != "timeout" && normalizedSource != "session_end" && normalizedSource != "ownerless" {
		normalizedScope = "once"
	}
	_ = evidence.Record(stage, outcome, normalizedSource, normalizedScope, surface)
}

func approvalActionClass(tool string) string {
	switch strings.ToLower(strings.TrimSpace(tool)) {
	case "bash", "command", "commandexecution":
		return "command"
	case "edit", "write", "multiedit", "notebookedit", "filechange":
		return "file_change"
	case "webfetch", "websearch", "network":
		return "network"
	case "capbroker", "cap":
		return "capability"
	default:
		return "other"
	}
}

// approvalDecisionSource collapses authenticated transport labels to a stable,
// content-free vocabulary. The original source remains available to the live
// notice; the journal never persists an arbitrary string supplied by a client.
func approvalDecisionSource(source string) string {
	s := strings.ToLower(strings.TrimSpace(source))
	switch {
	case s == "":
		return "desktop_chat"
	case s == "mobile":
		return "mobile"
	case s == "web_api":
		return "web_api"
	case s == "notification":
		return "notification"
	case s == "home", s == "inbox", s == "approval_inbox", s == "app_menu", s == "command_palette", s == "macos_app":
		return s
	case s == "ownerless":
		return "ownerless"
	case s == "cli":
		return "cli"
	case strings.Contains(s, "policy") || strings.Contains(s, "grant"):
		return "policy"
	case strings.Contains(s, "timeout"):
		return "timeout"
	case strings.Contains(s, "provider"):
		return "provider"
	case strings.Contains(s, "session") || strings.Contains(s, "chat ended"):
		return "session_end"
	default:
		return "other"
	}
}

func approvalScope(scope string) string {
	switch strings.ToLower(strings.TrimSpace(scope)) {
	case "session", "project", "global", "once", "unknown":
		return strings.ToLower(strings.TrimSpace(scope))
	case "":
		return ""
	default:
		return "other"
	}
}

// contentFreeToken keeps optional identity fields valid without ever copying a
// free-form display label into the metrics journal. Empty means attribution was
// not actually observable at this seam.
func contentFreeToken(value string) string {
	value = strings.TrimSpace(value)
	if value == "" || len(value) > 256 || strings.ContainsAny(value, " \t\r\n") {
		return ""
	}
	return value
}
