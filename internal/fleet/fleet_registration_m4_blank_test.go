package fleet

import "testing"

// Additional current-API baseline: whitespace-only AgentID is undeployed,
// never a nonempty value that can pass the runner's pre-request guard.
func TestManagedM4RegistrationBlankAgentRemainsUndeployed(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	if err := Add(Node{Name: "hosted", Kind: KindManaged, CredentialRef: "M4_SYNTHETIC_API_KEY", EnvironmentID: "environment-fixture", AgentID: " \t "}); err != nil {
		t.Fatalf("blank agent id should register as undeployed: %v", err)
	}
	node, ok := FindNode("hosted")
	if !ok || node.AgentID != "" {
		t.Errorf("blank id not normalized to undeployed: found=%v node=%+v", ok, node)
	}
}
