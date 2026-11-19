package main

import (
	"encoding/json"
	"net/http"
	"os"
	"reflect"
	"testing"

	"github.com/CommandemAI/commandem/internal/fleet"
)

// Supplemental existing-API controls. These can also be baselined before
// treatment: no new production symbols are referenced.
func TestManagedM4RegistrationDeployPreservesFreshSurfaceConfiguration(t *testing.T) {
	calls := 0
	var fresh []fleet.Node
	m4RegistrationIsolate(t, func(r *http.Request) (*http.Response, error) {
		calls++
		// A configuration edit landed while the request was in flight. The link
		// changes only AgentID, not this freshly stored budget or another surface.
		var err error
		fresh, err = fleet.List()
		if err != nil {
			t.Error(err)
		}
		fresh[1].MaxBudgetUSD = 2.5
		fresh = append(fresh, fleet.Node{Name: "new-outpost", BaseURL: "https://new-outpost.invalid", Token: "synthetic-new-token"})
		m4RegistrationSeed(t, fresh)
		return m4RegistrationResponse(r, 200, `{"id":"agent-created-fixture","type":"agent","version":1}`), nil
	})
	m4RegistrationSeed(t, m4RegistrationNodes())
	if code := m4RegistrationDeploy(t, true, true); code != 0 || calls != 1 {
		t.Fatalf("create delivery: code=%d calls=%d", code, calls)
	}
	after, err := fleet.List()
	if err != nil {
		t.Fatal(err)
	}
	want := append([]fleet.Node(nil), fresh...)
	want[1].AgentID = "agent-created-fixture"
	if !reflect.DeepEqual(after, want) {
		t.Errorf("link replaced fresh configuration or lost other surface: got=%+v want=%+v", after, want)
	}
}

func TestManagedM4RegistrationDeployCannotReviveRemovedSurface(t *testing.T) {
	calls := 0
	var afterRemoval []byte
	m4RegistrationIsolate(t, func(r *http.Request) (*http.Response, error) {
		calls++
		if removed, err := fleet.Remove("hosted"); err != nil || !removed {
			t.Errorf("remove during create: %v %v", removed, err)
		}
		var err error
		afterRemoval, err = os.ReadFile(fleet.Path())
		if err != nil {
			t.Error(err)
		}
		return m4RegistrationResponse(r, 200, `{"id":"agent-created-fixture","type":"agent","version":1}`), nil
	})
	m4RegistrationSeed(t, m4RegistrationNodes())
	if code := m4RegistrationDeploy(t, true, true); code == 0 || calls != 1 {
		t.Errorf("link to removed surface must fail: code=%d calls=%d", code, calls)
	}
	m4RegistrationSameBytes(t, afterRemoval)
}

func TestManagedM4RegistrationDeployLinkWriteCeilingPreservesBytes(t *testing.T) {
	calls := 0
	m4RegistrationIsolate(t, func(r *http.Request) (*http.Response, error) {
		calls++
		return m4RegistrationResponse(r, 200, `{"id":"agent-created-fixture","type":"agent","version":1}`), nil
	})
	nodes := m4RegistrationNodes()
	raw, err := json.Marshal(struct {
		SchemaVersion int          `json:"schema_version"`
		Nodes         []fleet.Node `json:"nodes"`
	}{99, nodes})
	if err != nil {
		t.Fatal(err)
	}
	m4RegistrationSeed(t, nodes)
	if err := os.WriteFile(fleet.Path(), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if code := m4RegistrationDeploy(t, true, true); code == 0 || calls != 1 {
		t.Errorf("write ceiling link refusal: code=%d calls=%d", code, calls)
	}
	m4RegistrationSameBytes(t, raw)
}

func TestManagedM4RegistrationDeployReconfiguredTargetPreservesBytes(t *testing.T) {
	for _, name := range []string{"credential-reference", "environment", "default-agent"} {
		t.Run(name, func(t *testing.T) {
			calls := 0
			var reconfigured []byte
			m4RegistrationIsolate(t, func(r *http.Request) (*http.Response, error) {
				calls++
				current, err := fleet.List()
				if err != nil {
					t.Fatal(err)
				}
				switch name {
				case "credential-reference":
					current[1].CredentialRef = "OTHER_M4_SYNTHETIC_KEY"
				case "environment":
					current[1].EnvironmentID = "environment-reconfigured"
				case "default-agent":
					current[1].AgentID = "agent-selected-by-owner"
				}
				reconfigured = m4RegistrationSeed(t, current)
				return m4RegistrationResponse(r, 200, `{"id":"agent-created-fixture","type":"agent","version":1}`), nil
			})
			m4RegistrationSeed(t, m4RegistrationNodes())
			if code := m4RegistrationDeploy(t, true, true); code == 0 || calls != 1 {
				t.Errorf("stale deployment link must refuse: code=%d calls=%d", code, calls)
			}
			m4RegistrationSameBytes(t, reconfigured)
		})
	}
}
