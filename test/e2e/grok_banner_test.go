package e2e

import (
	"path/filepath"
	"strings"
	"testing"
)

// The banner must describe Grok's real posture, not codex-style sandbox text.
func TestGrokChatPostureBannerIsAccurate(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	stderr, _, _, _ := grokTurn(t, c, filepath.Join(c.home, "Code", "grok-defaults", "effect.txt"), "deny", nil, nil)
	for _, want := range []string{"approval gate", "workspace sandbox", "Linux"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("banner missing %q: %s", want, stderr)
		}
	}
	if strings.Contains(stderr, "network/egress blocked") || strings.Contains(stderr, "FULL access") {
		t.Errorf("banner still carries a false posture: %s", stderr)
	}
}
