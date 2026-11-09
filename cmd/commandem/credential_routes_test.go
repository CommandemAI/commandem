package main

import (
	"encoding/json"
	"github.com/CommandemAI/commandem/internal/credentialroute"
	"testing"
)

func TestCredentialRoutesCLIOnlyPersistsReferencesAndExactProjectGrants(t *testing.T) {
	opGateFixtureEnv(t)
	root := opGateFixtureProject(t, "CredentialFixture", "m-12345678", "Fixture", "")
	for _, args := range [][]string{
		{"provider", "credential-add", "fixture", "--credential-ref", "keychain:fixture", "--json"},
		{"provider", "credential-grant", "fixture", "--for-project", "CredentialFixture", "--json"},
	} {
		if code, _ := execVerb(t, args...); code != 0 {
			t.Fatalf("metadata action failed: %v", args)
		}
	}
	routes, e := credentialroute.Default().List()
	if e != nil || len(routes) != 1 || len(routes[0].Grants) != 1 {
		t.Fatal("grant not stored")
	}
	if routes[0].Grants[0].Project != "CredentialFixture" || routes[0].Grants[0].Root == "" || root == "" {
		t.Fatal("grant lost exact scope")
	}
	if code, _ := execVerb(t, "provider", "credential-remove", "fixture", "--json"); code == 0 {
		t.Fatal("granted reference removed without revocation")
	}
	if code, _ := execVerb(t, "provider", "credential-grant", "fixture", "--for-project", "Credential", "--json"); code == 0 {
		t.Fatal("fuzzy project name accepted as a grant")
	}
	if code, _ := execVerb(t, "provider", "credential-revoke", "fixture", "--for-project", "CredentialFixture", "--json"); code != 0 {
		t.Fatal("revoke failed")
	}
	code, out := execVerbStdout(t, "provider", "credential-check", "fixture", "--for-project", "CredentialFixture", "--json")
	var access credentialroute.Access
	if code == 0 || json.Unmarshal([]byte(out), &access) != nil || access.Status != "denied" {
		t.Fatal("ungranted check did not return an honest denial")
	}
}
func TestCredentialRoutesRejectAgentManagementAndRawValues(t *testing.T) {
	opGateFixtureEnv(t)
	if code, _ := execVerb(t, "provider", "credential-add", "fixture", "--credential-ref", "raw-value"); code == 0 {
		t.Fatal("raw value accepted")
	}
	t.Setenv("COMMANDEM_AGENT_RUN", "1")
	if code, _ := execVerb(t, "provider", "credential-add", "fixture", "--credential-ref", "keychain:fixture"); code == 0 {
		t.Fatal("agent changed owner grants")
	}
}
