package health

import (
	"testing"
)

func TestPruneStateDropsOnlyUnregisteredProjects(t *testing.T) {
	hs := State{SchemaVersion: CurrentSchemaVersion, Projects: map[string]ProjectState{
		"live":      {Findings: []Finding{{Check: "tests"}}},
		"dead":      {Findings: []Finding{{Check: "tests"}}},
		"also-gone": {AckedBranches: []string{"keep-me"}},
	}}
	live := map[string]bool{"live": true}

	removed := PruneState(&hs, live)

	if removed != 2 {
		t.Fatalf("removed = %d, want 2", removed)
	}
	if _, ok := hs.Projects["live"]; !ok {
		t.Fatal("registered project must survive the prune")
	}
	if len(hs.Projects) != 1 {
		t.Fatalf("projects = %v, want only live", hs.Projects)
	}
}

func TestPruneStateRefusesWithoutALiveSet(t *testing.T) {
	// An empty or nil live set means the registry could not be read or is
	// empty. Pruning against it would wipe every project's history.
	hs := State{SchemaVersion: CurrentSchemaVersion, Projects: map[string]ProjectState{"a": {}, "b": {}}}
	for _, live := range []map[string]bool{nil, {}} {
		if n := PruneState(&hs, live); n != 0 || len(hs.Projects) != 2 {
			t.Fatalf("prune with empty live set removed %d, left %d", n, len(hs.Projects))
		}
	}
}
