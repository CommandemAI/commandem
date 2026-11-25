package participation

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/matrixreserve"
)

// The reserved project is local configuration; tests pin a neutral fixture.
func init() { os.Setenv(matrixreserve.EnvVar, "Keystone") }

func fixture() Snapshot {
	return Snapshot{Projects: []Project{
		{Name: "Origin", Tags: []string{"private"}, Group: "sample", ManifestTOML: "[privacy]\nclassification = \"restricted\"\n"},
		{Name: "Destination", Tags: []string{"client"}, Group: "sample"},
		{Name: "Other"},
		{Name: "KeYsToNe", ManifestTOML: "[matrix]\nparticipate = true\n"},
	}}
}

func TestResolveParticipationRules(t *testing.T) {
	for _, tc := range []struct {
		name, settings, manifest string
		want                     map[string]bool
	}{
		{"default_includes_sensitive", "", "", map[string]bool{"Origin": true, "Destination": true, "Other": true, "KeYsToNe": false}},
		{"reserved_double_override", "[matrix]\ninclude=[\"KeYsToNe\"]", "", map[string]bool{"Origin": false, "Destination": false, "Other": false, "KeYsToNe": false}},
		{"manifest_true_over_exclude", "[matrix]\nexclude=[\"Origin\"]", "[matrix]\nparticipate=true", map[string]bool{"Origin": true, "Destination": true, "Other": true, "KeYsToNe": false}},
		{"manifest_false_over_include", "[matrix]\ninclude=[\"Origin\"]", "[matrix]\nparticipate=false", map[string]bool{"Origin": false, "Destination": false, "Other": false, "KeYsToNe": false}},
		{"exclude_beats_include", "[matrix]\ninclude=[\"Origin\"]\nexclude=[\"Origin\"]", "", map[string]bool{"Origin": false, "Destination": false, "Other": false, "KeYsToNe": false}},
		{"include_allowlist", "[matrix]\ninclude=[\"Destination\"]", "", map[string]bool{"Origin": false, "Destination": true, "Other": false, "KeYsToNe": false}},
		{"tag_include", "[matrix]\ninclude=[\"tag:CLIENT\"]", "", map[string]bool{"Origin": false, "Destination": true, "Other": false, "KeYsToNe": false}},
		{"group_include_tag_exclude", "[matrix]\ninclude=[\"group:SAMPLE\"]\nexclude=[\"tag:private\"]", "", map[string]bool{"Origin": false, "Destination": true, "Other": false, "KeYsToNe": false}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := fixture()
			in.SettingsTOML = tc.settings
			if tc.manifest != "" {
				in.Projects[0].ManifestTOML = tc.manifest
			}
			got, err := Resolve(in)
			if err != nil || !reflect.DeepEqual(got.Participation, tc.want) {
				t.Fatalf("unexpected resolved decisions: %#v, %v", got.Participation, err)
			}
			if len(got.Decisions) != len(tc.want) || got.Scope != "training_config_before_holdout" {
				t.Fatal("incomplete or wrongly scoped config report")
			}
			for i, decision := range got.Decisions {
				if decision.Included != tc.want[decision.Project] || decision.Reason == "" || (i > 0 && got.Decisions[i-1].Project >= decision.Project) {
					t.Fatal("config report is not sorted, complete and consistent")
				}
			}
		})
	}
}

func TestResolveStableMetadataAndPrivateSources(t *testing.T) {
	in := fixture()
	in.SettingsTOML = "unrelated = \"synthetic-private-source-canary\"\n[matrix]\ninclude=[\"tag:private\",\"group:sample\"]"
	in.Projects[0].ManifestTOML += "[credentials]\nvalue=\"synthetic-private-source-canary\"\n"
	first, err := Resolve(in)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(first)
	if err != nil || strings.Contains(string(data), "synthetic-private") || strings.Contains(string(data), "credentials") {
		t.Fatal("config report leaked copied source")
	}
	second, err := Resolve(in)
	if err != nil || !reflect.DeepEqual(first, second) {
		t.Fatal("identical snapshot changed resolution")
	}
	in.Projects[0].Tags = []string{"private", "PRIVATE"}
	in.Projects[0], in.Projects[3] = in.Projects[3], in.Projects[0]
	in.SettingsTOML = strings.Replace(in.SettingsTOML, "\"tag:private\",\"group:sample\"", "\"group:sample\",\"tag:private\",\"tag:private\"", 1)
	third, err := Resolve(in)
	if err != nil || !reflect.DeepEqual(first.Decisions, third.Decisions) || !reflect.DeepEqual(first.Participation, third.Participation) {
		t.Fatal("metadata ordering/duplicates changed policy decisions")
	}
	if first.ConfigHash == third.ConfigHash {
		t.Fatal("changed copied snapshot did not change its binding")
	}
}

func TestResolveRejectsInvalidConfigWithoutSourceEcho(t *testing.T) {
	const canary = "synthetic-private-source-canary"
	cases := map[string]func(*Snapshot){
		"empty":                 func(s *Snapshot) { s.Projects = nil },
		"duplicate":             func(s *Snapshot) { s.Projects = append(s.Projects, s.Projects[0]) },
		"unknown_project":       func(s *Snapshot) { s.SettingsTOML = "[matrix]\nexclude=[\"" + canary + "\"]" },
		"unknown_tag":           func(s *Snapshot) { s.SettingsTOML = "[matrix]\ninclude=[\"tag:" + canary + "\"]" },
		"unknown_group":         func(s *Snapshot) { s.SettingsTOML = "[matrix]\ninclude=[\"group:" + canary + "\"]" },
		"unknown_selector":      func(s *Snapshot) { s.SettingsTOML = "[matrix]\ninclude=[\"unknown:" + canary + "\"]" },
		"unknown_setting":       func(s *Snapshot) { s.SettingsTOML = "[matrix]\n" + canary + "=true" },
		"malformed_setting":     func(s *Snapshot) { s.SettingsTOML = "[matrix\n" + canary },
		"invalid_setting_type":  func(s *Snapshot) { s.SettingsTOML = "[matrix]\ninclude=\"" + canary + "\"" },
		"unknown_manifest":      func(s *Snapshot) { s.Projects[0].ManifestTOML = "[matrix]\n" + canary + "=true" },
		"malformed_manifest":    func(s *Snapshot) { s.Projects[0].ManifestTOML = "[matrix\n" + canary },
		"invalid_manifest_type": func(s *Snapshot) { s.Projects[0].ManifestTOML = "[matrix]\nparticipate=\"" + canary + "\"" },
		"oversize_setting":      func(s *Snapshot) { s.SettingsTOML = strings.Repeat(" ", maxTOMLBytes+1) },
		"oversize_manifest":     func(s *Snapshot) { s.Projects[0].ManifestTOML = strings.Repeat(" ", maxTOMLBytes+1) },
		"invalid_name":          func(s *Snapshot) { s.Projects[0].Name = " \n" + canary },
		"invalid_tag":           func(s *Snapshot) { s.Projects[0].Tags = []string{"\n" + canary} },
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			in := fixture()
			change(&in)
			got, err := Resolve(in)
			if err == nil || err.Error() != "invalid frozen participation config" || got.Participation != nil || got.Decisions != nil {
				t.Fatal("invalid snapshot returned a selection or source-bearing diagnostic")
			}
		})
	}
}
