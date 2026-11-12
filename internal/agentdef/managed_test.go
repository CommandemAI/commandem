package agentdef

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestManagedFuturePortableSchemaIsReadOnly(t *testing.T) {
	for _, format := range []Format{FormatJSON, FormatYAML} {
		t.Run(string(format), func(t *testing.T) {
			def, err := ImportManaged(managedFixture(t, "blank-agent", FormatJSON), FormatJSON)
			if err != nil {
				t.Fatal(err)
			}
			def.Version = CurrentVersion + 1
			if err := Validate(def); err != nil {
				t.Fatalf("future-schema read-only inspection was not delivered: %v", err)
			}
			output, err := ExportManaged(def, format)
			if !errors.Is(err, ErrNewerSchema) || output != nil {
				t.Fatalf("future portable schema was converted into Managed wire data: %v", err)
			}
		})
	}
}

func managedFixture(t *testing.T, name string, format Format) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "managed", name+"."+string(format)))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func managedObject(t *testing.T, data []byte, format Format) map[string]any {
	t.Helper()
	object, err := DecodeObject(data, format)
	if err != nil {
		t.Fatalf("decode Managed object: %v", err)
	}
	return object
}

func managedReexport(t *testing.T, data []byte, from, to Format) (Definition, map[string]any) {
	t.Helper()
	def, err := ImportManaged(data, from)
	if err != nil {
		t.Fatalf("import Managed %s: %v", from, err)
	}
	result, err := ExportManaged(def, to)
	if err != nil {
		t.Fatalf("export Managed %s: %v", to, err)
	}
	return def, managedObject(t, result, to)
}

func TestManagedRoundTripGolden(t *testing.T) {
	for _, name := range []string{"blank-agent", "deep-researcher"} {
		for _, from := range []Format{FormatYAML, FormatJSON} {
			for _, to := range []Format{FormatYAML, FormatJSON} {
				t.Run(name+"/"+string(from)+"-to-"+string(to), func(t *testing.T) {
					data := managedFixture(t, name, from)
					before := managedObject(t, data, from)
					def, after := managedReexport(t, data, from, to)
					if def.Schema != SchemaName || def.Version != CurrentVersion || def.Name != before["name"] || def.Slug != NormalizeSlug(def.Name) {
						t.Fatalf("typed definition was not populated: %+v", def)
					}
					if def.Permissions.Mode != PermissionAsk || def.Permissions.Policy != "fleet" {
						t.Fatalf("local conservative permissions not set: %+v", def.Permissions)
					}
					if !reflect.DeepEqual(before, after) {
						t.Fatalf("Managed wire object changed\nbefore: %#v\nafter:  %#v", before, after)
					}
				})
			}
		}
	}
}

func TestDeepResearcherNoMultiagentEmitted(t *testing.T) {
	for _, format := range []Format{FormatYAML, FormatJSON} {
		t.Run(string(format), func(t *testing.T) {
			data := managedFixture(t, "deep-researcher", format)
			before := managedObject(t, data, format)
			if _, present := before["multiagent"]; present {
				t.Fatal("control fixture unexpectedly has multiagent")
			}
			def, after := managedReexport(t, data, format, format)
			if def.Multiagent != nil {
				t.Fatalf("import invented a multiagent block: %+v", def.Multiagent)
			}
			for _, key := range []string{"multiagent", "mcp_servers", "skills"} {
				if _, present := after[key]; present {
					t.Errorf("export invented absent %s: %#v", key, after[key])
				}
			}
			if after["name"] != "Deep researcher" || !reflect.DeepEqual(before["metadata"], after["metadata"]) {
				t.Fatalf("export omitted fixture fields instead of preserving absence: %#v", after)
			}
		})
	}
}

