package policy

import "testing"

// Owner decision 2026-11-28: a coordinator subagent running
// `claude --help | grep x` raised a Full-mode prompt because every agent CLI
// is a hard-floor entry. Only the exact read-only forms are exempt; the
// exemption is deterministic and shared by every caller of Effective.Test.
func TestReadOnlyAgentCLIExemption(t *testing.T) {
	eff := EffectiveMerge(Policy{}, Policy{})
	exempt := []string{
		"claude --help", "claude -h", "claude --version", "claude help",
		"codex --help", "codex -h", "codex --version", "codex help",
		"gemini --help", "gemini --version", "agy --help", "agy -h", "agy --version",
		"claude mcp --help", "codex exec --help", "agy chat --help",
		"  claude   --help  ", "CLAUDE --help",
	}
	for _, c := range exempt {
		if v, r := eff.Test(c); v != "allow" {
			t.Errorf("%q: verdict %q (rule %q), want allow", c, v, r.Entry)
		}
	}
	gated := []string{
		"claude", "claude -p hi", "claude -p", "claude --resume", "claude --help x",
		"claude --help -p x", "claude --version --debug", "claude -h --dangerously-skip-permissions",
		"claude --help; claude -p x", "claude --help && claude -p x",
		"claude --help | claude -p x", "claude --help | grep x", "claude --version $(claude -p x)",
		"claude --help `claude -p x`", "claude --help > out", "claude --help\nclaude -p x",
		"claude -p x --help", "claude --help -- -p x", "codex exec", "codex exec hi", "codex", "agy chat", "agy",
		"gemini -p hi", "gemini", "agy chat --help --yolo", "codex help exec x",
		"claude help me", "claude mcp add --help x", "claude mcp -p --help",
		"grok --help", "goose --version", "claude --versions", "claude --HELP", "claude --help=x",
	}
	for _, c := range gated {
		if v, _ := eff.Test(c); v == "allow" {
			t.Errorf("%q: allowed, want the hard guardrail to keep gating it", c)
		}
	}
}

func TestReadOnlyAgentCLIDoesNotOverrideOwnerDeny(t *testing.T) {
	eff := EffectiveMerge(Policy{Deny: []string{"claude"}}, Policy{})
	if v, _ := eff.Test("claude --help"); v != "deny" {
		t.Fatalf("owner deny of claude must still refuse claude --help, got %q", v)
	}
}
