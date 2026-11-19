package agents

import (
	"fmt"
	"testing"
)

// TestClassifyToolFailure pins classifyToolFailure against REAL wire text
// pulled from live transcripts during the 2026-10-13 evidence sweep (see
// CLAUDE.md / toolfailure.go's doc comment), PLUS the 2026-10-14 follow-up
// sweep (owner: "i still see the red bash commands for simple operations
// like read") that found the sleep-chain guard, non-Bash tool precondition
// rejections, and a permission/sandbox-substring precedence bug were still
// rendering ordinary agent self-corrections in alarm red. Fixtures are
// representative reconstructions of the quoted wire text, not verbatim
// transcript excerpts (no path/host/account data is reproduced).
func TestClassifyToolFailure(t *testing.T) {
	cases := []struct {
		name string
		text string
		exit *int
		want string
	}{
		{
			name: "ordinary grep-no-match style exit",
			text: "Exit code 1\n            draft: draft, assistant: assistant, priorUser: priorUser)\n    }",
			want: FailureExit,
		},
		{
			name: "ordinary go test red",
			text: "Exit code 1\nFAIL\tgithub.com/CommandemAI/commandem/internal/agents\t0.412s",
			want: FailureExit,
		},
		{
			name: "local shell exec.ExitError wrapping",
			text: "Command failed: exit status 1\nno such file",
			want: FailureExit,
		},
		{
			name: "sleep-chain harness guard",
			text: "<tool_use_error>Blocked: sleep 90 followed by: echo done. To wait for a condition, use Monitor with an until-loop (e.g. `until <check>; do sleep 2; done`). To wait for a command you started, use run_in_background: true. Do not chain shorter sleeps to work around this block.</tool_use_error>",
			// CHANGED 2026-10-14: this is the harness's own housekeeping on
			// an otherwise-simple read, not a guardrail denial -- the agent
			// self-corrects next turn. Neutral FailureUsage, not FailureBlocked.
			want: FailureUsage,
		},
		{
			name: "sleep-chain harness guard on a plain read (trigger's own example)",
			text: "<tool_use_error>Blocked: sleep 45 followed by: tail -3 log.txt. To wait for a condition, use Monitor with an until-loop.</tool_use_error>",
			want: FailureUsage,
		},
		{
			// 2026-10-14 integration finding (cmd/commandem's
			// TestTraceDistinguishesOrdinaryExitsFromRealFailures went red
			// once "usage" joined ownereye.OrdinaryFailureKinds): a
			// wrapper that leads with "Blocked:" but ALSO names a genuine
			// Commandem policy denial must classify as FailureBlocked, not
			// the harness's housekeeping FailureUsage -- otherwise a real
			// policy enforcement event renders as an innocuous "retried"
			// in trace/owner-eye instead of keeping its alarm mark.
			name: "Blocked: prefix combined with a genuine policy denial",
			text: "<tool_use_error>Blocked: git push is denied by project policy</tool_use_error>",
			want: FailureBlocked,
		},
		{
			name: "claude disallowedTools denial with command",
			text: "Permission to use Bash with command git remote -v has been denied.",
			// CHANGED 2026-10-14: a SPECIFIC call was refused, grouped with
			// FailureDenied; FailureBlocked is now reserved for Commandem's
			// own pre-emptive policy/floor strings (see those cases below).
			want: FailureDenied,
		},
		{
			name: "claude disallowedTools denial no command",
			text: "Permission to use WebFetch has been denied.",
			want: FailureDenied,
		},
		{
			name: "local tool policy denial",
			text: "Permission denied by project policy.",
			want: FailureBlocked,
		},
		{
			name: "gemini policy denial",
			text: "Permission denied by project policy",
			want: FailureBlocked,
		},
		{
			name: "local hard-floor denial",
			text: "Permission denied: this command is on Commandem's hard guardrail. Arm one-time overrides to ask for it.",
			want: FailureBlocked,
		},
		{
			name: "local elevated-disabled denial",
			text: "Permission denied: this outward-capable command is disabled for this chat. Enable elevated approvals to ask for it.",
			want: FailureBlocked,
		},
		{
			name: "user denied on an approval card",
			text: "Permission denied by the user.",
			want: FailureDenied,
		},
		{
			name: "gemini approval card expired",
			text: "Permission timed out",
			want: FailureDenied,
		},
		{
			name: "local approval card expired",
			text: "Permission timed out and was denied.",
			want: FailureDenied,
		},
		{
			name: "approval flow cancelled mid-turn",
			text: "Permission cancelled because the turn stopped.",
			want: FailureDenied,
		},
		{
			name: "gemini bare permission denied",
			text: "Permission denied",
			want: FailureDenied,
		},
		{
			name: "sandbox mkdir EPERM",
			text: "EPERM: operation not permitted, mkdir '/private/tmp/claude-501/x'",
			want: FailureSandbox,
		},
		{
			name: "macOS missing timeout binary",
			text: "Exit code 127\n(eval):1: command not found: timeout",
			want: FailureNotFound,
		},
		{
			name: "macOS missing tac binary",
			text: "Exit code 127\n(eval):1: command not found: tac",
			want: FailureNotFound,
		},
		{
			name: "real command timeout via our own shim",
			text: "Exit code 124\ncommandem-timeout: command timed out",
			want: FailureTimeout,
		},
		{
			name: "generic deadline exceeded",
			text: "context deadline exceeded",
			want: FailureTimeout,
		},
		{
			name: "unclassified real error",
			text: "panic: runtime error: index out of range",
			want: FailureError,
		},
		{
			name: "codex structured exit code, unmatched text",
			text: "some output with no recognizable marker",
			exit: intp(2),
			want: FailureExit,
		},
		{
			name: "empty text with no exit code -- safe default",
			text: "",
			want: FailureError,
		},

		// --- 2026-10-14 follow-up: FailureUsage (non-Bash tool preconditions) ---
		{
			name: "edit before read",
			text: "File has not been read yet. Read it first before using the Edit tool.",
			want: FailureUsage,
		},
		{
			name: "write before read",
			text: "File has not been read yet. Read it first.",
			want: FailureUsage,
		},
		{
			name: "oversized read needs offset/limit",
			text: "File content (82000 tokens) exceeds maximum allowed tokens (25000). Use offset and limit parameters to read specific portions of the file.",
			want: FailureUsage,
		},
		{
			name: "pdf too many pages",
			text: "This PDF has 847 pages, which is too many to read at once. Please specify a smaller page range.",
			want: FailureUsage,
		},
		{
			name: "edit string to replace not found",
			text: "String to replace not found in file.",
			want: FailureUsage,
		},
		{
			name: "edit ambiguous replace_all false",
			text: "Found 3 matches of the string to replace, but replace_all is false. To replace all occurrences, set replace_all to true.",
			want: FailureUsage,
		},
		{
			name: "file modified since read",
			text: "File has been modified since read, either by the user or by a linter. Read it again before attempting to write it.",
			want: FailureUsage,
		},
		{
			name: "input validation error",
			text: "InputValidationError: tool_use ids were found without tool_result blocks immediately after",
			want: FailureUsage,
		},
		{
			name: "sibling tool call errored",
			text: "This tool call was cancelled because a sibling tool call errored.",
			want: FailureUsage,
		},
		{
			name: "cancelled parallel tool call",
			text: "Cancelled: parallel tool call aborted because another call in the batch failed.",
			want: FailureUsage,
		},
		{
			name: "read target does not exist maps to not_found, not usage",
			text: "File does not exist.",
			want: FailureNotFound,
		},

		// --- 2026-10-14 follow-up: precedence fix (exit beats a permission/
		// sandbox substring inside the command's OWN output) ---
		{
			name: "grep permission denied is the command's own output, not a denial",
			text: "grep: /some/file: Permission denied\nExit code 2",
			want: FailureExit,
		},
		{
			name: "chmod operation not permitted is the command's own output, not a sandbox denial",
			text: "chmod: /some/file: Operation not permitted\nExit code 1",
			want: FailureExit,
		},
		{
			name: "the word sandbox appearing in ordinary command output",
			text: "error: sandbox violation logged to audit.log\nExit code 1",
			want: FailureExit,
		},
		{
			name: "structured exit code also beats a permission substring with no text wrapper",
			text: "stderr: Permission denied while writing cache file",
			exit: intp(2),
			want: FailureExit,
		},
		{
			name: "timeout still outranks exit even with an exit-code wrapper",
			text: "Command timed out after 120000ms\nExit code 143",
			want: FailureTimeout,
		},
		{
			name: "explicit Commandem denial still outranks exit even with an exit-code wrapper",
			text: "Permission denied: this command is on Commandem's hard guardrail.\nExit code 1",
			want: FailureBlocked,
		},
		{
			name: "real sandbox EPERM with no exit signal at all stays sandbox",
			text: "EPERM: operation not permitted, connect",
			want: FailureSandbox,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := classifyToolFailure(tc.text, tc.exit); got != tc.want {
				exitDesc := "nil"
				if tc.exit != nil {
					exitDesc = fmt.Sprintf("&%d", *tc.exit)
				}
				t.Errorf("classifyToolFailure(%q, %s) = %q, want %q", tc.text, exitDesc, got, tc.want)
			}
		})
	}
}

func intp(n int) *int { return &n }