func TestAdvisorPairingPreserved(t *testing.T) {
	for _, format := range []Format{FormatYAML, FormatJSON} {
		t.Run(string(format), func(t *testing.T) {
			def, after := managedReexport(t, managedFixture(t, "blank-agent", format), format, format)
			if def.Model.ID != "claude-opus-5-5" || def.Multiagent == nil || def.Multiagent.Advisor == nil || def.Multiagent.Advisor.Model != "claude-haiku-5-5" {
				t.Fatalf("typed importer altered or rejected Console's advisor pairing: %+v", def)
			}
			model, ok := after["model"].(map[string]any)
			if !ok || model["id"] != "claude-opus-5-5" {
				t.Fatalf("agent model changed: %#v", after["model"])
			}
			multiagent, ok := after["multiagent"].(map[string]any)
			if !ok {
				t.Fatalf("multiagent block missing: %#v", after)
			}
			advisor, ok := multiagent["advisor"].(map[string]any)
			if !ok || advisor["model"] != "claude-haiku-5-5" {
				t.Fatalf("advisor changed: %#v", multiagent["advisor"])
			}
		})
	}
}

func TestUnknownFieldPassthrough(t *testing.T) {
	for _, format := range []Format{FormatYAML, FormatJSON} {
		t.Run(string(format), func(t *testing.T) {
			before := managedObject(t, managedFixture(t, "blank-agent", format), format)
			tools := before["tools"].([]any)
			tool := tools[0].(map[string]any)
			unknown := managedObject(t, []byte(`{"foo":{"large":9007199254740993,"precise":1.234567890123456789,"null":null,"empty":[],"nested":[true,"on",{"retained":"yes"}]}}`), FormatJSON)
			unknown["type"] = "read"
			tool["configs"] = []any{unknown}
			before["future_field"] = map[string]any{"retained": true}
			data, err := EncodeObject(before, format)
			if err != nil {
				t.Fatal(err)
			}
			def, err := ImportManaged(data, format)
			if err != nil {
				t.Fatal(err)
			}
			def.System = "An explicitly edited system prompt."
			out, err := ExportManaged(def, format)
			if err != nil {
				t.Fatal(err)
			}
			after := managedObject(t, out, format)
			before["system"] = def.System
			if !reflect.DeepEqual(before, after) {
				t.Fatalf("known edit erased or rounded unknown wire fields\nbefore: %#v\nafter: %#v", before, after)
			}
		})
	}
}

func TestManagedAppendixFixtureBytes(t *testing.T) {
	hashes := map[string]string{
		"blank-agent.yaml":     "264fa38f9fad3f3b73dab2f170d8c9b19edf749a279068aab05bcd6ec5083337",
		"deep-researcher.yaml": "d23b00cbdc8bc4c9e875ebdfe02f39e75ffc9c9743d6f0b94e8af56a2a52d609",
		"blank-agent.json":     "f88e648105af48a2206570673a37356ef557ee9b3661cdf87448ba8c49bb7b9c",
		"deep-researcher.json": "b7563e729677c50640640142b41d2f5e720d8d8b4f7147d6c484f1178faf600a",
	}
	for name, expected := range hashes {
		data, err := os.ReadFile(filepath.Join("testdata", "managed", name))
		if err != nil {
			t.Fatal(err)
		}
		if got := fmt.Sprintf("%x", sha256.Sum256(data)); got != expected {
			t.Errorf("%s no longer byte-exact: got %s", name, got)
		}
	}
	for _, name := range []string{"blank-agent", "deep-researcher"} {
		yaml := managedObject(t, managedFixture(t, name, FormatYAML), FormatYAML)
		json := managedObject(t, managedFixture(t, name, FormatJSON), FormatJSON)
		if !reflect.DeepEqual(yaml, json) {
			t.Errorf("%s JSON twin disagrees with exact Appendix YAML", name)
		}
	}
}

