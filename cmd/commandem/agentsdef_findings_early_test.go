package main

// Keep selector admission consistent with the real agents flag table.
import (
	"reflect"
	"testing"

	"github.com/spf13/pflag"
)

func TestAgentFindingsEarlySelection(t *testing.T) {
	cases := []struct {
		name              string
		args              []string
		selected, invalid bool
	}{
		{"bare", []string{"agents", "P", "--check-findings", "-"}, true, false},
		{"inline", []string{"agents", "--check-findings=-", "P", "--json=false"}, true, false},
		{"preverb_real_selector", []string{"--check-findings=-", "agents", "P"}, true, false},
		{"normal", []string{"agents", "P", "--check"}, false, false},
		{"different_verb", []string{"chat", "P", "--check-findings", "-"}, false, false},
		{"operand_description", []string{"agents", "P", "--description", "--check-findings"}, false, false},
		{"operand_output", []string{"agents", "P", "--output", "--check-findings=-"}, false, false},
		{"operand_instructions", []string{"agents", "P", "--instructions", "--check-findings"}, false, false},
		{"inline_operand", []string{"agents", "P", "--description=--check-findings"}, false, false},
		{"preverb_operand_not_verb", []string{"--description", "agents", "P", "--check-findings", "-"}, false, false},
		{"after_terminator", []string{"agents", "P", "--", "--check-findings", "-"}, false, false},
		{"selector_operand_looks_selector", []string{"agents", "P", "--check-findings", "--check-findings"}, true, true},
		{"duplicate", []string{"agents", "P", "--check-findings=-", "--check-findings=-"}, true, true},
		{"missing_operand", []string{"agents", "P", "--check-findings"}, true, true},
		{"empty_operand", []string{"agents", "P", "--check-findings="}, true, true},
		{"file_operand", []string{"agents", "P", "--check-findings", "report.json"}, true, true},
		{"extra_position", []string{"agents", "P", "Q", "--check-findings=-"}, true, true},
		{"extra_post_terminator", []string{"agents", "P", "--check-findings=-", "--", "--check-findings"}, true, true},
		{"effect_false", []string{"agents", "P", "--check-findings=-", "--apply=false"}, true, true},
		{"effect_empty", []string{"agents", "P", "--check-findings=-", "--output="}, true, true},
		{"effect_then_selector", []string{"agents", "P", "--description", "--check-findings", "--check-findings=-"}, true, true},
		{"global_prefix", []string{"--all-workspaces", "agents", "P", "--check-findings=-"}, true, true},
		{"global_suffix", []string{"agents", "P", "--check-findings=-", "--all-workspaces"}, true, true},
		{"unknown_then_selector", []string{"agents", "P", "--unknown", "--check-findings=-"}, true, true},
		{"help", []string{"agents", "P", "--check-findings=-", "-h"}, true, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			before := append([]string(nil), tc.args...)
			cmd, pos, selected, err := agentFindingsSelection(tc.args)
			if selected != tc.selected || (err != nil) != tc.invalid {
				t.Fatalf("selected=%v err=%v want selected=%v invalid=%v", selected, err, tc.selected, tc.invalid)
			}
			if !reflect.DeepEqual(tc.args, before) {
				t.Fatal("argv changed")
			}
			if selected && err == nil {
				if cmd == nil || !reflect.DeepEqual(pos, []string{"P"}) {
					t.Fatalf("bad pure admission: %v", pos)
				}
			}
		})
	}
}

func TestAgentFindingsSelectorUsesActualArity(t *testing.T) {
	// Local synthetic flags exercise the scan's shorthand behavior without
	// inventing shorthand aliases on the production agents command.
	flags := pflag.NewFlagSet("synthetic arity", pflag.ContinueOnError)
	flags.String("check-findings", "", "")
	flags.StringP("output", "o", "", "")
	flags.BoolP("verbose", "v", false, "")
	cases := []struct {
		args  []string
		count int
	}{
		{[]string{"agents", "-o", "--check-findings"}, 0},
		{[]string{"agents", "-vo", "--check-findings"}, 0},
		{[]string{"agents", "-o--check-findings"}, 0},
		{[]string{"agents", "-vo=--check-findings"}, 0},
		{[]string{"agents", "-v", "--check-findings=-"}, 1},
		{[]string{"agents", "--output", "--", "--check-findings=-"}, 1},
		{[]string{"agents", "--", "--check-findings=-"}, 0},
	}
	for _, tc := range cases {
		verb, count := agentFindingsSelectorTokens(tc.args, flags)
		if verb != "agents" || count != tc.count {
			t.Fatalf("%q: verb=%q count=%d want %d", tc.args, verb, count, tc.count)
		}
	}
}
