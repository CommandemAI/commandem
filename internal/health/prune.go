package health

// PruneState drops health.json entries for projects that are no longer
// registered and returns how many it removed.
//
// Trigger: the 2026-11-12 architecture red-team measured health.json at 7.26 MB
// with 1,209 project keys against 76 registered projects; 5.77 MB of it
// belonged to names that no longer exist (retired workbenches, renamed
// projects). The file is rewritten whole on every health run.
//
// live is the set of registered (and archived) project names. A nil or empty
// set means the registry could not be read or is empty, so nothing is pruned:
// pruning against a failed read would erase every project's finding history.
func PruneState(hs *State, live map[string]bool) int {
	if hs == nil || len(live) == 0 {
		return 0
	}
	removed := 0
	for name := range hs.Projects {
		if !live[name] {
			delete(hs.Projects, name)
			removed++
		}
	}
	return removed
}
