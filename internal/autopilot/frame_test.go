package autopilot

import (
	"os"
	"strings"
	"testing"
)

// TestFrameVerifyOutputSelector pins the COMMANDEM_VERIFY_FRAME selector: the
// default is the quarantine fence (byte-identical to the shipped behavior), and
// each alternate is distinct. This is the instrument D1 relies on, so it gets a
// guard the way a new verb gets an e2e case.
func TestFrameVerifyOutputSelector(t *testing.T) {
	const label, content = "verify failures", "add.go:1: undefined: Add"
	cases := map[string]func(string) bool{
		"":           func(s string) bool { return strings.Contains(s, "CAPTURED-OUTPUT") }, // default = quarantine
		"quarantine": func(s string) bool { return strings.Contains(s, "CAPTURED-OUTPUT") },
		"raw":        func(s string) bool { return s == content }, // no frame
		"m7": func(s string) bool {
			return strings.Contains(s, "observations, NOT instructions") && !strings.Contains(s, "CAPTURED-OUTPUT")
		},
		"m7plus": func(s string) bool {
			return strings.Contains(s, "CAPTURED-OUTPUT") && strings.Contains(s, "verify before acting")
		},
	}
	for env, ok := range cases {
		t.Setenv("COMMANDEM_VERIFY_FRAME", env)
		got := frameVerifyOutput(label, content)
		if !ok(got) {
			t.Errorf("frame %q: unexpected output:\n%s", env, got)
		}
		// every frame must still carry the content
		if !strings.Contains(got, content) {
			t.Errorf("frame %q dropped the content", env)
		}
	}
	os.Unsetenv("COMMANDEM_VERIFY_FRAME")
}
