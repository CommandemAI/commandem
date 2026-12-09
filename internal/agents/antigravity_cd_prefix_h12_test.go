package agents

import "testing"

// H1/H2 (security review grok1): a glob after the cd, or a `..` that a symlink
// can redirect, must keep the command unclassifiable.
func TestAntigravityCDPrefixGlobAndSymlinkDotDotStayUncertain(t *testing.T) {
	for _, tt := range []struct {
		command   string
		uncertain bool
	}{
		{"cd .agents && rm -rf ./*", true},
		{"cd .agents && echo x > hooks.jso?", true},
		{"cd .agents && rm hooks.js[o]n", true},
		{"cd decoy/../.agents && git restore .", true},
		{"cd decoy/.. && git restore .", true},
		// Controls: ordinary literal prefixes stay classified.
		{"cd sub/dir && git show --stat", false},
		{"cd .agents && git status", false},
		{"cd sub/dir && rm -rf build", false},
		{"cd sub/dir && ls 'a*b'", false},
	} {
		got := antigravityAnalyzeShellDepth(tt.command, 0, false)
		if got.Uncertain != tt.uncertain {
			t.Errorf("%q: uncertain=%t, want %t", tt.command, got.Uncertain, tt.uncertain)
		}
	}
}
