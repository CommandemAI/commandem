//go:build darwin || linux

package e2e

import (
	"encoding/json"
	"reflect"
	"testing"
)

// Uses the real CLI and private executable tripwires, not a mocked emitter.
// Deliberately inserting a gh probe in the catalog producer must kill this test.
func TestClisCatalogRealBinaryNoInvocation(t *testing.T) {
	f := newCapabilityInspectionCLI753(t)
	before := collaborationFileModesTree(t, f.c.home)
	out, diagnostics, code := f.run(t, nil, "clis", "--catalog", "--json")
	// Always check the tripwire, including when a producer probe failed itself.
	if !reflect.DeepEqual(before, collaborationFileModesTree(t, f.c.home)) {
		t.Fatal("catalog invoked a provider or changed private state")
	}
	var envelope map[string]json.RawMessage
	if code != 0 || diagnostics != "" || json.Unmarshal([]byte(out), &envelope) != nil || len(envelope) != 2 || string(envelope["schema_version"]) != "1" {
		t.Fatal("catalog declaration object missing", code)
	}
	var entries []struct {
		ID     string `json:"id"`
		Label  string `json:"label"`
		Models struct {
			Static       []json.RawMessage `json:"static"`
			DiscoverCmd  []string          `json:"discover_cmd"`
			EffortLevels []string          `json:"effort_levels"`
		} `json:"models"`
	}
	if json.Unmarshal(envelope["catalog"], &entries) != nil || len(entries) == 0 {
		t.Fatal("catalog declaration entries missing")
	}
	seen := map[string]bool{}
	for _, entry := range entries {
		if seen[entry.ID] || entry.ID == "" || entry.Label == "" || entry.Models.Static == nil || entry.Models.DiscoverCmd == nil || entry.Models.EffortLevels == nil {
			t.Fatal("catalog contains duplicate, incomplete or null metadata")
		}
		seen[entry.ID] = true
	}
	second, diagnostics, code := f.run(t, nil, "--catalog", "clis", "--json")
	if code != 0 || diagnostics != "" || second != out || !reflect.DeepEqual(before, collaborationFileModesTree(t, f.c.home)) {
		t.Fatal("catalog depends on invocation order or private state")
	}
}

func TestClisCatalogRealBinaryRefusesMixedModes(t *testing.T) {
	f := newCapabilityInspectionCLI753(t)
	before := collaborationFileModesTree(t, f.c.home)
	for _, args := range [][]string{
		{"clis", "--catalog"}, {"clis", "--catalog=false", "--json"},
		{"clis", "--catalog", "--json=false"}, {"clis", "--catalog", "--json", "extra"},
		{"clis", "--catalog", "--json", "--notify=false"}, {"clis", "--catalog", "--json", "--update=false"},
		{"clis", "--catalog", "--json", "--install"}, {"clis", "--catalog", "--json", "--interval=1h"},
		{"clis", "--catalog", "--json", "--inspect-capabilities=-"},
		{"clis", "--catalog", "--json", "--capability-request=-"},
		{"clis", "--catalog", "--json", "--unknown"},
		{"clis", "--catalog", "--json", "--update", "--help"},
	} {
		out, diagnostics, code := f.run(t, nil, args...)
		if code != 2 || out != "" || diagnostics != "commandem: agent_catalog invalid_invocation\n" || !reflect.DeepEqual(before, collaborationFileModesTree(t, f.c.home)) {
			t.Fatalf("catalog mixed mode was not refused before startup/probes: %v (exit %d)", args, code)
		}
	}
}
