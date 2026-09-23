package agents

import (
	"fmt"
	"strings"
)

// Provider CLIs report a dead sign-in as free text, and `claude auth status`
// keeps saying loggedIn while the refresh token is unusable (2026-09-23: runs
// failed for hours with "OAuth session expired and could not be refreshed"
// and nothing but the raw error surfaced). So the failure text itself is the
// signal, classified here once for the run path, the queue, and `clis`.
var authFailureMarkers = []string{
	"failed to authenticate",
	"oauth session expired",
	"oauth token has expired",
	"could not be refreshed",
	"authentication_error",
	"invalid api key",
	"please run /login",
	"not logged in",
}

// IsAuthFailure reports whether msg means the provider sign-in is unusable.
func IsAuthFailure(msg string) bool {
	m := strings.ToLower(msg)
	for _, marker := range authFailureMarkers {
		if strings.Contains(m, marker) {
			return true
		}
	}
	return false
}

// SignInFix is the in-product remedy for agent's dead sign-in.
func SignInFix(agent string) string {
	return fmt.Sprintf("run `commandem model --agent %s --sign-in` (opens native sign-in in Terminal), then retry", agent)
}

// OnAuthFailure is set by the CLI entry point to alert the owner. It stays nil
// in tests and library use, so classification never has side effects there.
var OnAuthFailure func(agent, detail string)

// claudeRunFailure builds the run error, naming the fix when the cause is a
// dead sign-in so the queue and receipts explain themselves.
func claudeRunFailure(mode, msg string) error {
	if IsAuthFailure(msg) {
		if OnAuthFailure != nil {
			OnAuthFailure("claude", msg)
		}
		return fmt.Errorf("claude (%s) failed: %s (sign-in expired: %s)", mode, msg, SignInFix("claude"))
	}
	return fmt.Errorf("claude (%s) failed: %s", mode, msg)
}
