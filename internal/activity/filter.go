package activity

// ValidKinds is the closed set of Event.Kind values a --kind/kind filter may
// name. Kept here (not re-derived from the Kind* consts) so a caller can
// validate a user-supplied value against a stable list without constructing
// one at every call site.
var ValidKinds = []string{KindCommit, KindRun, KindCheck, KindDeploy, KindInstructionChange}

// ValidSignificances is the closed set of Event.Significance values a
// --significance/significance filter may name. SignificanceNone ("") is
// deliberately NOT included: a filter asking for "feature,attention,
// maintenance" means "only classified events", and most callers would never
// think to type an empty string to ask for the unclassified remainder. A
// caller that genuinely wants unclassified events too can still pass "" in
// the list -- FilterBySignificance treats it like any other literal value --
// this list is validation guidance, not an enforced input constraint.
var ValidSignificances = []string{SignificanceFeature, SignificanceMaintenance, SignificanceAttention}

// FilterByKind keeps only events whose Kind is in want. An empty want is a
// no-op (returns events unchanged, same slice) -- "no filter requested" must
// never silently mean "show nothing". Shared by the `activity` CLI (both the
// cross-project feed and --news-json), the web /api/project/news endpoint,
// and the commandem_activity MCP tool, so the three surfaces can never
// classify the same event differently.
func FilterByKind(events []Event, want []string) []Event {
	if len(want) == 0 {
		return events
	}
	set := make(map[string]bool, len(want))
	for _, w := range want {
		set[w] = true
	}
	kept := events[:0]
	for _, e := range events {
		if set[e.Kind] {
			kept = append(kept, e)
		}
	}
	return kept
}

// FilterBySignificance keeps only events whose Significance is in want. An
// empty want is a no-op, same contract as FilterByKind.
func FilterBySignificance(events []Event, want []string) []Event {
	if len(want) == 0 {
		return events
	}
	set := make(map[string]bool, len(want))
	for _, w := range want {
		set[w] = true
	}
	kept := events[:0]
	for _, e := range events {
		if set[e.Significance] {
			kept = append(kept, e)
		}
	}
	return kept
}
