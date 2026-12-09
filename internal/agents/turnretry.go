package agents

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// Only an explicit start error RESPONSE proves that this attempt's input
// was not admitted. A thread ID alone, a timeout or missing/malformed ACK
// does not establish either admission state.
type codexTurnAdmission uint8

const (
	codexTurnRejected codexTurnAdmission = iota + 1
	codexTurnAdmitted
)

type codexTurnAdmissionFailure struct {
	state    codexTurnAdmission
	cause    error
	capacity *CapacityError
	quota    *QuotaExhaustedError
}

func (e *codexTurnAdmissionFailure) Error() string { return e.cause.Error() }

// Keep both the original RPC cause and the existing capacity classification
// available through errors.As; neither raw errors nor typed causes are lost.
func (e *codexTurnAdmissionFailure) Unwrap() []error {
	causes := []error{e.cause}
	if e.quota != nil {
		causes = append(causes, e.quota)
	}
	if e.capacity != nil {
		causes = append(causes, e.capacity)
	}
	return causes
}
func codexAdmissionFailure(state codexTurnAdmission, account string, cause error) error {
	// Real RPC failures are raw. Preserve the existing quota-first domain
	// precedence before capacity, as well as the exact original RPC cause.
	classified := ClassifyQuotaError("codex", account, cause)
	var quota *QuotaExhaustedError
	errors.As(classified, &quota)
	var capacity *CapacityError
	errors.As(ClassifyCapacityError("codex", classified), &capacity)
	return &codexTurnAdmissionFailure{state: state, cause: cause, quota: quota, capacity: capacity}
}

const turnRetryContinuationPrompt = "The model was temporarily unavailable. Please continue the previously accepted request from where you left off."

// This first bounded slice retries ONLY watched Codex capacity failures with
// explicit admission evidence. Other transports and uncertain start outcomes
// retain their existing one-attempt behavior rather than assume idempotency.
func runAgentTurnWithRetry(ctx context.Context, agent TurnAgent, opts ChatOpts, resumeID, text string, emit func(ChatEvent)) (string, error) {
	if agent.Name() != "codex" || !codexWatchedTransport(opts) {
		return runAgentTurnPersona(ctx, agent, opts, resumeID, text, emit)
	}
	policy := reconnectPolicyFromEnv()
	sid, prompt := resumeID, text
	originalAdmitted := false
	for retries := 0; ; {
		next, err := runAgentTurnPreflighted(ctx, agent, opts, sid, prompt, emit)
		if next != "" {
			sid = next
		}
		if err == nil {
			return next, nil
		}
		if ctx.Err() != nil {
			return next, ctx.Err()
		}
		var privacyFailure *privacyPreflightFailure
		if originalAdmitted && errors.As(err, &privacyFailure) {
			return next, &privacyContinuationFailure{cause: err}
		}
		var failed *codexTurnAdmissionFailure
		var capacity *CapacityError
		if !errors.As(err, &failed) || !errors.As(err, &capacity) || sid == "" {
			return next, err
		}
		// Reject any accidentally constructed unknown state rather than continue
		// an input whose admission has not actually been demonstrated.
		switch failed.state {
		case codexTurnRejected: // Keep this attempt's prompt EXACTLY, even if it is already a continuation.
		case codexTurnAdmitted:
			// Only typed admission, never a session ID or prompt text, grants
			// this provenance; legacy nil-grant error behavior stays unchanged.
			if opts.PrivacyAuthorization != nil {
				originalAdmitted = true
				opts.privacyRecoveryContinuation = true
			}
			prompt = turnRetryContinuationPrompt
			// The accepted turn already owns its images. Only a known
			// rejection retries the original payload with attachments.
			opts.codexImageAttachments = nil
			opts = privacyAutomaticOpts(opts, "turn")
		default:
			return next, err
		}
		if retries >= policy.MaxAttempts {
			return next, fmt.Errorf("%w (gave up after %d reconnect attempts)", err, retries)
		}
		retries++
		delay := reconnectBackoff(retries, policy, nil)
		emit(ChatEvent{Event: "reconnecting", Ts: nowRFC(), Message: err.Error(), Attempt: retries, MaxAttempts: policy.MaxAttempts, RetryInSeconds: int((delay + time.Second/2) / time.Second)})
		if !reconnectWait(ctx, delay, nil) {
			return next, ctx.Err()
		}
	}
}
