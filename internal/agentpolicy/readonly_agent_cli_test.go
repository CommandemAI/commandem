package agentpolicy

import "testing"

// The interactive gate asks about every hard-floor match. Exact read-only
// agent CLI calls (owner decision 2026-11-28) must not reach it; everything
// else, including compounds, wrappers and sessions, still does.
func TestReadOnlyAgentCLIIsNotAFloorMatch(t *testing.T) {
	for _, c := range []string{"claude --help", "claude -h", "claude --version", "claude help",
		"codex --version", "gemini --help", "agy --help", "agy -h", "claude mcp --help", "codex exec --help"} {
		if f, ok := MatchFloorTool("Bash", c); ok {
			t.Errorf("%q matched the floor as %q", c, f)
		}
	}
	for _, c := range []string{"claude -p hi", "claude --help; claude -p x", "claude --help | claude -p x",
		"claude --resume", "codex exec", "codex exec hi", "agy chat", "agy", "gemini -p x",
		"claude --help x", "claude --version --debug", "grok --help", "claude --HELP", "claude --help > f"} {
		if _, ok := MatchFloorTool("Bash", c); !ok {
			t.Errorf("%q must still match the floor", c)
		}
	}
}
