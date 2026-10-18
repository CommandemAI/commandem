package agents

import (
	"fmt"
	"os"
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

// SignInFix is the in-product remedy for agent's dead sign-in. On a headless
// Outpost node the Mac's remedy is wrong: `--sign-in` opens a native Terminal
// sign-in flow, and a node has no display to open one on. node.go sets
// COMMANDEM_NODE_RUNNER=1 on its supervised runner child (the only place this
// failure is classified off the Mac), so this names the actual node fix --
// `claude setup-token` on a machine with a browser, then export the token --
// instead of the Mac's advice (mission 506's 2026-09-24 Outpost rehearsal:
// "the node's not-logged-in hint says 'commandem model --agent claude
// --sign-in' (Mac advice); on a node it should say claude setup-token").
// Scoped to claude: no other agent has a documented node-friendly sign-in.
func SignInFix(agent string) string {
	if agent == "claude" && os.Getenv("COMMANDEM_NODE_RUNNER") != "" {
		return "run `claude setup-token` on a machine with a browser, then export CLAUDE_CODE_OAUTH_TOKEN on this node, and retry"
	}
	return fmt.Sprintf("run `commandem model --agent %s --sign-in` (opens native sign-in in Terminal), then retry", agent)
}

// OnAuthFailure is set by the CLI entry point to alert the owner. It stays nil
// in tests and library use, so classification never has side effects there.
var OnAuthFailure func(agent, detail string)

// claudeRunFailure builds the run error, naming the fix when the cause is a
// dead sign-in so the queue and receipts explain themselves.
func claudeRunFailure(mode, msg string) error {
	return claudeRunFailureAt(mode, msg, "", "")
}

func claudeRunFailureAt(mode, msg, account, home string) error {
	source := "unknown"
	// Old headless callers lack provenance. A named registry-selected home is
	// independently provable, whereas a raw label or default override is not.
	if account != "" && account != "default" {
		source = "registry_home"
	}
	if n := emitFinalAuthFailure("claude", ChatOpts{Account: account, AccountSource: source, AgentHome: home}, msg); n != nil {
		fix := n.Remedy()
		if account == "" {
			fix = SignInFix("claude")
		} // legacy error wording
		return fmt.Errorf("claude (%s) failed: %s (sign-in expired: %s)", mode, msg, fix)
	}
	return fmt.Errorf("claude (%s) failed: %s", mode, msg)
}
