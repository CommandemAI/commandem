package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/CommandemAI/commandem/internal/matrixreserve"
	"github.com/CommandemAI/commandem/internal/matrixtraining/report"
)

// The reserved project is local configuration; tests pin a neutral fixture.
func init() { os.Setenv(matrixreserve.EnvVar, "Keystone") }

// These controls deliberately use only the existing frozenInput/run interfaces.
// The pre-change negative is a valid snapshot rejected by the current decoder,
// not a missing-symbol compilation failure or a claim of silently ignored input.
func TestOfflineParticipationConfigCurrentSource(t *testing.T) {
	for _, configured := range []bool{false, true} {
		name := "legacy_default"
		if configured {
			name = "explicit_training_exclusion"
		}
		t.Run(name, func(t *testing.T) {
			in := inputFixture(t)
			raw, err := json.Marshal(in)
			if err != nil {
				t.Fatal(err)
			}
			var object map[string]json.RawMessage
			if err := json.Unmarshal(raw, &object); err != nil {
				t.Fatal(err)
			}
			if configured {
				object["participation_config"] = json.RawMessage(`{
					"settings_toml":"[matrix]\nexclude = [\"Origin\"]\n",
					"projects":[
						{"name":"Origin","tags":["private"],"group":"sample","manifest_toml":""},
						{"name":"Destination","tags":[],"group":"sample","manifest_toml":""},
						{"name":"Other","tags":[],"group":"","manifest_toml":""},
						{"name":"HeldOut","tags":[],"group":"","manifest_toml":""}
					]
				}`)
			}
			raw, err = json.Marshal(object)
			if err != nil {
				t.Fatal(err)
			}
			root := t.TempDir()
			input := filepath.Join(root, "frozen.json")
			output := filepath.Join(root, "output")
			if err := os.WriteFile(input, raw, 0o600); err != nil {
				t.Fatal(err)
			}
			var stdout bytes.Buffer
			if err := run([]string{"--input", input, "--output", output}, &stdout); err != nil {
				t.Fatalf("PARTICIPATION_CONFIG_NOT_ADMITTED: valid frozen snapshot: %v", err)
			}
			data, err := os.ReadFile(filepath.Join(output, "dataset.json"))
			if err != nil {
				t.Fatal(err)
			}
			var exported report.Export
			if err := json.Unmarshal(data, &exported); err != nil {
				t.Fatal(err)
			}
			if exported.ProviderCalls != 0 || exported.TrainingExecuted || exported.EvaluationExecuted || exported.PromotionAuthorized {
				t.Fatal("offline participation resolution gained execution authority")
			}
			if !configured {
				if len(exported.DefaultWithW3.Rows) != 2 || len(exported.Frozen.Participation) != 0 {
					t.Fatal("legacy no-config participation changed")
				}
				return
			}
			if included, found := exported.Frozen.Participation["Origin"]; !found || included {
				t.Fatal("PARTICIPATION_EXCLUSION_NOT_FROZEN: expected explicit Origin=false")
			}
			for _, row := range exported.DefaultWithW3.Rows {
				if row.Pair.A.Project == "Origin" || row.Pair.B.Project == "Origin" {
					t.Fatal("PARTICIPATION_EXCLUDED_ROW_ADMITTED: Origin survived training admission")
				}
			}
		})
	}
}

