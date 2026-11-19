// No authorization is created by this evidence projection.
package approvalexplain

import (
	"crypto/sha256"
	"encoding/json"
	"strings"

	"github.com/CommandemAI/commandem/internal/interactionevents"
)

type Explanation struct {
	SchemaVersion int        `json:"schema_version"`
	Kind          string     `json:"kind"`
	State         string     `json:"state"`
	Summary       string     `json:"summary"`
	Provider      string     `json:"provider"`
	ActionClass   string     `json:"action_class"`
	Source        string     `json:"source"`
	Scope         string     `json:"scope"`
	Surface       string     `json:"surface"`
	Sources       []Coverage `json:"coverage"`
	MatchedRows   int        `json:"matched_rows"`
	DuplicateRows int        `json:"identical_duplicate_rows"`
	Incomplete    bool       `json:"incomplete_evidence"`
	Limits        []string   `json:"limits"`
}

// Empty values reduce certainty without claiming a contradiction; distinct
// nonempty values are a contradiction. Never expose first as output directly.
type observedValue struct {
	first    string
	missing  bool
	conflict bool
}

func (o *observedValue) add(value string) {
	if value == "" {
		o.missing = true
	} else if o.first == "" {
		o.first = value
	} else if o.first != value {
		o.conflict = true
	}
}

func (o observedValue) category(allowed ...string) string {
	if o.conflict || o.missing || o.first == "" {
		return "unknown"
	}
	return safeCategory(o.first, allowed...)
}

func safeCategory(value string, allowed ...string) string {
	for _, known := range allowed {
		if value == known {
			return known
		}
	}
	return "unknown"
}

type terminalKey struct {
	eventID string
	stage   string
	attempt int
}

type terminalValues struct {
	outcome observedValue
	source  observedValue
	scope   observedValue
	surface observedValue
}

// Project compares exact local IDs without filename sanitization or substring
// matching. It serializes only fixed categories, safe counts and fixed prose.
// Recorded evidence never establishes browser ownership or a current grant.
func Project(exactID string, inputs []ReadResult) Explanation {
	out := Explanation{SchemaVersion: 1, Kind: "commandem.approval-explanation",
		State: "unobserved", Summary: "No matching approval was observed in retained evidence.",
		Provider: "unknown", ActionClass: "unknown", Source: "unknown", Scope: "unknown", Surface: "unknown",
		Sources: []Coverage{}, Limits: []string{
			"Tool identity and browser ownership remain unknown.",
			"Evidence is limited by incognito exclusion, retention, asynchronous capture, corruption, source availability and bounded source volume.",
			"A recorded lifecycle is local evidence, not proof of a currently pending request, active grant or external browser consent.",
		}}
	if exactID == "" || len(exactID) > 256 || strings.ContainsAny(exactID, " \t\r\n\x00") {
		out.Incomplete = true
		return out
	}
	var provider, action, source, scope, surface, states observedValue
	var context [6]observedValue // project/account/account-kind/session/run/turn
	terminals := map[terminalKey]*terminalValues{}
	seen := map[[32]byte]bool{}
	conflict := false
	if len(inputs) > 3 {
		out.Incomplete = true
		inputs = inputs[:3]
	}
	for _, input := range inputs {
		coverage := sanitizeCoverage(input.Coverage)
		out.Sources = append(out.Sources, coverage)
		out.Incomplete = out.Incomplete || coverage.Incomplete || coverage.Status != "readable"
		for _, event := range input.events {
			if event.Family != "approval" || event.Validate() != nil {
				continue
			}
			if privateEvidence(event) {
				out.Incomplete = true
				continue
			}
			switch event.Stage {
			case "requested", "presented", "resolved", "expired", "grant_reused":
			default:
				continue
			}
			id := event.ApprovalID
			if id == "" {
				id = event.ID
			}
			if id != exactID {
				continue
			}
			out.MatchedRows++
			encoded, err := json.Marshal(event)
			if err != nil {
				out.Incomplete = true
				continue
			}
			fingerprint := sha256.Sum256(encoded)
			if seen[fingerprint] {
				out.DuplicateRows++
				continue
			}
			seen[fingerprint] = true
			provider.add(event.Provider)
			action.add(event.ActionClass)
			for index, value := range [6]string{event.ProjectID, event.AccountID, event.AccountIDKind,
				event.SessionID, event.RunID, event.TurnID} {
				context[index].add(value)
			}
			state := terminalState(event)
			if state == "" {
				continue
			}
			states.add(state)
			source.add(event.Source)
			scope.add(event.Scope)
			surface.add(event.Surface)
			key := terminalKey{eventID: event.ID, stage: event.Stage, attempt: event.Attempt}
			group := terminals[key]
			if group == nil {
				group = &terminalValues{}
				terminals[key] = group
			}
			group.outcome.add(event.Outcome)
			group.source.add(event.Source)
			group.scope.add(event.Scope)
			group.surface.add(event.Surface)
		}
	}
	if out.MatchedRows == 0 {
		return out
	}
	for _, value := range context {
		conflict = conflict || value.conflict
	}
	conflict = conflict || provider.conflict || action.conflict || states.conflict
	for _, group := range terminals {
		conflict = conflict || group.outcome.conflict || group.source.conflict || group.scope.conflict || group.surface.conflict
	}
	if conflict {
		out.State = "inconsistent"
		out.Summary = "Recorded approval evidence is inconsistent; ownership and outcome remain unknown."
		return out
	}
	out.Provider = provider.category("claude", "codex", "gemini", "local", "apple", "antigravity", "api", "acp")
	out.ActionClass = action.category("command", "file_change", "network", "capability", "other")
	out.Source = source.category("desktop_chat", "mobile", "web_api", "notification", "home", "inbox",
		"approval_inbox", "app_menu", "command_palette", "macos_app", "cli", "policy", "timeout", "provider", "session_end")
	out.Scope = scope.category("once", "session", "project", "global", "unknown", "other")
	out.Surface = surface.category("provider", "chat", "shared_registry", "policy", "full_autonomy",
		"desktop_chat", "mobile", "web_api", "notification", "home", "inbox", "approval_inbox",
		"app_menu", "command_palette", "macos_app", "cli")
	out.State = states.first
	switch out.State {
	case "":
		out.State = "recorded_no_terminal"
		out.Summary = "Recorded Commandem approval has no observed terminal outcome."
	case "expired_timeout_deny":
		out.Summary = "Recorded Commandem approval timed out and was denied."
	case "expired_allow":
		out.Summary = "Recorded Commandem approval expired with an allow outcome."
	case "resolved_allow":
		out.Summary = "Recorded Commandem approval was allowed."
	case "resolved_deny":
		out.Summary = "Recorded Commandem approval was denied."
	case "grant_reused":
		out.Summary = "Recorded Commandem approval reused a grant at that time."
	default:
		out.State = "recorded_unknown_terminal"
		if out.Source == "provider" {
			out.Summary = "Recorded provider resolution has an unknown decision."
		} else {
			out.Summary = "Recorded approval resolution has an unknown decision."
		}
	}
	return out
}

