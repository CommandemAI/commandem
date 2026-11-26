package teambrief

import (
	"encoding/json"
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/roles"
)

func sorted(in []string) []string {
	out := append([]string(nil), in...)
	sort.Strings(out)
	return out
}

func readJSON(t *testing.T, path string) map[string]json.RawMessage {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

// The Swift mirror is asserted by WireVocabTests.testTeamBriefVocab.
func TestVocabMatchesContract(t *testing.T) {
	raw := readJSON(t, "../../contract/vocab.json")
	for key, want := range Vocabularies() {
		var got []string
		b, ok := raw[key]
		if !ok {
			t.Fatalf("contract/vocab.json lacks %s", key)
		}
		if err := json.Unmarshal(b, &got); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(sorted(got), sorted(want)) {
			t.Fatalf("%s: vocab.json %v, Go %v", key, got, want)
		}
	}
	var tiers []string
	for _, r := range roles.All() {
		tiers = append(tiers, string(r))
	}
	if !reflect.DeepEqual(sorted(tiers), sorted(Tiers)) {
		t.Fatalf("tiers drifted from roles.All: %v vs %v", tiers, Tiers)
	}
}

// The schema file is hand-written (the type lives outside internal/contract's
// generator); this keeps it from drifting from the struct and the vocabulary.
func TestSchemaMatchesStructAndVocab(t *testing.T) {
	schema := readJSON(t, "../../contract/schema/team_brief.v1.json")
	var props map[string]json.RawMessage
	_ = json.Unmarshal(schema["properties"], &props)
	var want []string
	rt := reflect.TypeOf(Brief{})
	for i := 0; i < rt.NumField(); i++ {
		want = append(want, tagName(rt.Field(i)))
	}
	var got []string
	for k := range props {
		got = append(got, k)
	}
	if !reflect.DeepEqual(sorted(got), sorted(want)) {
		t.Fatalf("schema properties %v, struct %v", sorted(got), sorted(want))
	}
	var req []string
	_ = json.Unmarshal(schema["required"], &req)
	if !reflect.DeepEqual(sorted(req), sorted([]string{"schema_version", "id", "objective", "gates", "comms"})) {
		t.Fatalf("required %v", req)
	}
	// Every nested object's property names match its struct.
	defs := map[string]json.RawMessage{}
	_ = json.Unmarshal(schema["$defs"], &defs)
	for name, typ := range map[string]reflect.Type{
		"author": reflect.TypeOf(Author{}), "identity": reflect.TypeOf(Identity{}), "lead": reflect.TypeOf(Lead{}),
		"details": reflect.TypeOf(Details{}), "ref": reflect.TypeOf(Ref{}), "scope": reflect.TypeOf(Scope{}),
		"teammate": reflect.TypeOf(Teammate{}), "gate": reflect.TypeOf(Gate{}), "comms": reflect.TypeOf(Comms{}),
	} {
		var d struct {
			Properties map[string]json.RawMessage `json:"properties"`
		}
		if err := json.Unmarshal(defs[name], &d); err != nil {
			t.Fatalf("$defs.%s: %v", name, err)
		}
		var w, g []string
		for i := 0; i < typ.NumField(); i++ {
			w = append(w, tagName(typ.Field(i)))
		}
		for k := range d.Properties {
			g = append(g, k)
		}
		if !reflect.DeepEqual(sorted(g), sorted(w)) {
			t.Fatalf("$defs.%s: schema %v, struct %v", name, sorted(g), sorted(w))
		}
	}
	// Enum lists in the schema equal the vocab lists.
	enums := map[string][]string{}
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			if k, ok := x["x-vocab"].(string); ok {
				var e []string
				for _, i := range x["enum"].([]any) {
					e = append(e, i.(string))
				}
				enums[k] = e
			}
			for _, c := range x {
				walk(c)
			}
		case []any:
			for _, c := range x {
				walk(c)
			}
		}
	}
	whole := map[string]any{}
	b, _ := os.ReadFile("../../contract/schema/team_brief.v1.json")
	_ = json.Unmarshal(b, &whole)
	walk(whole)
	for key, vals := range Vocabularies() {
		if key == "team_brief_tiers" {
			continue
		}
		e, ok := enums[key]
		if !ok || !reflect.DeepEqual(sorted(e), sorted(vals)) {
			t.Fatalf("schema enum for %s: %v, want %v", key, e, vals)
		}
	}
}

func TestSampleMarshalsGatesAsArray(t *testing.T) {
	b := sample()
	b.Gates = nil
	out, _ := json.Marshal(b)
	var m map[string]json.RawMessage
	_ = json.Unmarshal(out, &m)
	if string(m["gates"]) != "[]" {
		t.Fatalf("gates = %s", m["gates"])
	}
}

func tagName(f reflect.StructField) string {
	n, _, _ := strings.Cut(f.Tag.Get("json"), ",")
	return n
}
