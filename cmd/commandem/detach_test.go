package main

import (
	"testing"

	"github.com/spf13/cobra"
)

// TestMaybeDetachGuards covers the non-spawning decision branches of
// maybeDetach: not-requested proceeds, requested-without-yes is refused, and an
// already-detached child (COMMANDEM_DETACHED=1) proceeds instead of re-detaching.
// The actual re-exec (a Setsid background spawn mirroring startDetachedRun) is
// deliberately not exercised here -- it would fork a copy of the test binary.
func TestMaybeDetachGuards(t *testing.T) {
	newCmd := func(detach, yes bool) *cobra.Command {
		c := &cobra.Command{}
		c.Flags().Bool("detach", detach, "")
		c.Flags().Bool("yes", yes, "")
		return c
	}

	// --detach not set: proceed normally (handled=false).
	if handled, _ := maybeDetach(newCmd(false, false), "autopilot"); handled {
		t.Error("detach=false should proceed (handled=false)")
	}

	// --detach without --yes: refused with a usage exit, no spawn.
	if handled, code := maybeDetach(newCmd(true, false), "autopilot"); !handled || code != 2 {
		t.Errorf("detach without --yes: handled=%v code=%d, want true/2", handled, code)
	}

	// We ARE the detached child: proceed (never re-detach into a fork bomb).
	t.Setenv("COMMANDEM_DETACHED", "1")
	if handled, _ := maybeDetach(newCmd(true, true), "autopilot"); handled {
		t.Error("COMMANDEM_DETACHED=1 child should proceed (handled=false)")
	}
}
