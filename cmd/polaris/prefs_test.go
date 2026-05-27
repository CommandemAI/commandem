package main

import (
	"flag"
	"testing"

	"github.com/example-org/private-repo/internal/agents"
)

func TestResolveMode_ExplicitFlag(t *testing.T) {
	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	fs.String("mode", "plan", "")
	if err := fs.Parse([]string{"--mode=dontAsk"}); err != nil {
		t.Fatal(err)
	}
	got := resolveMode(fs, "plan")
	if got != "dontAsk" {
		t.Errorf("resolveMode = %q, want dontAsk (explicit flag)", got)
	}
}

func TestResolveMode_FallbackToHardcodedOrPref(t *testing.T) {
	// No --mode on the command line: resolveMode returns either the
	// global preference (if preferences.json exists and has
	// default_mode set) or the hardcoded fallback. Both are valid --
	// the test confirms the explicit flag was NOT set and the result
	// is a recognized mode.
	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	fs.String("mode", "plan", "")
	if err := fs.Parse([]string{}); err != nil {
		t.Fatal(err)
	}
	got := resolveMode(fs, "plan")
	if !agents.ValidModes[got] {
		t.Errorf("resolveMode = %q, want a valid mode", got)
	}
}

func TestResolveMode_FallbackDefaultOrPref(t *testing.T) {
	// Chat's hardcoded default is "default". Without an explicit
	// flag, resolveMode returns either the global preference (if set)
	// or the hardcoded fallback. Both are valid.
	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	fs.String("mode", "default", "")
	if err := fs.Parse([]string{}); err != nil {
		t.Fatal(err)
	}
	got := resolveMode(fs, "default")
	if !agents.ValidModes[got] {
		t.Errorf("resolveMode = %q, want a valid mode", got)
	}
}

func TestResolveMode_ExplicitOverridesAll(t *testing.T) {
	// Even with a preference set, an explicit flag wins. We can't
	// easily set preferences in unit tests (they write to the real
	// support dir), but we CAN verify that an explicit flag is always
	// returned regardless of preference state.
	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	fs.String("mode", "plan", "")
	if err := fs.Parse([]string{"--mode=bypassPermissions"}); err != nil {
		t.Fatal(err)
	}
	got := resolveMode(fs, "plan")
	if got != "bypassPermissions" {
		t.Errorf("resolveMode = %q, want bypassPermissions", got)
	}
}
