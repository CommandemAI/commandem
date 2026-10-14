package agentdef

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// Admission must check every key that the final JSON struct decoder can bind.
// Unknown metadata keys remain data; they must not be globally case-folded.
func TestCodecKnownFieldAliasesRespectStrictTypes(t *testing.T) {
	jsonDefinition := func(model string) []byte {
		return []byte(`{"schema":"commandem.agent","version":1,"name":"Alias fixture","slug":"alias-fixture","model":` + model + `}`)
	}
	yamlDefinition := func(model string) []byte {
		return []byte("schema: commandem.agent\nversion: 1\nname: Alias fixture\nslug: alias-fixture\nmodel: " + model + "\n")
	}
	for _, tc := range []struct {
		name   string
		format Format
		data   []byte
		quote  bool
	}{
		{"yaml_canonical_ambiguous", FormatYAML, yamlDefinition("{id: no}"), true},
		{"yaml_alias_ambiguous", FormatYAML, yamlDefinition("{ID: no}"), true},
		{"json_canonical_null", FormatJSON, jsonDefinition(`{"id":null}`), false},
		{"json_alias_null", FormatJSON, jsonDefinition(`{"ID":null}`), false},
		{"json_competing_aliases", FormatJSON, jsonDefinition(`{"ID":"one","id":"two"}`), false},
		{"yaml_competing_aliases", FormatYAML, yamlDefinition("{ID: one, id: two}"), false},
		{"toml_competing_aliases", FormatTOML, []byte("schema = 'commandem.agent'\nversion = 1\nname = 'Alias fixture'\nslug = 'alias-fixture'\n[model]\nID = 'one'\nid = 'two'\n"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Decode(tc.data, tc.format)
			if err == nil {
				t.Fatal("known-field alias bypassed strict admission")
			}
			if tc.quote && !strings.Contains(err.Error(), `"no"`) {
				t.Fatalf("ambiguous string refusal lacks the quoted fix: %v", err)
			}
		})
	}
	t.Run("well_typed_alias", func(t *testing.T) {
		for _, tc := range []struct {
			format Format
			data   []byte
		}{
			{FormatJSON, jsonDefinition(`{"ID":"no"}`)},
			{FormatYAML, yamlDefinition("{ID: 'no'}")},
		} {
			def, err := Decode(tc.data, tc.format)
			if err != nil || def.Model.ID != "no" {
				t.Fatalf("well-typed single alias lost existing binding: %v", err)
			}
		}
	})
	t.Run("unknown_metadata_keys_remain_distinct", func(t *testing.T) {
		def, err := Decode([]byte(`{"schema":"commandem.agent","version":1,"name":"Alias fixture","slug":"alias-fixture","metadata":{"ID":null,"id":"no"}}`), FormatJSON)
		if err != nil || len(def.Metadata) != 2 || def.Metadata["id"] != "no" {
			t.Fatalf("unknown metadata was interpreted as schema fields: %v", err)
		}
		if value, ok := def.Metadata["ID"]; !ok || value != nil {
			t.Fatal("unknown metadata capitalization or null was lost")
		}
	})
}

func codecFixture() Definition {
	d := New("Codec fixture")
	d.Description = "One schema in three encodings."
	d.System = "Read repository files."
	d.Model = Model{ID: "claude-opus-5-5", Effort: "low"}
	d.Routing = Routing{Engine: EngineClaude, Role: "research", Account: "console"}
	d.Tools = Tools{Allow: []string{"read", "grep"}, Custom: []map[string]any{{"type": "custom", "large": json.Number("9007199254740993"), "empty": []any{}}}}
	d.Skills = []string{"causal-debugging"}
	d.Multiagent = &Multiagent{Advisor: &Advisor{Enabled: true, Role: "super", Model: "claude-haiku-5-5"}}
	d.Metadata = map[string]any{"template": "codec", "count": json.Number("42"), "ratio": json.Number("1.25")}
	d.Managed = Managed{Raw: `{"source":"fixture"}`}
	return d
}