func TestManagedModelAndEffortFormsPreserved(t *testing.T) {
	fixtures := []string{
		`{"name":"String model","model":"claude-opus-5-5","system":"exact"}`,
		`{"name":"Object effort","model":{"id":"claude-opus-5-5","effort":{"type":"low","future":true},"speed":"fast","inference_geo":"eu","future_model":[]},"system":"exact"}`,
	}
	for index, fixture := range fixtures {
		for _, format := range []Format{FormatYAML, FormatJSON} {
			t.Run(fmt.Sprintf("%d/%s", index, format), func(t *testing.T) {
				before := managedObject(t, []byte(fixture), FormatJSON)
				data, err := EncodeObject(before, format)
				if err != nil {
					t.Fatal(err)
				}
				_, after := managedReexport(t, data, format, format)
				if !reflect.DeepEqual(before, after) {
					t.Fatalf("value forms changed: %#v -> %#v", before, after)
				}
			})
		}
	}
}

func TestManagedKnownEditsPreserveWireExtras(t *testing.T) {
	before := managedObject(t, []byte(`{"name":"Before","description":"before","model":{"id":"claude-opus-5-5","effort":{"type":"low","future":"keep"},"future_model":true},"system":"before","metadata":{"template":"unchanged"},"multiagent":{"type":"multiagent_20261001","advisor":{"type":"enabled","model":{"id":"claude-haiku-5-5","future_advisor":true},"future":[]},"future_multiagent":null}}`), FormatJSON)
	def, err := ImportManaged([]byte(`{"name":"Before","description":"before","model":{"id":"claude-opus-5-5","effort":{"type":"low","future":"keep"},"future_model":true},"system":"before","metadata":{"template":"unchanged"},"multiagent":{"type":"multiagent_20261001","advisor":{"type":"enabled","model":{"id":"claude-haiku-5-5","future_advisor":true},"future":[]},"future_multiagent":null}}`), FormatJSON)
	if err != nil {
		t.Fatal(err)
	}
	def.Name, def.Description, def.System = "After", "after", "after"
	def.Model.ID, def.Model.Effort = "claude-sonnet-5-5", "high"
	def.Multiagent.Advisor.Model = "claude-opus-5-5"
	out, err := ExportManaged(def, FormatJSON)
	if err != nil {
		t.Fatal(err)
	}
	before["name"], before["description"], before["system"] = "After", "after", "after"
	model := before["model"].(map[string]any)
	model["id"] = "claude-sonnet-5-5"
	model["effort"].(map[string]any)["type"] = "high"
	before["multiagent"].(map[string]any)["advisor"].(map[string]any)["model"].(map[string]any)["id"] = "claude-opus-5-5"
	if after := managedObject(t, out, FormatJSON); !reflect.DeepEqual(before, after) {
		t.Fatalf("mapped edits lost extras: %#v -> %#v", before, after)
	}
}

func TestManagedPermissionEditsRefused(t *testing.T) {
	for _, change := range []struct {
		name  string
		apply func(*Permissions)
	}{
		{"mode", func(p *Permissions) { p.Mode = PermissionEdit }},
		{"policy", func(p *Permissions) { p.Policy = "" }},
		{"web", func(p *Permissions) { p.AllowWeb = true }},
	} {
		t.Run(change.name, func(t *testing.T) {
			def, err := ImportManaged(managedFixture(t, "blank-agent", FormatJSON), FormatJSON)
			if err != nil {
				t.Fatal(err)
			}
			change.apply(&def.Permissions)
			if err := Validate(def); err != nil {
				t.Fatalf("permission treatment never reached valid export admission: %v", err)
			}
			output, err := ExportManaged(def, FormatJSON)
			if err == nil || !strings.Contains(err.Error(), "D7") || output != nil {
				t.Fatalf("unresolved permission-policy choice was not refused without output: %v", err)
			}
		})
	}
}

