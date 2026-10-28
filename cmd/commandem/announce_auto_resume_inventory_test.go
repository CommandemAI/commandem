package main

import (
	"reflect"
	"testing"

	"github.com/spf13/pflag"
)

// The app protocol is a leaf action: it must not acquire broadcast operands,
// provider execution selectors or a global JSON flag as the CLI tree evolves.
func TestAutoResumeLeafFlagInventory(t *testing.T) {
	root := newRootCmd()
	parent, _, err := root.Find([]string{"announce"})
	if err != nil || parent == nil {
		t.Fatal("announce parent missing")
	}
	command, rest, err := root.Find([]string{"announce", "auto-resume"})
	if err != nil || command == nil || len(rest) != 0 || command.Parent() != parent {
		t.Fatal("auto-resume leaf missing")
	}
	if command.Use != "auto-resume" || command.HasSubCommands() || verbTakesProject(command) {
		t.Fatal("app protocol acquired operands or nested dispatch actions")
	}
	command.InitDefaultHelpFlag()
	type flagContract struct {
		Kind, Default, NoOption, Shorthand string
		Hidden                             bool
	}
	got := map[string]flagContract{}
	command.Flags().VisitAll(func(flag *pflag.Flag) {
		got[flag.Name] = flagContract{flag.Value.Type(), flag.DefValue, flag.NoOptDefVal, flag.Shorthand, flag.Hidden}
	})
	want := map[string]flagContract{
		"help": {"bool", "false", "true", "h", false},
		"json": {"bool", "false", "true", "", false},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("auto-resume local flags=%v, want %v", got, want)
	}
	if root.Flags().Lookup("json") != nil || root.PersistentFlags().Lookup("json") != nil {
		t.Fatal("auto-resume introduced global JSON")
	}
	if command.PersistentFlags().Lookup("json") != nil || command.Flags().Lookup("json") == parent.Flags().Lookup("json") {
		t.Fatal("auto-resume JSON ceased to be a separate leaf flag")
	}
}