// This fixture is independently written in each encoding. Encoding a single
// model three times alone could hide a decoder and encoder making the same error.
func TestEncodingsEquivalent(t *testing.T) {
	fixtures := map[Format]string{
		FormatTOML: `schema = "commandem.agent"
version = 1
name = "Codec fixture"
slug = "codec-fixture"
description = "One schema in three encodings."
system = "Read repository files."
skills = ["causal-debugging"]
[model]
id = "claude-opus-5-5"
effort = "low"
[routing]
engine = "claude"
role = "research"
account = "console"
[tools]
allow = ["read", "grep"]
custom = [{ type = "custom", large = 9007199254740993, empty = [] }]
[permissions]
mode = "ask"
policy = "fleet"
[multiagent.advisor]
enabled = true
role = "super"
model = "claude-haiku-5-5"
[metadata]
template = "codec"
count = 42
ratio = 1.25
[managed]
raw = '{"source":"fixture"}'
`,
		FormatYAML: `schema: commandem.agent
version: 1
name: Codec fixture
slug: codec-fixture
description: One schema in three encodings.
system: Read repository files.
skills: [causal-debugging]
model: {id: claude-opus-5-5, effort: low}
routing: {engine: claude, role: research, account: console}
tools:
  allow: [read, grep]
  custom: [{type: custom, large: 9007199254740993, empty: []}]
permissions: {mode: ask, policy: fleet}
multiagent:
  advisor: {enabled: true, role: super, model: claude-haiku-5-5}
metadata: {template: codec, count: 42, ratio: 1.25}
managed: {raw: '{"source":"fixture"}'}
`,
		FormatJSON: `{"schema":"commandem.agent","version":1,"name":"Codec fixture","slug":"codec-fixture","description":"One schema in three encodings.","system":"Read repository files.","skills":["causal-debugging"],"model":{"id":"claude-opus-5-5","effort":"low"},"routing":{"engine":"claude","role":"research","account":"console"},"tools":{"allow":["read","grep"],"custom":[{"type":"custom","large":9007199254740993,"empty":[]}]},"permissions":{"mode":"ask","policy":"fleet"},"multiagent":{"advisor":{"enabled":true,"role":"super","model":"claude-haiku-5-5"}},"metadata":{"template":"codec","count":42,"ratio":1.25},"managed":{"raw":"{\"source\":\"fixture\"}"}}`,
	}
	want := codecFixture()
	for _, format := range []Format{FormatTOML, FormatYAML, FormatJSON} {
		t.Run(string(format), func(t *testing.T) {
			got, err := Decode([]byte(fixtures[format]), format)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("decoded model differs:\n got %#v\nwant %#v", got, want)
			}
		})
	}
	d := want
	for _, format := range []Format{FormatTOML, FormatYAML, FormatJSON, FormatTOML} {
		encoded, err := Encode(d, format)
		if err != nil {
			t.Fatalf("encode %s: %v", format, err)
		}
		d, err = Decode(encoded, format)
		if err != nil {
			t.Fatalf("decode %s: %v\n%s", format, err, encoded)
		}
		if !reflect.DeepEqual(d, want) {
			t.Fatalf("%s conversion changed model: %#v", format, d)
		}
	}
	t.Run("empty collections", func(t *testing.T) {
		empty := New("Empty collections")
		empty.Skills = []string{}
		empty.MCPServers = []MCPServer{}
		empty.Tools.Allow = []string{}
		empty.Tools.Custom = []map[string]any{}
		empty.Metadata = map[string]any{}
		empty.Multiagent = &Multiagent{Subagents: &AgentGroup{Agents: []AgentRef{}}}
		for _, format := range []Format{FormatTOML, FormatYAML, FormatJSON} {
			encoded, err := Encode(empty, format)
			if err != nil {
				t.Fatalf("encode %s: %v", format, err)
			}
			got, err := Decode(encoded, format)
			if err != nil {
				t.Fatalf("decode %s: %v\n%s", format, err, encoded)
			}
			if !reflect.DeepEqual(got, empty) {
				t.Fatalf("%s dropped nonnil empty collections:\n got %#v\nwant %#v", format, got, empty)
			}
		}
	})
}

