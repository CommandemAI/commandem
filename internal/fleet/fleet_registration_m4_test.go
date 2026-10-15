package fleet

import (
	"os"
	"reflect"
	"testing"
)

// Existing APIs only: baseline this file before the validation treatment.
func TestManagedM4RegistrationAllowsUndeployed(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	existing := Node{Name: "existing", BaseURL: "https://outpost.invalid", Token: "synthetic-outpost-token", Slots: 3}
	if err := Add(existing); err != nil {
		t.Fatal(err)
	}
	before, _ := List()
	node := Node{Name: "hosted", Kind: KindManaged, CredentialRef: "M4_SYNTHETIC_API_KEY", EnvironmentID: "environment-fixture", MaxBudgetUSD: 1}
	if err := Add(node); err != nil {
		t.Fatalf("deliberately undeployed surface cannot be registered: %v", err)
	}
	after, err := List()
	if err != nil || len(after) != 2 {
		t.Fatalf("registered surfaces: %d %v", len(after), err)
	}
	if !reflect.DeepEqual(before[0], after[0]) {
		t.Errorf("registration changed existing Outpost: before=%+v after=%+v", before[0], after[0])
	}
	if after[1].AgentID != "" || after[1].EnvironmentID != node.EnvironmentID || after[1].CredentialRef != node.CredentialRef {
		t.Errorf("undeployed registration fabricated or lost fields: %+v", after[1])
	}
}

func TestManagedM4RegistrationStillValidatesRequiredFields(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*Node)
	}{
		{"credential", func(n *Node) { n.CredentialRef = "not a credential reference" }},
		{"environment", func(n *Node) { n.EnvironmentID = " " }},
		{"negative-budget", func(n *Node) { n.MaxBudgetUSD = -1 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			t.Setenv("COMMANDEM_HOME", t.TempDir())
			good := Node{Name: "hosted", Kind: KindManaged, CredentialRef: "M4_SYNTHETIC_API_KEY", EnvironmentID: "environment-fixture", AgentID: "agent-existing"}
			if err := Add(good); err != nil {
				t.Fatal(err)
			}
			before, err := os.ReadFile(Path())
			if err != nil {
				t.Fatal(err)
			}
			bad := good
			tc.mutate(&bad)
			if err := Add(bad); err == nil {
				t.Error("invalid registration accepted")
			}
			after, err := os.ReadFile(Path())
			if err != nil {
				t.Fatal(err)
			}
			if string(after) != string(before) {
				t.Error("refused registration rewrote existing surfaces")
			}
		})
	}
}
