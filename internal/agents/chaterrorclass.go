package agents

import (
	"errors"
	"regexp"
	"strings"
)

const (
	chatErrorLimit       = "limit"
	chatErrorConnection  = "connection"
	chatErrorSignIn      = "sign_in"
	chatErrorTurnFailed  = "turn_failed"
	chatErrorBlockedSend = "blocked_send"
	chatErrorUnknown     = "unknown"
)

func AllChatErrorClasses() []string {
	return []string{chatErrorLimit, chatErrorConnection, chatErrorSignIn, chatErrorTurnFailed, chatErrorBlockedSend, chatErrorUnknown}
}

var chatUnauthorized = regexp.MustCompile(`(?i)^(?:api error:\s*)?401(?:\s+unauthorized|\s*[:\-]|$)`)

// Only classify diagnostics on error events. Assistant answers and tool
// output may quote these diagnostics and are not evidence of a failed turn.
func classifyChatError(provider string, event ChatEvent, cause error) ChatEvent {
	if event.Event != "error" || event.ErrorClass != "" {
		return event
	}
	if event.Privacy != nil {
		event.ErrorClass = chatErrorBlockedSend
		return event
	}
	detail := finalProviderDiagnostic(cause)
	if detail == "" {
		detail = event.Message
	}
	message := strings.TrimSpace(strings.ToLower(detail))
	var quota *QuotaExhaustedError
	switch {
	case errors.As(cause, &quota),
		strings.HasPrefix(message, "rate limit"),
		strings.HasPrefix(message, "usage limit"),
		strings.HasPrefix(message, "quota exceeded"),
		provider == "gemini" && geminiQuotaExceeded(detail):
		event.ErrorClass = chatErrorLimit
	case !event.Capacity && (IsAuthFailure(detail) ||
		(provider == "claude" || provider == "codex" || provider == "gemini") && chatUnauthorized.MatchString(message) ||
		provider == "gemini" && (strings.HasPrefix(message, "authentication required") ||
			strings.HasPrefix(message, "api key is missing") || strings.HasPrefix(message, "unauthorized_client"))):
		event.ErrorClass = chatErrorSignIn
	case strings.Contains(message, "connection reset"),
		strings.Contains(message, "connection refused"),
		strings.Contains(message, "network is unreachable"),
		strings.Contains(message, "no such host"),
		strings.Contains(message, "broken pipe"):
		event.ErrorClass = chatErrorConnection
	case cause != nil, event.Capacity:
		event.ErrorClass = chatErrorTurnFailed
	default:
		event.ErrorClass = chatErrorUnknown
	}
	return event
}
