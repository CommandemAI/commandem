package missiongrade

// Action says what to do about a check that already passes on the unchanged
// project (a check that cannot tell done from not done).
type Action string

const (
	// ActionRefuse stops an unattended run before any turn is bought.
	ActionRefuse Action = "refuse"
	// ActionWarn lets a watched run proceed with a visible warning.
	ActionWarn Action = "warn"
)

// NotDiscriminatingAction is the owner's decision of 2026-11-12: a check that
// passes on the unchanged project is refused for unattended runs and warned
// about on watched ones. The callers (launch, runner, prove-red) apply it in
// later slices; the rule lives here so it is stated once.
func NotDiscriminatingAction(unattended bool) Action {
	if unattended {
		return ActionRefuse
	}
	return ActionWarn
}