// The coordinator confirmed these implementation rules on 2026-10-20,
// explicitly flagged for owner review. The old strict decoder refuses each
// valid config; that baseline establishes feature absence, not old precedence.
func TestOfflineParticipationApprovedRuleContract(t *testing.T) {
	cases := []struct {
		name     string
		settings string
		manifest string
		reserved bool
		want     map[string]bool
		weakRows int
	}{
		{"reserved_double_override", "[matrix]\ninclude = [\"KeYsToNe\"]\n", "[matrix]\nparticipate = true\n", true,
			map[string]bool{"KeYsToNe": false, "Destination": false, "Other": false, "HeldOut": false}, 0},
		{"manifest_true_over_global_exclude", "[matrix]\nexclude = [\"Origin\"]\n", "[matrix]\nparticipate = true\n", false,
			map[string]bool{"Origin": true, "Destination": true, "Other": true, "HeldOut": true}, 2},
		{"manifest_false_over_global_include", "[matrix]\ninclude = [\"Origin\"]\n", "[matrix]\nparticipate = false\n", false,
			map[string]bool{"Origin": false, "Destination": false, "Other": false, "HeldOut": false}, 0},
		{"global_exclude_over_include", "[matrix]\ninclude = [\"Origin\"]\nexclude = [\"Origin\"]\n", "", false,
			map[string]bool{"Origin": false, "Destination": false, "Other": false, "HeldOut": false}, 0},
		{"nonempty_include_is_allowlist", "[matrix]\ninclude = [\"Destination\"]\n", "", false,
			map[string]bool{"Origin": false, "Destination": true, "Other": false, "HeldOut": false}, 0},
		{"default_includes_privacy_sensitive", "", "[privacy]\nclassification = \"restricted\"\n", false,
			map[string]bool{"Origin": true, "Destination": true, "Other": true, "HeldOut": true}, 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := inputFixture(t)
			raw, err := json.Marshal(in)
			if err != nil {
				t.Fatal(err)
			}
			origin := "Origin"
			if tc.reserved {
				raw = bytes.ReplaceAll(raw, []byte(`"Origin"`), []byte(`"KeYsToNe"`))
				origin = "KeYsToNe"
			}
			var object map[string]json.RawMessage
			if err := json.Unmarshal(raw, &object); err != nil {
				t.Fatal(err)
			}
			config := map[string]any{
				"settings_toml": tc.settings,
				"projects": []map[string]any{
					{"name": origin, "tags": []string{"private"}, "group": "sample", "manifest_toml": tc.manifest},
					{"name": "Destination", "tags": []string{}, "group": "sample", "manifest_toml": ""},
					{"name": "Other", "tags": []string{}, "group": "", "manifest_toml": ""},
					{"name": "HeldOut", "tags": []string{}, "group": "", "manifest_toml": ""},
				},
			}
			object["participation_config"], err = json.Marshal(config)
			if err != nil {
				t.Fatal(err)
			}
			raw, err = json.Marshal(object)
			if err != nil {
				t.Fatal(err)
			}
			root := t.TempDir()
			input := filepath.Join(root, "frozen.json")
			output := filepath.Join(root, "output")
			if err := os.WriteFile(input, raw, 0o600); err != nil {
				t.Fatal(err)
			}
			var stdout bytes.Buffer
			if err := run([]string{"--input", input, "--output", output}, &stdout); err != nil {
				t.Fatalf("PARTICIPATION_RULE_CONFIG_NOT_ADMITTED: valid frozen snapshot: %v", err)
			}
			data, err := os.ReadFile(filepath.Join(output, "dataset.json"))
			if err != nil {
				t.Fatal(err)
			}
			var exported report.Export
			if err := json.Unmarshal(data, &exported); err != nil {
				t.Fatal(err)
			}
			if len(exported.Frozen.Participation) != len(tc.want) {
				t.Fatal("participation config did not freeze the complete supplied inventory project set")
			}
			for project, want := range tc.want {
				if got, found := exported.Frozen.Participation[project]; !found || got != want {
					t.Errorf("PARTICIPATION_RULE_MISMATCH: %s=%v found=%v, want %v", project, got, found, want)
				}
			}
			if len(exported.DefaultWithW3.Rows) != tc.weakRows {
				t.Errorf("participation treatment did not reach actual admission: rows=%d want=%d", len(exported.DefaultWithW3.Rows), tc.weakRows)
			}
			if exported.ProviderCalls != 0 || exported.TrainingExecuted || exported.EvaluationExecuted || exported.PromotionAuthorized {
				t.Fatal("participation resolution gained execution authority")
			}
		})
	}
}

func participationObject(t *testing.T) map[string]json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(inputFixture(t))
	if err != nil {
		t.Fatal(err)
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(raw, &object); err != nil {
		t.Fatal(err)
	}
	return object
}

func participationConfigFixture() map[string]any {
	return map[string]any{"settings_toml": "", "projects": []map[string]any{
		{"name": "Origin", "tags": []string{"private"}, "group": "sample", "manifest_toml": ""},
		{"name": "Destination", "tags": []string{}, "group": "sample", "manifest_toml": ""},
		{"name": "Other", "tags": []string{}, "group": "", "manifest_toml": ""},
		{"name": "HeldOut", "tags": []string{}, "group": "", "manifest_toml": ""},
	}}
}

