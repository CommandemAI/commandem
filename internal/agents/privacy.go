package agents

import (
	"errors"

	"github.com/CommandemAI/commandem/internal/privacygate"
)

// ChatPrivacyIssue is a content-free description of a failed privacy check.
// Kind is blocked, review_required, or check_failed; Phase is startup, turn,
// or steer. AuditFailed is independent of the policy's original disposition.
type ChatPrivacyIssue struct {
	Kind        string `json:"kind"`
	Phase       string `json:"phase"`
	AuditFailed bool   `json:"audit_failed"`
}

// Keep returned errors compatible while marking their provenance for the wire
// translator. Ordinary provider failures must never be classified by their text.
type privacyPreflightFailure struct{ cause error }

func (e *privacyPreflightFailure) Error() string { return e.cause.Error() }
func (e *privacyPreflightFailure) Unwrap() error { return e.cause }

// This separate marker records a successful event write, not merely a failed
// check. Outer stream boundaries may suppress their fallback only on this proof.
type emittedPrivacyChatError struct{ cause error }

func (e *emittedPrivacyChatError) Error() string                 { return e.cause.Error() }
func (e *emittedPrivacyChatError) Unwrap() error                 { return e.cause }
func (e *emittedPrivacyChatError) PrivacyChatEventEmitted() bool { return true }

// privacyChatEvent changes only outgoing privacy failures. It deliberately
// preserves event disposition, identity, and the original returned error chain.
func privacyChatEvent(event ChatEvent, err error, phase string) ChatEvent {
	var failure *privacyPreflightFailure
	if !errors.As(err, &failure) {
		return event
	}
	switch phase {
	case "startup", "turn", "steer":
	default:
		return event
	}
	issue := &ChatPrivacyIssue{Kind: "check_failed", Phase: phase}
	event.Message = "privacy gate check failed: this request was not sent. Review the project's Privacy settings before trying again."
	var refusal *privacygate.Refusal
	if errors.As(failure, &refusal) {
		if refusal.AckRequired {
			issue.Kind = "review_required"
			event.Message = "privacy gate requires acknowledgement: review the project's Privacy settings before trying again."
		} else {
			issue.Kind = "blocked"
			event.Message = "privacy gate blocked launch: this request was not sent. Review the project's Privacy settings."
		}
	}
	var auditFailure interface{ PrivacyAuditCause() string }
	if errors.As(failure, &auditFailure) {
		issue.AuditFailed = true
		event.Message += " Privacy auditing could not be completed."
	}
	event.Privacy = issue
	return event
}

// privacyPreflight is the single agents-package path into the Data Use Gate.
// Callers place it immediately before provider process creation or, for a
// persistent chat, before writing each new user payload to that process.
func privacyPreflight(opts ChatOpts, provider, prompt string, opaqueWorkspace bool) error {
	_, err := privacygate.Check(privacygate.Request{
		Project:         opts.Project,
		WorkingDir:      opts.WorkingDir,
		Provider:        provider,
		Account:         opts.Account,
		Prompt:          prompt,
		Unattended:      opts.Unattended,
		Acknowledged:    opts.PrivacyAcknowledged,
		OpaqueWorkspace: opaqueWorkspace,
		PrivacyMode:     opts.PrivacyMode,
	})
	if err != nil {
		return &privacyPreflightFailure{cause: err}
	}
	return nil
}
