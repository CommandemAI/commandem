package agentaccount

import (
	"path/filepath"
	"testing"
)

// Grok documents GROK_HOME's default as ~/.grok (user-guide/05-configuration.md).
// With nothing selected, the implicit default profile must resolve to it and
// deliver it as the runtime root instead of refusing the first chat.
func TestGrokUnsetHomeDefaultsToNativeGrokDir(t *testing.T) {
	for _, blank := range []bool{false, true} {
		f := grokPrepR1New(t)
		if blank {
			t.Setenv("GROK_HOME", "  ")
		}
		want := grokPrepR1PrivateDir(t, filepath.Join(f.home, ".grok"))
		for _, requested := range []string{"", DefaultName} {
			p, err := Resolve("grok", requested)
			if err != nil || p.Home != want {
				t.Fatalf("Resolve(%q) = %q, %v; want %q", requested, p.Home, err, want)
			}
			if got := p.RuntimeHome("grok"); got != want {
				t.Fatalf("RuntimeHome = %q, want %q", got, want)
			}
		}
	}
}
