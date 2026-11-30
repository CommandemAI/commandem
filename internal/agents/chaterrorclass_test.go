package agents

import (
	"errors"
	"testing"
)

func TestClassifyChatError(t *testing.T) {
	for _, tc := range []struct {
		provider string
		event    ChatEvent
		cause    error
		want     string
	}{
		{"claude", ChatEvent{Event: "message", Message: "API Error: 401 Unauthorized"}, nil, ""},
		{"claude", ChatEvent{Event: "error", Message: "API Error: 401 Unauthorized"}, nil, chatErrorSignIn},
		{"codex", ChatEvent{Event: "error", Message: "connection reset by peer"}, nil, chatErrorConnection},
		{"antigravity", ChatEvent{Event: "error"}, &QuotaExhaustedError{}, chatErrorLimit},
		{"gemini", ChatEvent{Event: "error", Message: "Authentication required."}, nil, chatErrorSignIn},
		{"local", ChatEvent{Event: "error", Privacy: &ChatPrivacyIssue{}}, nil, chatErrorBlockedSend},
		{"local", ChatEvent{Event: "error"}, errors.New("fixture turn failed"), chatErrorTurnFailed},
		{"future", ChatEvent{Event: "error", Message: "unrecognized diagnostic"}, nil, chatErrorUnknown},
	} {
		if got := classifyChatError(tc.provider, tc.event, tc.cause).ErrorClass; got != tc.want {
			t.Errorf("%s %s %q: error_class = %q, want %q", tc.provider, tc.event.Event, tc.event.Message, got, tc.want)
		}
	}
}