func runParticipationObject(t *testing.T, object map[string]json.RawMessage, root string) ([]byte, []byte, error) {
	t.Helper()
	raw, err := json.Marshal(object)
	if err != nil {
		t.Fatal(err)
	}
	input := filepath.Join(root, "frozen.json")
	if err := os.WriteFile(input, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout bytes.Buffer
	err = run([]string{"--input", input, "--output", filepath.Join(root, "output")}, &stdout)
	data, readErr := os.ReadFile(filepath.Join(root, "output", "dataset.json"))
	if err == nil && readErr != nil {
		t.Fatal(readErr)
	}
	return data, stdout.Bytes(), err
}

func TestOfflineParticipationReportBindingsAndLegacy(t *testing.T) {
	const canary = "synthetic-private-source-canary"
	object := participationObject(t)
	config := participationConfigFixture()
	config["settings_toml"] = "unrelated=\"" + canary + "\"\n[matrix]\ninclude=[\"group:sample\"]\nexclude=[\"tag:private\"]"
	raw, err := json.Marshal(config)
	if err != nil {
		t.Fatal(err)
	}
	object["participation_config"] = raw
	first, _, err := runParticipationObject(t, object, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	second, _, err := runParticipationObject(t, object, t.TempDir())
	if err != nil || !bytes.Equal(first, second) {
		t.Fatal("identical copied config/input changed export bytes")
	}
	var exported struct {
		report.Export
		Resolution struct {
			Scope      string `json:"scope"`
			ConfigHash string `json:"config_hash"`
			Decisions  []struct {
				Project  string `json:"project"`
				Included bool   `json:"included"`
				Reason   string `json:"reason"`
			} `json:"decisions"`
		} `json:"participation_resolution"`
	}
	if err := json.Unmarshal(first, &exported); err != nil {
		t.Fatal(err)
	}
	if exported.Resolution.Scope != "training_config_before_holdout" || len(exported.Resolution.Decisions) != 4 ||
		exported.Resolution.ConfigHash == "" || exported.Frozen.InputHashes["participation_config"] != exported.Resolution.ConfigHash {
		t.Fatal("config report and frozen digest not bound")
	}
	if bytes.Contains(first, []byte(canary)) || bytes.Contains(first, []byte("settings_toml")) || bytes.Contains(first, []byte("manifest_toml")) {
		t.Fatal("config report exported copied source")
	}
	if len(exported.DefaultWithW3.Rows) != 0 || exported.Frozen.Participation["Origin"] || !exported.Frozen.Participation["Destination"] {
		t.Fatal("tag/group resolution did not reach real training admission")
	}
	for i, decision := range exported.Resolution.Decisions {
		if decision.Reason == "" || (i > 0 && exported.Resolution.Decisions[i-1].Project >= decision.Project) {
			t.Fatal("config decisions lack deterministic safe reasons")
		}
	}
	previousHash := exported.Resolution.ConfigHash
	config["settings_toml"] = "[matrix]\nexclude=[\"Origin\"]"
	object["participation_config"], _ = json.Marshal(config)
	changed, _, err := runParticipationObject(t, object, t.TempDir())
	if err != nil || json.Unmarshal(changed, &exported) != nil || previousHash == exported.Resolution.ConfigHash {
		t.Fatal("changed copied policy did not change config binding")
	}
	legacy, _, err := runParticipationObject(t, participationObject(t), t.TempDir())
	if err != nil || bytes.Contains(legacy, []byte("participation_resolution")) || bytes.Contains(legacy, []byte(`"participation_config"`)) {
		t.Fatal("no-config legacy export acquired new fields")
	}
}

func TestOfflineParticipationRejectsInvalidWithoutOutput(t *testing.T) {
	const canary = "synthetic-private-source-canary"
	for _, name := range []string{"missing_project", "extra_project", "duplicate_project", "unknown_selector", "unknown_project_field", "malformed_toml", "conflicting_frozen_map", "conflicting_config_hash"} {
		t.Run(name, func(t *testing.T) {
			object := participationObject(t)
			config := participationConfigFixture()
			projects := config["projects"].([]map[string]any)
			switch name {
			case "missing_project":
				config["projects"] = projects[:3]
			case "extra_project":
				config["projects"] = append(projects, map[string]any{"name": "Extra"})
			case "duplicate_project":
				projects[3] = projects[0]
			case "unknown_selector":
				config["settings_toml"] = "[matrix]\ninclude=[\"unknown:" + canary + "\"]"
			case "unknown_project_field":
				projects[0][canary] = canary
			case "malformed_toml":
				config["settings_toml"] = "[matrix\n" + canary
			case "conflicting_frozen_map", "conflicting_config_hash":
				var spec map[string]json.RawMessage
				if err := json.Unmarshal(object["spec"], &spec); err != nil {
					t.Fatal(err)
				}
				if name == "conflicting_frozen_map" {
					spec["participation"] = json.RawMessage(`{"Origin":false}`)
				} else {
					spec["input_hashes"] = json.RawMessage(`{"participation_config":"synthetic-private-source-canary"}`)
				}
				object["spec"], _ = json.Marshal(spec)
			}
			object["participation_config"], _ = json.Marshal(config)
			root := t.TempDir()
			data, stdout, err := runParticipationObject(t, object, root)
			if err == nil || bytes.Contains([]byte(err.Error()), []byte(canary)) || len(data) != 0 || len(stdout) != 0 {
				t.Fatal("invalid participation config produced output or a source-bearing error")
			}
			if _, err := os.Stat(filepath.Join(root, "output")); !os.IsNotExist(err) {
				t.Fatal("invalid config created an output directory")
			}
		})
	}
}

// Existing core admission recognizes a path's final component as the reserved project.
// A real sampled-gold row proves the core floor separately from the new
// pre-holdout config map/report. No claim of an admitted-row escape follows.
func TestOfflineParticipationReservedPathFloor(t *testing.T) {
	for _, tc := range []struct {
		name, project string
		included      bool
	}{
		{"plain", "KeYsToNe", false},
		{"slash_alias", "/fixture/KeYsToNe/", false},
		{"windows_alias", `C:\fixture\KeYsToNe\`, false},
		{"not_last_component", "/Keystone/fixture", true},
		{"similar_name", "Keystone-next", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			object := participationObject(t)
			raw, err := json.Marshal(object)
			if err != nil {
				t.Fatal(err)
			}
			quoted, err := json.Marshal(tc.project)
			if err != nil {
				t.Fatal(err)
			}
			raw = bytes.ReplaceAll(raw, []byte(`"Origin"`), quoted)
			if err := json.Unmarshal(raw, &object); err != nil {
				t.Fatal(err)
			}
			// Known native identities and a real admitted/refused row distinguish
			// the core floor from merely having no extraction candidates.
			object["gold"] = json.RawMessage(`[{"id":"path-floor-gold","provenance":"sampled","left":{"provider":"claude","account":"default","native_id":"source-native"},"right":{"provider":"codex","account":"work","native_id":"target-native"},"related":true,"judgment_at":"2026-10-15T12:00:00Z"}]`)
			config := participationConfigFixture()
			config["settings_toml"] = "[matrix]\ninclude=[" + string(quoted) + ",\"Destination\"]\n"
			projects := config["projects"].([]map[string]any)
			projects[0]["name"] = tc.project
			projects[0]["manifest_toml"] = "[matrix]\nparticipate=true\n"
			object["participation_config"], _ = json.Marshal(config)
			data, _, err := runParticipationObject(t, object, t.TempDir())
			if err != nil {
				t.Fatalf("INVALID_RESERVED_PATH_FIXTURE: %v", err)
			}
			var exported struct {
				report.Export
				Resolution struct {
					Decisions []struct {
						Project  string `json:"project"`
						Included bool   `json:"included"`
					} `json:"decisions"`
				} `json:"participation_resolution"`
			}
			if err := json.Unmarshal(data, &exported); err != nil {
				t.Fatal(err)
			}
			frozen, found := exported.Frozen.Participation[tc.project]
			if !found || frozen != tc.included {
				t.Errorf("RESERVED_PATH_CONFIG_FLOOR: frozen=%v found=%v want=%v", frozen, found, tc.included)
			}
			reportFound := false
			for _, decision := range exported.Resolution.Decisions {
				if decision.Project == tc.project {
					reportFound = true
					if decision.Included != tc.included {
						t.Errorf("RESERVED_PATH_REPORT_FLOOR: included=%v want=%v", decision.Included, tc.included)
					}
				}
			}
			if !reportFound {
				t.Fatal("INVALID_RESERVED_PATH_FIXTURE: missing config decision")
			}
			coreFound := false
			for _, decision := range exported.Participation {
				if decision.Project == tc.project {
					coreFound = true
					if decision.Included != tc.included {
						t.Fatal("INVALID_RESERVED_PATH_FIXTURE: core decision differs from known floor")
					}
				}
			}
			wantRows := 0
			if tc.included {
				wantRows = 1
			}
			if !coreFound || len(exported.Gold) != wantRows {
				t.Fatalf("INVALID_RESERVED_PATH_FIXTURE: core found=%v actual gold=%d want=%d", coreFound, len(exported.Gold), wantRows)
			}
			t.Logf("reserved floor witness: frozen=%v, core included=%v, admitted gold=%d", frozen, tc.included, len(exported.Gold))
		})
	}
}