func terminalState(event interactionevents.Event) string {
	switch event.Stage {
	case "resolved":
		switch event.Outcome {
		case "allow":
			return "resolved_allow"
		case "deny":
			return "resolved_deny"
		default:
			return "recorded_unknown_terminal"
		}
	case "expired":
		if event.Outcome == "allow" {
			return "expired_allow"
		}
		if event.Outcome == "timeout" && event.Source == "timeout" {
			return "expired_timeout_deny"
		}
		return "recorded_unknown_terminal"
	case "grant_reused":
		if event.Outcome == "allow" {
			return "grant_reused"
		}
		return "recorded_unknown_terminal"
	default:
		return ""
	}
}

func sanitizeCoverage(c Coverage) Coverage {
	if c.Source.filename() == "" {
		c.Source = "unknown"
		c.Incomplete = true
	}
	c.Status = safeCategory(c.Status, "readable", "missing", "unavailable", "refused")
	if c.Status == "unknown" {
		c.Status = "unavailable"
		c.Incomplete = true
	}
	if c.Reason != "" {
		c.Reason = safeCategory(c.Reason, "invalid_options", "platform_unavailable", "read_failed", "close_failed")
		c.Incomplete = c.Incomplete || c.Reason == "unknown"
	}
	// ReadSource already bounds these. Sanitize hand-constructed package values
	// too, so the exported projection cannot serialize arbitrary field strings.
	c.BytesRead = min(max(c.BytesRead, 0), interactionevents.DefaultMaxReadBytes)
	c.OmittedBytes = max(c.OmittedBytes, 0)
	c.OmittedRows = max(c.OmittedRows, 0)
	c.InvalidRows = max(c.InvalidRows, 0)
	c.ExpiredRows = max(c.ExpiredRows, 0)
	c.ExcludedRows = max(c.ExcludedRows, 0)
	return c
}