func yamlDefinition(model string) []byte {
	return []byte("schema: commandem.agent\nversion: 1\nname: Norway fixture\nslug: norway-fixture\npermissions: {mode: ask, policy: fleet}\n" + model + "\n")
}

func TestYAMLNorwayRefused(t *testing.T) {
	for _, value := range []string{"no", "yes", "on", "off", "1.10", "true", "null"} {
		t.Run(value, func(t *testing.T) {
			_, err := Decode(yamlDefinition("model: {id: "+value+"}"), FormatYAML)
			if err == nil || !strings.Contains(err.Error(), "model.id") || !strings.Contains(err.Error(), "\""+value+"\"") {
				t.Fatalf("bare string needs a quoted fix, got %v", err)
			}
			d, err := Decode(yamlDefinition("model: {id: \""+value+"\"}"), FormatYAML)
			if err != nil {
				t.Fatal(err)
			}
			if d.Model.ID != value {
				t.Fatalf("quoted value changed: %q", d.Model.ID)
			}
		})
	}
	// A canonical model is an object. The Console's scalar model form belongs
	// to Managed import; quoting this top-level scalar alone does not fix shape.
	_, err := Decode(yamlDefinition("model: no"), FormatYAML)
	if err == nil || !strings.Contains(err.Error(), "object") || !strings.Contains(err.Error(), `"no"`) {
		t.Fatalf("top-level model scalar diagnostic: %v", err)
	}
	for name, model := range map[string]string{
		"alias": "value: &value no\nmodel: {id: *value}",
		"merge": "defaults: &defaults {id: no}\nmodel: {<<: *defaults}",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Decode(yamlDefinition(model), FormatYAML); err == nil || !strings.Contains(err.Error(), "model.id") {
				t.Fatalf("alias/merge lost original bare scalar: %v", err)
			}
		})
	}
}

func TestAmbiguousSlugRefused(t *testing.T) {
	extensions := []string{".toml", ".yaml", ".yml", ".json"}
	for i, first := range extensions {
		for _, second := range extensions[i+1:] {
			t.Run(first+second, func(t *testing.T) {
				dir := t.TempDir()
				for _, ext := range []string{first, second} {
					if err := os.WriteFile(filepath.Join(dir, "fixture"+ext), []byte("fixture"), 0600); err != nil {
						t.Fatal(err)
					}
				}
				_, _, err := ResolveSource(dir, "fixture")
				if err == nil || !strings.Contains(err.Error(), "ambiguous") {
					t.Fatalf("same slug silently selected a format: %v", err)
				}
			})
		}
	}
	for _, ext := range extensions {
		t.Run("unique"+ext, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "fixture"+ext)
			if err := os.WriteFile(path, []byte("fixture"), 0600); err != nil {
				t.Fatal(err)
			}
			got, format, err := ResolveSource(dir, "fixture")
			if err != nil || got != path {
				t.Fatalf("unique source got %q: %v", got, err)
			}
			want, _ := DetectFormat(path)
			if format != want {
				t.Fatalf("format %q, want %q", format, want)
			}
		})
	}
}

