package main

import (
	"testing"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/agents"
)

// modeCmd builds a cobra command carrying a --mode string flag (default
// "plan"), parses args against it, and returns it -- the cobra equivalent
// of the old flag.FlagSet setup, so resolveModeCobra can be exercised.
func modeCmd(t *testing.T, args ...string) *cobra.Command {
	t.Helper()
	c := &cobra.Command{}
	c.Flags().String("mode", "plan", "")
	if err := c.Flags().Parse(args); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestResolveMode_ExplicitFlag(t *testing.T) {
	got := resolveModeCobra(modeCmd(t, "--mode=dontAsk"), "plan")
	if got != "dontAsk" {
		t.Errorf("resolveModeCobra = %q, want dontAsk (explicit flag)", got)
	}
}

func TestResolveMode_FallbackToHardcodedOrPref(t *testing.T) {
	// No --mode on the command line: resolveModeCobra returns either the
	// global preference (if preferences.json exists and has
	// default_mode set) or the hardcoded fallback. Both are valid -- the
	// test confirms the explicit flag was NOT set and the result is a
	// recognized mode.
	got := resolveModeCobra(modeCmd(t), "plan")
	if !agents.ValidModes[got] {
		t.Errorf("resolveModeCobra = %q, want a valid mode", got)
	}
}

func TestResolveMode_FallbackDefaultOrPref(t *testing.T) {
	// resolveModeCobra returns either the global preference (if set) or the
	// hardcoded fallback passed in. This exercises that generically with an
	// arbitrary valid fallback; the chat verb's own default is now
	// "bypassPermissions" (the Guarded-auto posture). Both are valid.
	got := resolveModeCobra(modeCmd(t), "bypassPermissions")
	if !agents.ValidModes[got] {
		t.Errorf("resolveModeCobra = %q, want a valid mode", got)
	}
}

func TestResolveMode_ExplicitOverridesAll(t *testing.T) {
	// Even with a preference set, an explicit flag wins. We can't easily
	// set preferences in unit tests (they write to the real support
	// dir), but we CAN verify that an explicit flag is always returned
	// regardless of preference state.
	got := resolveModeCobra(modeCmd(t, "--mode=bypassPermissions"), "plan")
	if got != "bypassPermissions" {
		t.Errorf("resolveModeCobra = %q, want bypassPermissions", got)
	}
}