func TestManagedUnsupportedEditsRefused(t *testing.T) {
	for _, change := range []struct {
		name  string
		apply func(*Definition)
	}{
		{"new capability", func(d *Definition) { d.Tools.Allow = []string{"read"} }},
		{"unlinked skill", func(d *Definition) { d.Skills = []string{"unlinked-skill"} }},
		{"custom tool", func(d *Definition) { d.Tools.Custom = []map[string]any{{"type": "custom"}} }},
	} {
		t.Run(change.name, func(t *testing.T) {
			def, err := ImportManaged(managedFixture(t, "deep-researcher", FormatJSON), FormatJSON)
			if err != nil {
				t.Fatal(err)
			}
			change.apply(&def)
			if _, err := ExportManaged(def, FormatJSON); err == nil {
				t.Fatal("unsupported edit silently lost data or guessed a wire contract")
			}
		})
	}
}

func TestManagedYAMLStringScalarsStrict(t *testing.T) {
	for _, field := range []string{"name", "description", "system", "model"} {
		t.Run(field, func(t *testing.T) {
			data := "name: Valid\n" + field + ": no\n"
			if field == "name" {
				data = "name: no\n"
			}
			if _, err := ImportManaged([]byte(data), FormatYAML); err == nil || !strings.Contains(err.Error(), `"no"`) {
				t.Fatalf("ambiguous string missing quoted correction: %v", err)
			}
		})
	}
	good := []byte("name: Valid\nmodel: \"no\"\nsystem: 'on'\nmetadata:\n  unknown: no\n")
	if _, err := ImportManaged(good, FormatYAML); err != nil {
		t.Fatalf("quoted string or opaque unknown scalar refused: %v", err)
	}
}

func TestManagedNullAndUnknownBlocksPreserved(t *testing.T) {
	fixtures := []string{
		`{"name":"Nullable","tools":null,"mcp_servers":null,"skills":null,"multiagent":null,"metadata":null,"model":{"id":"claude-opus-5-5","speed":{"future":"retained"},"inference_geo":null}}`,
		`{"name":"Legacy","multiagent":{"type":"coordinator","future":{"preserve":true}},"model":"claude-opus-5-5"}`,
	}
	for index, fixture := range fixtures {
		for _, format := range []Format{FormatYAML, FormatJSON} {
			t.Run(fmt.Sprintf("%d/%s", index, format), func(t *testing.T) {
				before := managedObject(t, []byte(fixture), FormatJSON)
				data, err := EncodeObject(before, format)
				if err != nil {
					t.Fatal(err)
				}
				_, after := managedReexport(t, data, format, format)
				if !reflect.DeepEqual(before, after) {
					t.Fatalf("nulls or unmodeled fields changed: %#v -> %#v", before, after)
				}
			})
		}
	}
}

func TestManagedServerFieldsRemainInProvenance(t *testing.T) {
	data := []byte(`{"name":"Deployed","model":"claude-opus-5-5","id":"agent-fixture","version":7,"created_at":"2026-10-13T00:00:00Z","updated_at":"2026-10-13T01:00:00Z","future_field":"kept"}`)
	def, after := managedReexport(t, data, FormatJSON, FormatJSON)
	if def.Provenance.Managed == nil || def.Provenance.Managed.AgentID != "agent-fixture" || def.Provenance.Managed.Version != 7 {
		t.Fatalf("server identity not recorded: %+v", def.Provenance)
	}
	for _, key := range []string{"id", "version", "created_at", "updated_at"} {
		if _, present := after[key]; present {
			t.Errorf("server-only field %s sent on create", key)
		}
	}
	if after["future_field"] != "kept" {
		t.Fatalf("unmodeled field dropped: %#v", after)
	}
	raw := managedObject(t, []byte(def.Managed.Raw), FormatJSON)
	if raw["id"] != "agent-fixture" || raw["created_at"] != "2026-10-13T00:00:00Z" {
		t.Fatalf("server receipt erased from retained raw: %#v", raw)
	}
}

