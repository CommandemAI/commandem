package continuation

import "strings"

// AutomaticReason is explanatory metadata, never sender authority or consent.
// In particular operator_note does NOT mean the owner wrote the note: the
// body header says who did ("[note from @lane]" for a lane, "[operator from
// the owner]" only for a confirmed owner note).
type AutomaticReason string

const (
	AutomaticOperatorNote    AutomaticReason = "operator_note"
	AutomaticIdleContinue    AutomaticReason = "idle_continue"
	AutomaticQuotaResume     AutomaticReason = "quota_resume"
	AutomaticContextRetry    AutomaticReason = "context_retry"
	AutomaticReconnect       AutomaticReason = "reconnect"
	AutomaticRestoredMessage AutomaticReason = "restored_message"
	AutomaticProviderRetry   AutomaticReason = "provider_retry"
	AutomaticRoutedMessage   AutomaticReason = "routed_message"
	AutomaticDeferredMessage AutomaticReason = "deferred_message"
	// AutomaticRestartBrief marks the first turn of a chat restarted with a
	// deterministic brief instead of a second compaction.
	AutomaticRestartBrief AutomaticReason = "restart_brief"
)

const automaticLead = "⟳ commandem automatic v1: "

func (reason AutomaticReason) Valid() bool {
	switch reason {
	case AutomaticOperatorNote, AutomaticIdleContinue, AutomaticQuotaResume,
		AutomaticContextRetry, AutomaticReconnect, AutomaticRestoredMessage,
		AutomaticProviderRetry, AutomaticRoutedMessage, AutomaticDeferredMessage,
		AutomaticRestartBrief:
		return true
	}
	return false
}

// AutomaticEnvelope leaves the supplied body unchanged. An invalid reason
// cannot produce a recognized marker or silently change ordinary text.
func AutomaticEnvelope(reason AutomaticReason, body string) string {
	if !reason.Valid() {
		return body
	}
	return automaticLead + string(reason) + "\n\n" + body
}

// SplitAutomaticEnvelope recognizes one outer prefix only. Unknown, incomplete
// and interior forms remain literal, including all their original bytes.
func SplitAutomaticEnvelope(text string) (AutomaticReason, string, bool) {
	if !strings.HasPrefix(text, automaticLead) {
		return "", text, false
	}
	reason, body, ok := strings.Cut(text[len(automaticLead):], "\n\n")
	if !ok || !AutomaticReason(reason).Valid() {
		return "", text, false
	}
	return AutomaticReason(reason), body, true
}

// ComposeAutomaticInput keeps the explanatory outer prefix at byte zero while
// inserting recovered context before the otherwise untouched original body.
func ComposeAutomaticInput(text, seed string) string {
	if reason, body, ok := SplitAutomaticEnvelope(text); ok {
		return AutomaticEnvelope(reason, seed+body)
	}
	return seed + text
}

// HasMeaningfulAutomaticInput examines original input, never seed-added text.
// This loop is bounded by input length: each recognized prefix removes at
// least len(automaticLead)+len("\n\n") bytes. It does not rewrite the payload.
func HasMeaningfulAutomaticInput(text string) bool {
	for {
		_, body, ok := SplitAutomaticEnvelope(text)
		if !ok {
			return strings.TrimSpace(text) != ""
		}
		text = body
	}
}