func TestCodecStrictScalarTyping(t *testing.T) {
	cases := []struct {
		name   string
		format Format
		data   string
	}{
		{"JSON number name", FormatJSON, `{"schema":"commandem.agent","version":1,"name":12,"slug":"fixture"}`},
		{"JSON boolean name", FormatJSON, `{"schema":"commandem.agent","version":1,"name":true,"slug":"fixture"}`},
		{"JSON null name", FormatJSON, `{"schema":"commandem.agent","version":1,"name":null,"slug":"fixture"}`},
		{"JSON float version", FormatJSON, `{"schema":"commandem.agent","version":1.0,"name":"Fixture","slug":"fixture"}`},
		{"JSON string bool", FormatJSON, `{"schema":"commandem.agent","version":1,"name":"Fixture","slug":"fixture","permissions":{"allow_web":"true"}}`},
		{"TOML boolean name", FormatTOML, "schema='commandem.agent'\nversion=1\nname=true\nslug='fixture'"},
		{"TOML float version", FormatTOML, "schema='commandem.agent'\nversion=1.0\nname='Fixture'\nslug='fixture'"},
		{"TOML string bool", FormatTOML, "schema='commandem.agent'\nversion=1\nname='Fixture'\nslug='fixture'\n[permissions]\nallow_web='true'"},
		{"YAML float version", FormatYAML, "schema: commandem.agent\nversion: 1.0\nname: Fixture\nslug: fixture"},
		{"YAML string bool", FormatYAML, "schema: commandem.agent\nversion: 1\nname: Fixture\nslug: fixture\npermissions: {allow_web: \"true\"}"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, err := Decode([]byte(c.data), c.format); err == nil {
				t.Fatal("scalar was silently coerced")
			}
		})
	}
}

func TestCodecObjectRefusesAmbiguousDocuments(t *testing.T) {
	cases := []struct {
		name   string
		format Format
		data   string
	}{
		{"JSON duplicate", FormatJSON, `{"name":"first","name":"second"}`},
		{"JSON two docs", FormatJSON, `{} {}`},
		{"JSON array", FormatJSON, `[]`},
		{"YAML duplicate", FormatYAML, "name: first\nname: second\n"},
		{"YAML two docs", FormatYAML, "name: first\n---\nname: second\n"},
		{"YAML nonstring key", FormatYAML, "1: value\n"},
		{"YAML custom tag", FormatYAML, "value: !custom text\n"},
		{"YAML custom mapping tag", FormatYAML, "value: !custom {field: text}\n"},
		{"YAML custom sequence tag", FormatYAML, "value: !custom [text]\n"},
		{"YAML merge alias to sequence", FormatYAML, "anchors: &maps [{field: text}]\nvalue: {<<: *maps}\n"},
		{"YAML infinity", FormatYAML, "value: .inf\n"},
		{"YAML invalid null tag", FormatYAML, "value: !!null notnull\n"},
		{"YAML cyclic alias", FormatYAML, "value: &v [*v]\n"},
		{"TOML duplicate", FormatTOML, "name='first'\nname='second'\n"},
		{"TOML timestamp", FormatTOML, "value=2026-01-01T00:00:00Z\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, err := DecodeObject([]byte(c.data), c.format); err == nil {
				t.Fatal("ambiguous/non-JSON input admitted")
			}
		})
	}
}

func TestCodecObjectPreservesExactNumbersNullAndEmpty(t *testing.T) {
	input := []byte(`{"integer":9007199254740993,"fraction":0.12345678901234567890123456789,"huge":1e1000,"tiny":1e-1000,"null":null,"empty":[],"object":{}}`)
	want, err := DecodeObject(input, FormatJSON)
	if err != nil {
		t.Fatal(err)
	}
	if _, exists := want["absent"]; exists {
		t.Fatal("invented absent field")
	}
	for _, format := range []Format{FormatJSON, FormatYAML} {
		wire, err := EncodeObject(want, format)
		if err != nil {
			t.Fatal(err)
		}
		got, err := DecodeObject(wire, format)
		if err != nil {
			t.Fatalf("%s: %v\n%s", format, err, wire)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%s changed unknown scalar data: %#v", format, got)
		}
	}
	for name, obj := range map[string]map[string]any{
		"null":      {"value": nil},
		"precision": {"value": json.Number("0.12345678901234567890123456789")},
	} {
		t.Run("TOML refuses "+name, func(t *testing.T) {
			if _, err := EncodeObject(obj, FormatTOML); err == nil {
				t.Fatal("unrepresentable TOML value silently lost/rounded")
			}
		})
	}
}