func TestManagedExplicitCapabilityEditsRetainConfig(t *testing.T) {
	data := []byte(`{"name":"Configured","tools":[{"type":"agent_toolset_20260401","configs":[{"type":"read","enabled":true,"foo":{"retained":true}},{"type":"grep","enabled":false,"unknown":[]}],"default_config":{"permission_policy":{"type":"auto"}}}]}`)
	def, err := ImportManaged(data, FormatJSON)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(def.Tools.Allow, []string{"read"}) {
		t.Fatalf("explicit enabled configuration not mapped: %#v", def.Tools.Allow)
	}
	def.Tools.Allow = []string{"grep"}
	out, err := ExportManaged(def, FormatJSON)
	if err != nil {
		t.Fatal(err)
	}
	after := managedObject(t, out, FormatJSON)
	tool := after["tools"].([]any)[0].(map[string]any)
	configs := tool["configs"].([]any)
	if configs[0].(map[string]any)["enabled"] != false || configs[1].(map[string]any)["enabled"] != true {
		t.Fatalf("explicit configuration edit lost: %#v", configs)
	}
	if !reflect.DeepEqual(configs[0].(map[string]any)["foo"], map[string]any{"retained": true}) {
		t.Fatalf("unknown config removed: %#v", configs[0])
	}
	if tool["default_config"].(map[string]any)["permission_policy"].(map[string]any)["type"] != "auto" {
		t.Fatal("capability edit invented a permission policy")
	}
}

func TestManagedReferenceEditDoesNotAddUnchangedVersion(t *testing.T) {
	data := []byte(`{"name":"References","multiagent":{"type":"multiagent_20261001","subagents":{"type":"enabled","predefined_agents":[{"type":"agent","id":"agent-first","version":2,"future":"keep"},{"type":"agent","id":"agent-no-version","future":[]}],"future_group":true}}}`)
	def, err := ImportManaged(data, FormatJSON)
	if err != nil {
		t.Fatal(err)
	}
	def.Multiagent.Subagents.Agents[0].Version = 3
	out, err := ExportManaged(def, FormatJSON)
	if err != nil {
		t.Fatal(err)
	}
	after := managedObject(t, out, FormatJSON)
	group := after["multiagent"].(map[string]any)["subagents"].(map[string]any)
	agents := group["predefined_agents"].([]any)
	first := agents[0].(map[string]any)
	second := agents[1].(map[string]any)
	if fmt.Sprint(first["version"]) != "3" || first["future"] != "keep" {
		t.Fatalf("requested reference edit not retained: %#v", first)
	}
	if _, present := second["version"]; present {
		t.Fatalf("unchanged reference invented version: %#v", second)
	}
	if group["future_group"] != true {
		t.Fatal("unknown group field lost")
	}
}

func TestManagedMCPURLEditPreservesUnknownFields(t *testing.T) {
	data := []byte(`{"name":"MCP","mcp_servers":[{"type":"url","name":"fixture","url":"https://old.invalid/mcp","future":{"keep":true}},{"type":"future_transport","future":[]}],"future_root":null}`)
	def, err := ImportManaged(data, FormatJSON)
	if err != nil {
		t.Fatal(err)
	}
	def.MCPServers[0].URL = "https://new.invalid/mcp"
	out, err := ExportManaged(def, FormatJSON)
	if err != nil {
		t.Fatal(err)
	}
	before := managedObject(t, data, FormatJSON)
	before["mcp_servers"].([]any)[0].(map[string]any)["url"] = "https://new.invalid/mcp"
	if after := managedObject(t, out, FormatJSON); !reflect.DeepEqual(before, after) {
		t.Fatalf("MCP edit changed opaque data: %#v -> %#v", before, after)
	}
}

