package agents

import (
	"errors"
	"fmt"
	"strings"
)

// CapacityError is the provider-neutral, durable classification for a turn
// refused because the PROVIDER'S MODEL BACKEND is temporarily overloaded --
// never because the caller's own Profile ran out of quota. The distinction
// is the whole point: a capacity refusal reads "try again in a moment" and
// is reasonable to retry against the SAME account on a short backoff; a
// QuotaExhaustedError reads "you hit your limit" and retrying the same
// account changes nothing until its window resets.
//
// Trigger (the accounts wizard design note (internal) unit G6, 2026-10-13): codex
// returned "Selected model is at capacity. Please try a different model."
// across two Profiles the same day Anthropic's API separately returned HTTP
// 529 "Overloaded". Neither reached a typed classification: quotaMarkers
// (quotaerror.go) correctly does not match either (they are not quota), but
// nothing else recognized them as anything more specific than an opaque
// turn failure -- so the chat UI had no way to say "this is transient, not
// a limit" instead of a flat, unexplained error.
type CapacityError struct {
	Provider string
	Detail   string
}

func (e *CapacityError) Error() string {
	if e == nil {
		return "model temporarily at capacity"
	}
	if strings.TrimSpace(e.Detail) != "" {
		return e.Detail
	}
	return fmt.Sprintf("%s is temporarily at capacity", e.Provider)
}

// capacityMarkers names a PROVIDER BACKEND OVERLOAD -- never the caller's
// own quota -- and is deliberately DISJOINT from quotaMarkers
// (quotaerror.go) by construction. Multi-word phrases only (never a bare
// status code), matching the word-boundary discipline transient.go's own
// overloaded-capacity entries already use, so an unrelated number elsewhere
// in a diagnostic can never misfire.
//
// Gemini's bare 429 / "RESOURCE_EXHAUSTED" is deliberately EXCLUDED: gemini
// spells a genuine backend-capacity refusal differently, and today a 429 or
// RESOURCE_EXHAUSTED from gemini means the Profile's OWN quota (it is
// already in quotaMarkers). Adding it here would silently relabel a real
// quota exhaustion as "try again in a moment", exactly the ambiguity this
// type exists to remove -- so gemini's marker stays quota-only.
var capacityMarkers = []string{
	"529 overloaded",    // claude: HTTP 529 (Anthropic's "Overloaded" status)
	"overloaded_error",  // claude stream-json error type
	"overloaded",        // claude's shorter prose form ("API Error: ... overloaded")
	"at capacity",       // codex: "Selected model is at capacity. Please try a different model."
	"server_overloaded", // codex_error_info field value
	"503 service unavailable",
}

func capacityMarked(lower string) bool {
	for _, marker := range capacityMarkers {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

// IsCapacityError reports whether msg names a provider backend overload (as
// opposed to any other failure, including quota exhaustion or an ordinary
// infrastructure problem). It matches ClassifyCapacityError's own table so
// the two can never drift silently -- a caller that only has raw text (the
// live chat loop, mid-stream) and a caller that has a Go error both agree.
func IsCapacityError(msg string) bool {
	if msg == "" {
		return false
	}
	return capacityMarked(strings.ToLower(msg))
}

// ClassifyCapacityError converts only provider-backend-overload failures
// into a typed, provider-neutral CapacityError. Authentication, network,
// policy, quota, and ordinary execution errors remain unchanged -- it is
// the capacity-domain sibling of ClassifyQuotaError, built the same way and
// meant to run alongside it without either stepping on the other's typed
// result: an error already classified as QuotaExhaustedError, or
// Commandem's own ErrBusy concurrency refusal, passes through untouched.
//
// This is classification only. It does not retry, wait, or fail over --
// callers decide what a CapacityError means for their own loop (see
// the accounts wizard design note (internal) D4 for the deferred, opt-in fallback).
func ClassifyCapacityError(provider string, err error) error {
	if err == nil {
		return nil
	}
	var existingQuota *QuotaExhaustedError
	if errors.As(err, &existingQuota) {
		return err
	}
	var existingCapacity *CapacityError
	if errors.As(err, &existingCapacity) {
		return err
	}
	var busy *ErrBusy
	if errors.As(err, &busy) {
		return err
	}
	detail := err.Error()
	if !capacityMarked(strings.ToLower(detail)) {
		return err
	}
	return &CapacityError{Provider: provider, Detail: detail}
}