func TestCodecYAMLMergesPreserveQuotedStrings(t *testing.T) {
	data := yamlDefinition("first: &first {id: \"no\", effort: low}\nsecond: &second {id: claude-haiku-5-5}\nmodel: {<<: [*first, *second]}")
	d, err := Decode(data, FormatYAML)
	if err != nil {
		t.Fatal(err)
	}
	if d.Model.ID != "no" || d.Model.Effort != "low" {
		t.Fatalf("YAML merge precedence changed: %#v", d.Model)
	}
	data = yamlDefinition("defaults: &defaults {id: no}\nmodel: {<<: *defaults, id: claude-opus-5-5}")
	d, err = Decode(data, FormatYAML)
	if err != nil {
		t.Fatal(err)
	}
	if d.Model.ID != "claude-opus-5-5" {
		t.Fatalf("explicit key failed to override merge: %#v", d.Model)
	}
}

func TestCodecBoundsAndValidation(t *testing.T) {
	for _, format := range []Format{FormatTOML, FormatYAML, FormatJSON} {
		if _, err := DecodeObject(bytes.Repeat([]byte(" "), MaxFileBytes+1), format); err == nil {
			t.Fatalf("%s oversized document accepted", format)
		}
	}
	d := New("Invalid floor")
	d.Tools.Allow = []string{"ssh"}
	for _, format := range []Format{FormatTOML, FormatYAML, FormatJSON} {
		if _, err := Encode(d, format); err == nil {
			t.Fatalf("%s bypassed common validator", format)
		}
	}
	if _, _, err := ResolveSource(t.TempDir(), "../escape"); err == nil {
		t.Fatal("invalid slug admitted")
	}
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "fixture.yaml"), 0700); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ResolveSource(dir, "fixture"); err == nil {
		t.Fatal("directory selected as definition")
	}
}

func TestCodecYAMLAliasExpansionBounded(t *testing.T) {
	var source strings.Builder
	source.WriteString("a0: &a0 [\"" + strings.Repeat("x", 128) + "\"]\n")
	for level := 1; level <= 20; level++ {
		fmt.Fprintf(&source, "a%d: &a%d [*a%d, *a%d, *a%d, *a%d]\n", level, level, level-1, level-1, level-1, level-1)
	}
	source.WriteString("value: *a20\n")
	if _, err := DecodeObject([]byte(source.String()), FormatYAML); err == nil || !strings.Contains(err.Error(), "expanded YAML agent object exceeds") {
		t.Fatalf("small noncyclic alias DAG bypassed expanded-value budget: %v", err)
	}
	if _, err := DecodeObject([]byte("first: &word \"retained\"\nsecond: *word\n"), FormatYAML); err != nil {
		t.Fatalf("ordinary alias refused: %v", err)
	}
}

func TestCodecFutureReadOnly(t *testing.T) {
	for _, format := range []Format{FormatTOML, FormatYAML, FormatJSON} {
		t.Run(string(format), func(t *testing.T) {
			object := map[string]any{"schema": SchemaName, "version": json.Number(fmt.Sprint(CurrentVersion + 1)), "name": "Future fixture", "slug": "future-fixture", "future_field": map[string]any{"required": "retain original bytes"}}
			source, err := EncodeObject(object, format)
			if err != nil {
				t.Fatal(err)
			}
			original := bytes.Clone(source)
			d, err := Decode(source, format)
			if err != nil {
				t.Fatalf("readonly future decode: %v", err)
			}
			if d.Version != CurrentVersion+1 || d.Name != "Future fixture" {
				t.Fatalf("future inspection changed modeled fields: %#v", d)
			}
			if !bytes.Equal(source, original) {
				t.Fatal("readonly decoder modified original source bytes")
			}
			for _, target := range []Format{FormatTOML, FormatYAML, FormatJSON} {
				if _, err := Encode(d, target); !errors.Is(err, ErrNewerSchema) {
					t.Fatalf("%s serialize lost unknown future fields instead of refusing: %v", target, err)
				}
			}
			retained, err := DecodeObject(source, format)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(retained["future_field"], object["future_field"]) {
				t.Fatal("original future field was lost")
			}
		})
	}
}
