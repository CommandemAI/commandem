package main

import (
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

func TestSessionsHistoryPageFlagAdmission(t *testing.T) {
	for _, tc := range []struct {
		name  string
		args  []string
		valid bool
	}{
		{"exact page", []string{"--view", "--page", "--json", "--agent", "codex", "--session", "exact"}, true},
		{"cursor", []string{"--view", "--page", "--json", "--agent", "codex", "--session", "exact", "--before", "opaque", "--limit", "40", "--account", "work"}, true},
		{"legacy view", []string{"--view", "--json", "--agent", "codex"}, true},
		{"empty before without page", []string{"--before="}, false},
		{"missing exact session", []string{"--view", "--page", "--json", "--agent", "codex"}, false},
		{"Claude exact page", []string{"--view", "--page", "--json", "--agent", "claude", "--session", "exact"}, true},
		{"wrong provider", []string{"--view", "--page", "--json", "--agent", "gemini", "--session", "exact"}, false},
		{"not JSON", []string{"--view", "--page", "--agent", "codex", "--session", "exact"}, false},
		{"graph conflict", []string{"--view", "--page", "--json", "--agent", "codex", "--session", "exact", "--graph"}, false},
		{"false ambiguous all accounts", []string{"--view", "--page", "--json", "--agent", "codex", "--session", "exact", "--all-accounts=false"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := newRootCmd()
			cmd, _, err := root.Find([]string{"sessions"})
			if err != nil {
				t.Fatal(err)
			}
			if err = cmd.ParseFlags(tc.args); err != nil {
				t.Fatal(err)
			}
			got := validateSessionsHistoryPageFlags(cmd)
			if (got == nil) != tc.valid {
				t.Fatalf("valid=%v error=%v", tc.valid, got)
			}
		})
	}
}

// A legacy embedding without these additive flags must keep falling through.
func TestSessionsHistoryPageAbsentFlagsPreserveLegacy(t *testing.T) {
	cmd := &cobra.Command{}
	cmd.Flags().AddFlagSet(pflag.NewFlagSet("legacy", pflag.ContinueOnError))
	if err := validateSessionsHistoryPageFlags(cmd); err != nil {
		t.Fatal(err)
	}
}
