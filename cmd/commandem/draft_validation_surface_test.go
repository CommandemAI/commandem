package main

import (
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/spf13/pflag"
)

// This finite inventory binds the two new modes to their existing leaf verbs;
// --json remains a leaf flag, not an accidentally introduced global switch.
func TestDraftValidationLeafFlagInventory(t *testing.T) {
	root := newRootCmd()
	if root.PersistentFlags().Lookup("json") != nil || root.Flags().Lookup("json") != nil {
		t.Fatal("DRAFT_VALIDATION_INTRODUCED_GLOBAL_JSON")
	}
	for _, tc := range []struct {
		verb  string
		flags []string
	}{
		{"prefs", []string{"clear", "edit", "json", "primary", "set", "validate-stdin"}},
		{"manifest", []string{"json", "primary", "validate-stdin", "write"}},
	} {
		t.Run(tc.verb, func(t *testing.T) {
			command, _, err := root.Find([]string{tc.verb})
			if err != nil || command == nil {
				t.Fatal("existing leaf missing")
			}
			var names []string
			command.Flags().VisitAll(func(flag *pflag.Flag) {
				if flag.Name != "help" {
					names = append(names, flag.Name)
				}
			})
			sort.Strings(names)
			if !reflect.DeepEqual(names, tc.flags) {
				t.Errorf("declared flag inventory %v, want %v", names, tc.flags)
			}
			flag := command.Flags().Lookup("validate-stdin")
			if flag == nil || flag.Value.Type() != "bool" || flag.DefValue != "false" || flag.NoOptDefVal != "true" || flag.Hidden {
				t.Error("VALIDATION_SELECTOR_IS_NOT_VISIBLE_OPT_IN_BOOL")
			}
			for _, phrase := range []string{"stdin", "without reading or writing", "16 MiB"} {
				if flag == nil || !strings.Contains(flag.Usage, phrase) {
					t.Errorf("validation flag lacks %q disclosure", phrase)
				}
			}
			if tc.verb == "prefs" {
				setFlag := command.Flags().Lookup("set")
				if setFlag == nil || setFlag.Value.Type() != "bool" {
					t.Error("PREFS_SET_CEASED_TO_BE_BOOL")
				}
			}
		})
	}
}

func TestDraftValidationHelpDescribesReadOnlyMode(t *testing.T) {
	for _, verb := range []string{"prefs", "manifest"} {
		t.Run(verb, func(t *testing.T) {
			code, output := execVerb(t, verb, "--help")
			if code != 0 {
				t.Fatalf("help exit %d", code)
			}
			for _, phrase := range []string{"--validate-stdin", "16 MiB", "without reading or writing", "validation object"} {
				if !strings.Contains(output, phrase) {
					t.Errorf("help lacks %q", phrase)
				}
			}
			if verb == "manifest" && !strings.Contains(output, "optional lexical base directory") {
				t.Error("MANIFEST_DRAFT_BASE_NOT_DISCLOSED")
			}
		})
	}
}

// Existing app command-menu behavior depends on the exact pattern marker in
// Cobra Use. The new optional lexical-base mode must not un-scope inspection.
func TestDraftValidationManifestKeepsProjectMetadata(t *testing.T) {
	command, _, err := newRootCmd().Find([]string{"manifest"})
	if err != nil || command == nil {
		t.Fatal("manifest leaf missing")
	}
	if !verbTakesProject(command) {
		t.Error("MANIFEST_LOST_EXISTING_PROJECT_METADATA")
	}
}
