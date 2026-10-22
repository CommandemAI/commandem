package agents

import (
	"errors"
	"os"

	"github.com/CommandemAI/commandem/internal/privacygate"
)

// ChatPrivacyPhase is a closed wire value shared with contract/vocab.json.
type ChatPrivacyPhase string

const (
	ChatPrivacyPhaseStartup      ChatPrivacyPhase = "startup"
	ChatPrivacyPhaseTurn         ChatPrivacyPhase = "turn"
	ChatPrivacyPhaseSteer        ChatPrivacyPhase = "steer"
	ChatPrivacyPhaseContinuation ChatPrivacyPhase = "continuation"
)

// ChatPrivacyIssue is a content-free description of a failed privacy check.
// Kind is blocked, review_required, or check_failed; Phase is startup, turn,
// steer, or continuation. AuditFailed is independent of the policy's original disposition.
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

// A typed prior admission proves that the ORIGINAL request was accepted. A
// later automatic continuation refusal must neither restore that original as
// unsent nor record its context as denied. This marker never changes retry policy.
type privacyContinuationFailure struct{ cause error }

func (e *privacyContinuationFailure) Error() string {
	return "privacy prevented an automatic continuation after the original request was accepted"
}
func (e *privacyContinuationFailure) Unwrap() error { return e.cause }

func privacyOriginalWasDenied(err error) bool {
	var failure *privacyPreflightFailure
	var continuation *privacyContinuationFailure
	return errors.As(err, &failure) && !errors.As(err, &continuation)
}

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
	var continuation *privacyContinuationFailure
	if errors.As(err, &continuation) {
		phase = string(ChatPrivacyPhaseContinuation)
	}
	switch ChatPrivacyPhase(phase) {
	case ChatPrivacyPhaseStartup, ChatPrivacyPhaseTurn, ChatPrivacyPhaseSteer, ChatPrivacyPhaseContinuation:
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
	if continuation != nil {
		event.Message = "The original request was already accepted. Privacy prevented the automatic continuation; that continuation was not sent. Review the project's Privacy settings before choosing how to continue."
	}
	var auditFailure interface{ PrivacyAuditCause() string }
	if errors.As(failure, &auditFailure) {
		issue.AuditFailed = true
		event.Message += " Privacy auditing could not be completed."
	}
	var guidance interface{ PrivacyOverrideGuidance() string }
	if errors.As(failure, &guidance) {
		event.Message += " " + guidance.PrivacyOverrideGuidance()
	}
	event.Privacy = issue
	return event
}

// privacyPreflight is the single agents-package path into the Data Use Gate.
// Callers place it immediately before provider process creation or, for a
// persistent chat, before writing each new user payload to that process.
func privacyPreflight(opts ChatOpts, provider, prompt string, opaqueWorkspace bool) error {
	if opts.Unattended || os.Getenv("COMMANDEM_AGENT_RUN") != "" || os.Getenv("COMMANDEM_PLUGIN") != "" {
		opts.PrivacyOverrideOrigin = ""
	}
	_, err := privacygate.Check(privacygate.Request{
		Project:               opts.Project,
		WorkingDir:            opts.WorkingDir,
		Provider:              provider,
		Account:               opts.Account,
		Prompt:                prompt,
		Unattended:            opts.Unattended,
		Acknowledged:          opts.PrivacyAcknowledged,
		OpaqueWorkspace:       opaqueWorkspace,
		PrivacyMode:           opts.PrivacyMode,
		OverrideAuthorization: opts.PrivacyAuthorization,
		OverrideOrigin:        opts.PrivacyOverrideOrigin,
		OverrideDisclose:      privacyOverrideDiscloser(opts),
		ProfileHome:           opts.PrivacyProfileHome,
		RuntimeHome:           opts.AgentHome,
	})
	if err != nil {
		return &privacyPreflightFailure{cause: err}
	}
	return nil
}
