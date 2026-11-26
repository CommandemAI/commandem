package workbench

import (
	"fmt"
	"io"
	"strings"
)

// LandAndReport lands the requested workbench and relays merge and push output.
// If remove is supplied, it receives a fresh observation after a successful
// land so the caller can remove the workbench through the normal safety path.
// afterLocal runs after local Git success, before an optional push or removal.
func LandAndReport(w io.Writer, project, repo, agent string, push bool, afterLocal func(), remove func(*State) error) error {
	state, err := LookupRequired(repo, agent)
	if err != nil {
		return err
	}
	primary, err := PrimaryDir(repo)
	if err != nil {
		return err
	}
	action, err := DecideLand(*state)
	if err != nil {
		return err
	}
	landed := 0
	if action.NoOp {
		fmt.Fprintf(w, "commandem: %s is already in sync with %s; nothing to land.\n", state.Branch, state.Trunk)
	} else {
		landed, err = landChangedWorkbench(w, *state, primary, action)
		if err != nil {
			return err
		}
	}
	if afterLocal != nil {
		afterLocal()
	}
	if push && landed > 0 {
		if err := Push(primary, state.Trunk); err != nil {
			// Preserve the workbench for a push retry. The land already succeeded.
			return fmt.Errorf("landed locally, but push failed: %w", err)
		}
		fmt.Fprintf(w, "commandem: pushed %s.\n", state.Trunk)
	}

	if remove == nil {
		return nil
	}
	fresh, err := LookupRequired(repo, agent)
	if err != nil {
		return err
	}
	if err := remove(fresh); err != nil {
		return fmt.Errorf("landed, but --rm could not remove it: %w", err)
	}
	fmt.Fprintf(w, "commandem: removed workbench %q (%s) after landing.\n", ProjectFor(project, agent), fresh.Branch)
	return nil
}

func landChangedWorkbench(w io.Writer, state State, primary string, action LandAction) (int, error) {
	landed, mergeOutput, err := Land(state, primary, action)
	mergeOutput = strings.TrimSpace(mergeOutput)
	if err != nil {
		if mergeOutput != "" {
			fmt.Fprintln(w, mergeOutput)
		}
		return 0, err
	}
	if landed == 0 {
		fmt.Fprintf(w, "commandem: %s caught up to %s (nothing of its own to land).\n", state.Branch, state.Trunk)
		return 0, nil
	}
	fmt.Fprintf(w, "commandem: landed %d commit(s) from %s onto %s; divergence is back to zero.\n", landed, state.Branch, state.Trunk)
	// Relay the fast-forward output, including the primary checkout's
	// optional post-merge installer output.
	if mergeOutput != "" {
		fmt.Fprintln(w, mergeOutput)
	}
	return landed, nil
}
