package fleet

import "testing"

// Post-treatment only: references the NEW link API, so do not include this
// file in the existing-API semantic baseline before production is applied.
func TestManagedM4RegistrationLinkHonorsStoreLock(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	node := Node{Name: "hosted", Kind: KindManaged, CredentialRef: "M4_SYNTHETIC_API_KEY", EnvironmentID: "environment-fixture", AgentID: "agent-existing"}
	if err := Add(node); err != nil {
		t.Fatal(err)
	}
	m4FleetObserveWriterLock(t, func() error { return LinkManagedAgent(node, "agent-created-fixture") })
	after, ok := FindNode(node.Name)
	if !ok || after.AgentID != "agent-created-fixture" {
		t.Errorf("released link result: found=%v node=%+v", ok, after)
	}
}
