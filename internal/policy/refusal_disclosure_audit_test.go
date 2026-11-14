package policy

import (
	"strings"
	"testing"
)

func TestAuditRefusedEgressLiftNamesAuthorizationCause(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	PinGlobal()
	defer UnpinGlobal()
	result := EffectiveMerge(Policy{}, Policy{UnsafeAllow: []string{"git push"}})
	text := strings.Join(result.DisclosureLines(), "\n")
	if !strings.Contains(text, "explicit owner decision") || strings.Contains(text, "hard floor, never liftable") {
		t.Fatalf("egress refusal mislabeled: %s", text)
	}
}
