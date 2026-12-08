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
// review runs for actual landed commits, with pre- and post-rebase Git pins.
// beforePush rechecks the write gate after local merge hooks have finished.
func LandAndReport(w io.Writer, project, repo, agent string, push bool, afterLocal func(), remove func(*State) error, review func(State, LandingRefs, LandingRefs, error), beforePush func() error) error {
	state, err := lookupSlotOrRequired(repo, project, agent)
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
	var source, result LandingRefs
	var sourceErr, resultErr error
	var capture func(LandingRefs, error)
	if action.FF && review != nil {
		source, sourceErr = ObserveLandingRefs(*state)
		capture = func(refs LandingRefs, err error) {
			result, resultErr = refs, err
		}
	}
	if action.NoOp {
		fmt.Fprintf(w, "commandem: %s is already in sync with %s; nothing to land.\n", state.Branch, state.Trunk)
	} else {
		landed, err = landChangedWorkbench(w, *state, primary, action, capture)
		if err != nil {
			return err
		}
	}
	if landed > 0 && review != nil && (resultErr != nil || result.Head != result.MergeBase) {
		if sourceErr != nil && resultErr == nil {
			resultErr = sourceErr
		}
		review(*state, source, result, resultErr)
	}
	if afterLocal != nil {
		afterLocal()
	}
	if push && landed > 0 {
		if beforePush != nil {
			if err := beforePush(); err != nil {
				return fmt.Errorf("landed locally, but push refused: %w", err)
			}
		}
		if err := Push(primary, state.Trunk); err != nil {
			// Preserve the workbench for a push retry. The land already succeeded.
			return fmt.Errorf("landed locally, but push failed: %w", err)
		}
		fmt.Fprintf(w, "commandem: pushed %s.\n", state.Trunk)
	}

	if remove == nil {
		return nil
	}
	fresh, err := lookupSlotOrRequired(repo, project, agent)
	if err != nil {
		return err
	}
	if err := remove(fresh); err != nil {
		return fmt.Errorf("landed, but --rm could not remove it: %w", err)
	}
	fmt.Fprintf(w, "commandem: removed workbench %q (%s) after landing.\n", ProjectFor(project, agent), fresh.Branch)
	return nil
}

func landChangedWorkbench(w io.Writer, state State, primary string, action LandAction, capture func(LandingRefs, error)) (int, error) {
	landed, mergeOutput, err := land(state, primary, action, capture)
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