func TestManagedNamesWithInvalidDerivedSlugRoundTrip(t *testing.T) {
	for _, name := range []string{"研究係", strings.Repeat("a", 129)} {
		for _, format := range []Format{FormatYAML, FormatJSON} {
			t.Run(fmt.Sprintf("%d/%s", len(name), format), func(t *testing.T) {
				before := map[string]any{"name": name, "system": "synthetic import fixture"}
				data, err := EncodeObject(before, format)
				if err != nil {
					t.Fatal(err)
				}
				def, after := managedReexport(t, data, format, format)
				expected := fmt.Sprintf("agent-%x", sha256.Sum256([]byte(name)))
				if def.Name != name || def.Slug != expected || !IsSlug(def.Slug) {
					t.Fatalf("fallback changed name or used a partial hash: name=%q slug=%q", def.Name, def.Slug)
				}
				if !reflect.DeepEqual(before, after) {
					t.Fatalf("accepted Managed name did not roundtrip: %#v -> %#v", before, after)
				}
			})
		}
	}
}

func TestManagedYAMLStringScalarsThroughAliasesAndMerges(t *testing.T) {
	for name, data := range map[string]string{
		"alias": "name: Valid\nopaque: &word no\nmodel: *word\n",
		"merge": "name: Valid\nopaque: &base\n  model: no\n<<: *base\n",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := ImportManaged([]byte(data), FormatYAML); err == nil || !strings.Contains(err.Error(), `"no"`) {
				t.Fatalf("inherited unquoted string escaped strict check: %v", err)
			}
		})
	}
	for name, data := range map[string]string{
		"quoted alias": "name: Valid\nopaque: &word \"no\"\nmodel: *word\n",
		"quoted merge": "name: Valid\nopaque: &base\n  model: \"no\"\n<<: *base\n",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := ImportManaged([]byte(data), FormatYAML); err != nil {
				t.Fatalf("quoted inherited string refused: %v", err)
			}
		})
	}
}

func TestManagedPassthroughModelStringFormsAreStrict(t *testing.T) {
	for _, field := range []string{"speed", "inference_geo"} {
		t.Run(field, func(t *testing.T) {
			bad := "name: Valid\nmodel:\n  id: claude-opus-5-5\n  " + field + ": no\n"
			if _, err := ImportManaged([]byte(bad), FormatYAML); err == nil || !strings.Contains(err.Error(), `"no"`) {
				t.Fatalf("projected bare string escaped strict typing: %v", err)
			}
			good := "name: Valid\nmodel:\n  id: claude-opus-5-5\n  " + field + ": \"no\"\n"
			def, after := managedReexport(t, []byte(good), FormatYAML, FormatJSON)
			if after["model"].(map[string]any)[field] != "no" {
				t.Fatal("quoted passthrough string changed")
			}
			if field == "speed" && def.Model.Speed != "no" {
				t.Fatal("quoted speed projection lost")
			}
			if field == "inference_geo" && def.Model.InferenceGeo != "no" {
				t.Fatal("quoted geo projection lost")
			}
		})
	}
}

// TestManagedExportIgnoresPersonaRole: persona.role is commandem-only (the
// design's cmd-only class). Declaring it on an imported definition must not
// add, change or drop anything on the Managed wire object.
func TestManagedExportIgnoresPersonaRole(t *testing.T) {
	for _, name := range []string{"blank-agent", "deep-researcher"} {
		for _, format := range []Format{FormatYAML, FormatJSON} {
			t.Run(name+"/"+string(format), func(t *testing.T) {
				data := managedFixture(t, name, format)
				before := managedObject(t, data, format)
				def, err := ImportManaged(data, format)
				if err != nil {
					t.Fatal(err)
				}
				def.Persona = &Persona{Role: PersonaReviewer}
				out, err := ExportManaged(def, format)
				if err != nil {
					t.Fatal(err)
				}
				if after := managedObject(t, out, format); !reflect.DeepEqual(before, after) {
					t.Fatalf("persona.role leaked into or altered the Managed object\nbefore: %#v\nafter:  %#v", before, after)
				}
			})
		}
	}
}
