package agents

import (
	"regexp"
	"strings"
)

// FailureKind values for ChatEvent.FailureKind. A small, CLOSED, additive
// vocabulary (pinned in contract/vocab.json like every other wire enum) so
// the Swift transcript can tell an ORDINARY non-zero exit -- a grep with no
// match, a red `go test`, a script that legitimately errored -- from an
// actual blocked/denied/sandboxed/timed-out/erroring call, and render only
// the latter in alarm red.
//
// TRIGGER (CLAUDE.md, 2026-10-13 evidence note): of ~120 failed shell tool
// calls across agent chats in one window, ~109 were the command's OWN
// ordinary failure, 6 were the harness's own sleep-chain guard, 4 were a
// missing timeout/tac binary (see internal/stashguard's auxShims, which
// fixes the 4), and ZERO were a guardrail/approval/sandbox denial -- yet
// every one of the 120 rendered identically red, because nothing
// distinguished them. The owner reads the ordinary 109 as alarming "bash
// failures" purely because of that undifferentiated styling.
const (
	// FailureExit: the tool ran and returned non-zero. The common case,
	// and the one this classification exists to de-alarm.
	FailureExit = "exit"
	// FailureBlocked: a policy/floor/--disallowedTools/PreToolUse denial,
	// or the harness's own guard (e.g. "Blocked: sleep ...").
	FailureBlocked = "blocked"
	// FailureDenied: a human said no on an approval card, or the card
	// expired/was cancelled before anyone answered.
	FailureDenied = "denied"
	// FailureSandbox: EPERM / "operation not permitted" / a sandbox-exec
	// denial -- the OS (or a seatbelt profile) refused the call.
	FailureSandbox = "sandbox"
	// FailureTimeout: the command itself ran out of time.
	FailureTimeout = "timeout"
	// FailureNotFound: the command binary was not found on PATH.
	FailureNotFound = "not_found"
	// FailureError: a real, unclassified failure -- the safe default for
	// anything this classifier doesn't recognize. Never silently downgraded
	// to a neutral kind; only FailureExit/FailureNotFound render neutrally.
	FailureError = "error"
)

// AllFailureKinds returns the defined FailureKind values in declaration
// order. Pinned against contract/vocab.json's tool_failure_kinds by
// TestFailureKindsMatchContract, the same lockstep pattern every other
// wire vocabulary here uses.
func AllFailureKinds() []string {
	return []string{
		FailureExit, FailureBlocked, FailureDenied, FailureSandbox,
		FailureTimeout, FailureNotFound, FailureError,
	}
}

// exitCodePattern matches the "Exit code N" prefix claude's own Bash tool
// wrapper writes, and the "exit status N" text Go's exec.ExitError.Error()
// produces (localShell's "Command failed: %v" wraps that directly). Both
// are the SAME wire signal: "the command ran and returned N."
var exitCodePattern = regexp.MustCompile(`(?i)\bexit (?:code|status) (\d+)\b`)

// classifyToolFailure classifies a failed tool_result's text into the
// closed FailureKind vocabulary above. Pure and pattern-based over text
// EVERY adapter already produces -- claude's Bash wrapper, the harness's
// own guards, Commandem's own approval/policy denial strings -- no new
// signal is invented. exitCode is an optional structured signal (codex's
// item.ExitCode); pass nil when only text is available. Callers invoke
// this ONLY when the tool actually failed (ToolError/IsError true); an
// empty FailureKind is never assigned to a successful result.
//
// Ordering matters: more specific patterns are checked before the generic
// ones they could otherwise be mistaken for (e.g. "command not found:
// timeout" must classify as not_found, not timeout; "Permission timed
// out" -- an expired approval card -- must classify as denied, not a real
// command timeout).
// ClassifyToolFailure is the exported entry point for classifyToolFailure,
// for callers outside this package that need the SAME closed vocabulary
// (e.g. an audit that re-classifies real failed tool_results from a session
// transcript, rather than live ChatEvent construction). Kept as a thin
// wrapper so the pattern table has exactly one owner.
func ClassifyToolFailure(text string, exitCode *int) string {
	return classifyToolFailure(text, exitCode)
}

func classifyToolFailure(text string, exitCode *int) string {
	t := strings.TrimSpace(text)
	lower := strings.ToLower(t)

	switch {
	case strings.Contains(lower, "command not found"):
		return FailureNotFound
	case denialRe.MatchString(t):
		// claude's own --disallowedTools / PreToolUse wall (denial.go).
		return FailureBlocked
	case strings.Contains(t, "Blocked:"):
		// the harness's own guard, e.g. the sleep-chain block:
		// "<tool_use_error>Blocked: sleep 90 followed by: ...</tool_use_error>"
		return FailureBlocked
	case strings.Contains(t, "denied by project policy"), strings.Contains(t, "denied by an explicit"):
		return FailureBlocked
	case strings.Contains(t, "hard guardrail"):
		return FailureBlocked
	case strings.Contains(t, "disabled for this chat"):
		return FailureBlocked
	case strings.Contains(t, "Permission cancelled"):
		// an approval flow aborted before anyone answered (ctx done).
		return FailureDenied
	case (strings.Contains(t, "Permission") || strings.Contains(t, "approval")) && strings.Contains(lower, "timed out"):
		// an approval card that expired before a human answered -- grouped
		// with denied (the card defaulted to no), not with a real command
		// timeout.
		return FailureDenied
	case strings.Contains(t, "Permission denied"):
		return FailureDenied
	case strings.Contains(lower, "eperm"), strings.Contains(lower, "operation not permitted"), strings.Contains(lower, "sandbox"):
		return FailureSandbox
	case strings.Contains(lower, "deadline exceeded"), strings.Contains(lower, "i/o timeout"),
		strings.Contains(lower, "etimedout"), strings.Contains(lower, "timed out"):
		return FailureTimeout
	case exitCodePattern.MatchString(t):
		return FailureExit
	case exitCode != nil && *exitCode != 0:
		return FailureExit
	default:
		return FailureError
	}
}
