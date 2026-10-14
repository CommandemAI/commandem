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
//
// FOLLOW-UP TRIGGER (owner, 2026-10-14, "i still see the red bash commands
// for simple operations like read" -- after 877f660b shipped FailureExit/
// FailureNotFound neutral rendering): a coordinator sweep of the last 80
// local claude transcripts, re-classified with the ALREADY-SHIPPED
// classifier, found 877f660b did not cover two more routine classes. Of 49
// `blocked` results, the large majority were the harness's own sleep-chain
// guard firing on a plain read ("<tool_use_error>Blocked: sleep 45 followed
// by: tail -3 log...") -- housekeeping the agent self-corrects, not a
// guardrail denial. Of 69 `error` results, most were non-Bash TOOL
// PRECONDITION rejections the agent also self-corrects on the next turn:
// "File has not been read yet. Read it first" (Edit/Write), an oversized
// Read, a stale replace string, a modified-since-read guard, a malformed
// input, or a sibling/parallel tool-call cancellation. Both classes are
// FailureUsage below. The sweep also found a PRECEDENCE bug: an ordinary
// command exit whose own OUTPUT happens to contain "Permission denied"
// (e.g. `grep: <file>: Permission denied`, exit 2), "Operation not
// permitted", or "sandbox" was classified denied/sandbox ahead of the exit
// signal, even though that text is the command's own stdout/stderr after
// claude's "Exit code N" wrapper -- not a Commandem or harness denial. See
// classifyToolFailure's ordering comment for the fix.
const (
	// FailureExit: the tool ran and returned non-zero. The common case,
	// and the one this classification exists to de-alarm.
	FailureExit = "exit"
	// FailureBlocked: a Commandem-side policy/floor denial -- project
	// policy, the hard guardrail, or an outward-capable command disabled
	// for this chat. Pre-emptive: no attempt was made at all.
	FailureBlocked = "blocked"
	// FailureDenied: a SPECIFIC attempt was declined -- a human said no on
	// an approval card, the card expired/was cancelled before anyone
	// answered, or claude's own --disallowedTools / PreToolUse wall
	// refused this particular call ("Permission to use Bash with command
	// ... has been denied.").
	FailureDenied = "denied"
	// FailureSandbox: EPERM / "operation not permitted" / a sandbox-exec
	// denial -- the OS (or a seatbelt profile) refused the call.
	FailureSandbox = "sandbox"
	// FailureTimeout: the command itself ran out of time.
	FailureTimeout = "timeout"
	// FailureNotFound: the command binary was not found on PATH, or a
	// file tool's target doesn't exist.
	FailureNotFound = "not_found"
	// FailureUsage: the agent's OWN call didn't meet a tool's precondition
	// -- the harness's sleep-chain housekeeping guard, or a file/edit/read
	// precondition rejection (unread-file-before-edit, oversized content,
	// a stale replace string, a modified-since-read guard, a malformed
	// call, a sibling/parallel tool-call cancellation). The agent corrects
	// itself on the next turn without any human involved; it is not a
	// guardrail, approval, or sandbox denial, so it renders neutrally like
	// FailureExit/FailureNotFound. See the 2026-10-14 follow-up trigger
	// above for the evidence.
	FailureUsage = "usage"
	// FailureError: a real, unclassified failure -- the safe default for
	// anything this classifier doesn't recognize. Never silently downgraded
	// to a neutral kind; only FailureExit/FailureNotFound/FailureUsage
	// render neutrally.
	FailureError = "error"
)

