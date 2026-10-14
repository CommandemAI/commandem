package agents

import (
	"fmt"
	"testing"
)

// TestClassifyToolFailure pins classifyToolFailure against REAL wire text
// pulled from live transcripts during the 2026-10-13 evidence sweep (see
// CLAUDE.md / toolfailure.go's doc comment), so this is a regression test
// against the actual signals the classifier must read, not invented
// fixtures.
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
			want: FailureBlocked,
		},
		{
			name: "claude disallowedTools denial with command",
			text: "Permission to use Bash with command git remote -v has been denied.",
			want: FailureBlocked,
		},
		{
			name: "claude disallowedTools denial no command",
			text: "Permission to use WebFetch has been denied.",
			want: FailureBlocked,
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
