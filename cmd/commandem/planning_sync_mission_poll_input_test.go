package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const canonicalMissionPollInput = `{"schema_version":1,"local_project":"PollDemo","binding_ids":["poll-fixture"],"expected_github_login":"fixture-login"}`

func readMissionPollControl(t *testing.T, raw string) (missionPollRequest, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "request.json")
	if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	return decodeMissionPollInput(path)
}

func TestMissionPollInputCanonicalControls(t *testing.T) {
	want := missionPollRequest{SchemaVersion: 1, LocalProject: "PollDemo", BindingIDs: []string{"poll-fixture"}, ExpectedGitHubLogin: "fixture-login"}
	for name, raw := range map[string]string{
		"canonical":            canonicalMissionPollInput,
		"reordered whitespace": " \n" + `{"expected_github_login":"fixture-login","binding_ids":["poll-fixture"],"local_project":"PollDemo","schema_version":1}` + "\t\n",
		"unique escaped name":  strings.Replace(canonicalMissionPollInput, `"schema_version"`, `"\u0073chema_version"`, 1),
		"optional zero limit":  strings.TrimSuffix(canonicalMissionPollInput, "}") + `,"limit":0}`,
	} {
		t.Run(name, func(t *testing.T) {
			got, err := readMissionPollControl(t, raw)
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("canonical input changed: got=%+v err=%v", got, err)
			}
		})
	}
	// Parsing does not replace the existing semantic owner: empty values,
	// unsupported schema/budgets and unprocessed suffix duplicates stay typed.
	got, err := readMissionPollControl(t, `{"schema_version":2,"local_project":"","binding_ids":["poll-fixture","poll-fixture"],"limit":101,"expected_github_login":""}`)
	if err != nil || got.SchemaVersion != 2 || got.Limit != 101 || !reflect.DeepEqual(got.BindingIDs, []string{"poll-fixture", "poll-fixture"}) {
		t.Fatal("decoder changed semantic-validation ownership")
	}
}

func TestMissionPollInputAmbiguousMembersRefuse(t *testing.T) {
	members := []struct{ name, bad, good string }{
		{"schema_version", "2", "1"},
		{"local_project", `"other-project"`, `"PollDemo"`},
		{"binding_ids", `["other-binding"]`, `["poll-fixture"]`},
		{"expected_github_login", `"other-login"`, `"fixture-login"`},
		{"limit", "101", "1"},
	}
	for _, member := range members {
		base := canonicalMissionPollInput
		if member.name == "limit" {
			base = strings.TrimSuffix(base, "}") + `,"limit":1}`
		}
		needle := `"` + member.name + `":` + member.good
		base = strings.Replace(base, needle, `"`+member.name+`":`+member.bad, 1)
		for variant, key := range map[string]string{
			"exact":             member.name,
			"case alias":        strings.ToUpper(member.name),
			"escaped duplicate": map[byte]string{'s': `\u0073`, 'l': `\u006c`, 'b': `\u0062`, 'e': `\u0065`}[member.name[0]] + member.name[1:],
		} {
			raw := strings.TrimSuffix(base, "}") + `,"` + key + `":` + member.good + `}`
			t.Run(member.name+"/"+variant, func(t *testing.T) {
				got, err := readMissionPollControl(t, raw)
				if err == nil {
					t.Fatal("ambiguous request admitted")
				}
				if !reflect.DeepEqual(got, missionPollRequest{}) {
					t.Fatal("refused input returned partial identity")
				}
			})
		}
	}
	for name, raw := range map[string]string{
		"equal duplicate": strings.TrimSuffix(canonicalMissionPollInput, "}") + `,"schema_version":1}`,
		"alias only":      strings.Replace(canonicalMissionPollInput, `"local_project"`, `"Local_Project"`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := readMissionPollControl(t, raw); err == nil {
				t.Fatal("noncanonical member identity admitted")
			}
		})
	}
}

func TestMissionPollInputMalformedShapesRefuse(t *testing.T) {
	controls := map[string]string{
		"null object": "null", "array object": "[]", "missing all": "{}",
		"unknown member":      strings.TrimSuffix(canonicalMissionPollInput, "}") + `,"private-input-canary":true}`,
		"trailing object":     canonicalMissionPollInput + "{}",
		"trailing scalar":     canonicalMissionPollInput + "true",
		"malformed":           strings.TrimSuffix(canonicalMissionPollInput, "}"),
		"null suffix":         strings.Replace(canonicalMissionPollInput, `["poll-fixture"]`, `["poll-fixture",null]`, 1),
		"wrong array entry":   strings.Replace(canonicalMissionPollInput, `["poll-fixture"]`, `["poll-fixture",1]`, 1),
		"null optional limit": strings.TrimSuffix(canonicalMissionPollInput, "}") + `,"limit":null}`,
		"fractional limit":    strings.TrimSuffix(canonicalMissionPollInput, "}") + `,"limit":1.5}`,
	}
	for _, member := range []struct{ name, value string }{
		{"schema_version", "1"}, {"local_project", `"PollDemo"`},
		{"binding_ids", `["poll-fixture"]`}, {"expected_github_login", `"fixture-login"`},
	} {
		needle := `"` + member.name + `":` + member.value
		controls["null "+member.name] = strings.Replace(canonicalMissionPollInput, needle, `"`+member.name+`":null`, 1)
		without := strings.Replace(canonicalMissionPollInput, needle, "", 1)
		without = strings.ReplaceAll(strings.ReplaceAll(strings.ReplaceAll(without, "{,", "{"), ",,", ","), ",}", "}")
		controls["missing "+member.name] = without
	}
	for name, raw := range controls {
		t.Run(name, func(t *testing.T) {
			got, err := readMissionPollControl(t, raw)
			if err == nil || !reflect.DeepEqual(got, missionPollRequest{}) {
				t.Fatal("invalid shape admitted or leaked partial identity")
			}
		})
	}
}

func TestMissionPollInputByteBound(t *testing.T) {
	exact := canonicalMissionPollInput + strings.Repeat(" ", planningSyncInputLimit-len(canonicalMissionPollInput))
	if _, err := readMissionPollControl(t, exact); err != nil {
		t.Fatal("exact existing byte limit refused")
	}
	if got, err := readMissionPollControl(t, exact+" "); err == nil || !reflect.DeepEqual(got, missionPollRequest{}) {
		t.Fatal("existing byte limit exceeded")
	}
}