// AllFailureKinds returns the defined FailureKind values in declaration
// order. Pinned against contract/vocab.json's tool_failure_kinds by
// TestFailureKindsMatchContract, the same lockstep pattern every other
// wire vocabulary here uses.
func AllFailureKinds() []string {
	return []string{
		FailureExit, FailureBlocked, FailureDenied, FailureSandbox,
		FailureTimeout, FailureNotFound, FailureUsage, FailureError,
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
// Ordering, most to least specific:
//  1. not_found: a missing PATH binary or a Read target that doesn't exist.
//  2. Genuine denials: claude's --disallowedTools/PreToolUse wall
//     (denialRe) and Commandem's own policy/floor strings (denied by
//     project policy/an explicit rule, hard guardrail, disabled for this
//     chat). Checked BEFORE the generic "Blocked:" prefix (#3) so a real
//     denial is never mistaken for the harness's housekeeping guard, even
//     if its own wrapper text also happens to start with "Blocked:".
//  3. FailureUsage: the harness's own sleep-chain guard, and non-Bash tool
//     precondition rejections (Edit/Write-before-Read, an oversized Read, a
//     stale replace string, ...) -- housekeeping the agent self-corrects.
//  4. A cancelled or expired approval card. Real timeouts.
//  5. THEN exit: an "Exit code N" wrapper, or a non-nil non-zero exitCode.
//     This sits AFTER the genuine-denial and timeout checks above (so a
//     real denial/timeout is never mistaken for a plain exit) but BEFORE
//     the generic permission/sandbox substring checks below -- an ordinary
//     command that ran and returned non-zero (e.g. `grep: <file>:
//     Permission denied`, exit 2) is "exit", not "denied"/"sandbox", even
//     though its own stdout/stderr happens to contain that text. Only a
//     failure with NO exit signal at all falls through to #6.
//  6. Fallback: a bare "Permission denied" (no exit signal) reads as
//     denied; EPERM/"operation not permitted"/"sandbox" (no exit signal)
//     reads as sandbox.
//  7. Default: FailureError, the unclassified safe default.
func ClassifyToolFailure(text string, exitCode *int) string {
	return classifyToolFailure(text, exitCode)
}

func classifyToolFailure(text string, exitCode *int) string {
	t := strings.TrimSpace(text)
	lower := strings.ToLower(t)

	switch {
	case strings.Contains(lower, "command not found"):
		return FailureNotFound
	case strings.Contains(lower, "file does not exist"):
		// A Read (or similar) target that simply isn't there -- the same
		// "not found" signal as a missing PATH binary, not a real error.
		return FailureNotFound

	case denialRe.MatchString(t):
		// claude's own --disallowedTools / PreToolUse wall: a SPECIFIC call
		// was refused ("Permission to use Bash with command ... has been
		// denied."). This is a decision about THIS call, grouped with
		// FailureDenied -- not FailureBlocked, which is reserved for
		// Commandem's own pre-emptive policy/floor strings below. Checked
		// BEFORE the generic "Blocked:" prefix case so a genuine denial
		// whose own wrapper text happens to start with "Blocked:" (a
		// plausible future producer, even though today's two real
		// producers don't) is never mistaken for the harness's sleep-chain
		// housekeeping guard.
		return FailureDenied
	case strings.Contains(t, "denied by project policy"), strings.Contains(t, "denied by an explicit"):
		return FailureBlocked
	case strings.Contains(t, "hard guardrail"):
		return FailureBlocked
	case strings.Contains(t, "disabled for this chat"):
		return FailureBlocked

	case strings.Contains(t, "Blocked:"):
		// The harness's own housekeeping guard, e.g. the sleep-chain block:
		// "<tool_use_error>Blocked: sleep 90 followed by: ...</tool_use_error>".
		// The agent self-corrects next turn; this is not a Commandem/claude
		// denial, so it renders neutrally (see FailureUsage). Checked AFTER
		// the genuine-denial phrase checks above: those are more specific,
		// so a message combining both signals (e.g. a policy-denial wrapper
		// that also happens to read "Blocked: ...") is a real denial, not
		// housekeeping.
		return FailureUsage
	case strings.Contains(lower, "has not been read yet"),
		strings.Contains(lower, "exceeds maximum allowed tokens"),
		strings.Contains(lower, "exceeds the maximum allowed tokens"),
		strings.Contains(lower, "too many to read at once"),
		strings.Contains(lower, "string to replace not found"),
		strings.Contains(lower, "replace_all is false"),
		strings.Contains(lower, "file has been modified since read"),
		strings.Contains(lower, "inputvalidationerror"),
		strings.Contains(lower, "sibling tool call errored"),
		strings.Contains(lower, "cancelled: parallel tool call"):
		// Non-Bash TOOL PRECONDITION rejections: the call itself was
		// malformed or premature (Edit/Write before Read, an oversized
		// Read, a stale replace string, a modified-since-read guard, a
		// sibling/parallel tool-call cancellation). The agent corrects
		// itself next turn; no human or guardrail was involved.
		return FailureUsage

	case strings.Contains(t, "Permission cancelled"):
		// an approval flow aborted before anyone answered (ctx done).
		return FailureDenied
	case (strings.Contains(t, "Permission") || strings.Contains(t, "approval")) && strings.Contains(lower, "timed out"):
		// an approval card that expired before a human answered -- grouped
		// with denied (the card defaulted to no), not with a real command
		// timeout.
		return FailureDenied

	case strings.Contains(lower, "deadline exceeded"), strings.Contains(lower, "i/o timeout"),
		strings.Contains(lower, "etimedout"), strings.Contains(lower, "timed out"):
		return FailureTimeout

	case exitCodePattern.MatchString(t):
		return FailureExit
	case exitCode != nil && *exitCode != 0:
		return FailureExit

	case strings.Contains(t, "Permission denied"):
		return FailureDenied
	case strings.Contains(lower, "eperm"), strings.Contains(lower, "operation not permitted"), strings.Contains(lower, "sandbox"):
		return FailureSandbox
	default:
		return FailureError
	}
}
