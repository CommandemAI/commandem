package agentdef

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

// schemaPath is the checked-in artifact TestAgentSchemaInSync guards.
// internal/agentdef's package directory is the test binary's working
// directory, so ../../schema is the repo-root schema/ directory.
const schemaPath = "../../schema/commandem.agent.v1.json"

// TestAgentSchemaInSync is F3's drift gate: the committed JSON Schema must
// be byte-identical to what GenerateSchema() produces from the CURRENT Go
// types. A field added to (or removed from, or retyped in) the Definition
// graph without regenerating the schema fails this test -- proven by
// temporarily adding a field to agentdef.go locally, observing this test
// fail, then reverting (recorded in the F2/F3 commit body; not left in the
// tree, since a real drift is never checked in on purpose).
func TestAgentSchemaInSync(t *testing.T) {
	generated, err := GenerateSchema()
	if err != nil {
		t.Fatal(err)
	}
	committed, err := os.ReadFile(schemaPath)
	if err != nil {
		t.Fatalf("read %s: %v (run `go generate ./internal/agentdef/...`)", schemaPath, err)
	}
	if !bytes.Equal(generated, committed) {
		t.Fatalf("%s is stale against the current Definition type graph; run `go generate ./internal/agentdef/...` (or `go run ./internal/agentdef/gen -out schema/commandem.agent.v1.json` from the repo root) and commit the result", schemaPath)
	}
}

// TestFixturesValidateAgainstSchema is F3's "fixtures validate against it"
// acceptance bar. It builds a definition that exercises most of the schema
// (nested model/routing/tools/permissions/mcp_servers/multiagent/properties/
// metadata/provenance), encodes it through the real Encode (codec.go,
// unchanged), decodes the JSON back into a generic instance, and checks it
// against the generated schema with the minimal validator below. A second,
// deliberately broken instance proves the validator can actually say no
// (the "validate discrimination, not plumbing" standing directive): a
// schema check that only ever passes would prove nothing.
func TestFixturesValidateAgainstSchema(t *testing.T) {
	schemaBytes, err := GenerateSchema()
	if err != nil {
		t.Fatal(err)
	}
	var schema map[string]any
	if err := json.Unmarshal(schemaBytes, &schema); err != nil {
		t.Fatal(err)
	}

	fixtures := []struct {
		name string
		def  Definition
	}{
		{"rich", richFixtureDefinition()},
		{"existing codec F1 fixture", codecFixture()}, // internal/agentdef/codec_test.go, already landed
	}
	var good any
	for _, fixture := range fixtures {
		data, err := Encode(fixture.def, FormatJSON)
		if err != nil {
			t.Fatal(err)
		}
		var instance any
		if err := json.Unmarshal(data, &instance); err != nil {
			t.Fatal(err)
		}
		if err := validateJSONSchema(instance, schema); err != nil {
			t.Fatalf("%s: a real, Validate()-accepted definition failed the generated schema: %v", fixture.name, err)
		}
		good = instance // the richest (last) fixture feeds the negative controls below
	}

	// Control: a known-bad instance (missing "name", the one wrong-value
	// case a schema is explicitly meant to catch) MUST fail. A validator
	// that accepts everything passed the positive case for free.
	bad := map[string]any{}
	for k, v := range good.(map[string]any) {
		bad[k] = v
	}
	delete(bad, "name")
	if err := validateJSONSchema(bad, schema); err == nil {
		t.Fatal("instance missing the required \"name\" field passed schema validation")
	}

	// A second control: a wrong TYPE for a known scalar field.
	wrongType := map[string]any{}
	for k, v := range good.(map[string]any) {
		wrongType[k] = v
	}
	wrongType["version"] = "one"
	if err := validateJSONSchema(wrongType, schema); err == nil {
		t.Fatal("instance with version as a string passed schema validation")
	}

	// A third control: an out-of-enum value for routing.engine.
	wrongEnum := map[string]any{}
	for k, v := range good.(map[string]any) {
		wrongEnum[k] = v
	}
	wrongEnum["routing"] = map[string]any{"engine": "gpt5"}
	if err := validateJSONSchema(wrongEnum, schema); err == nil {
		t.Fatal("instance with an unknown routing.engine passed schema validation")
	}
}

func richFixtureDefinition() Definition {
	def := New("Schema Fixture")
	def.Description = "Exercises most of the schema for F3's validator test."
	def.System = "You validate schemas."
	def.Model = Model{ID: "claude-opus-5-5", Effort: "low"}
	def.Routing = Routing{Role: "review", Engine: EngineClaude, Account: "console"}
	def.Tools = Tools{Allow: []string{"read", "grep"}}
	def.Permissions = Permissions{Mode: PermissionAsk, Policy: "fleet", AllowWeb: true}
	def.MCPServers = []MCPServer{{Name: "commandem", Commandem: true, Tools: []string{"status"}, Projects: []string{"@self"}}}
	def.Skills = []string{"causal-debugging"}
	def.Multiagent = &Multiagent{
		Workflows: &AgentGroup{Enabled: false},
		Subagents: &AgentGroup{Enabled: true, Inline: true},
		Advisor:   &Advisor{Enabled: true, Role: "super"},
	}
	def.Properties = Properties{
		Outcome:  &Outcome{Goal: "ship it"},
		Schedule: &Schedule{Cron: "", Mode: "stage"},
		Artifact: &Artifact{Kind: ArtifactMarkdown, Path: "out/result.md"},
	}
	def.Metadata = map[string]any{"template": "fixture"}
	def.Provenance = Provenance{ImportedFrom: "console-yaml", Managed: &ManagedRef{AgentID: "", Version: 0}}
	return def
}

// --- minimal JSON Schema validator ------------------------------------
//
// F3's acceptance bar is explicit that a full validator is not required:
// "a minimal stdlib validator for the subset of JSON Schema you emit is
// fine -- do not add a dep". GenerateSchema only ever emits "type",
// "properties", "required", "items", "enum" and "maxLength" (no $ref, no
// oneOf/anyOf, no additionalProperties), since none of Definition's fields
// are recursive and the project's own "unknown keys survive" philosophy
// means additionalProperties is deliberately left unset everywhere. This
// validator implements exactly that subset; it is test-only by design --
// it is not meant to validate an arbitrary third-party schema.

func validateJSONSchema(instance any, schema map[string]any) error {
	return validateSchemaNode(instance, schema, "$")
}

func validateSchemaNode(instance any, schema map[string]any, path string) error {
	if want, ok := schema["type"].(string); ok {
		if err := checkSchemaType(instance, want, path); err != nil {
			return err
		}
	}
	if enumRaw, ok := schema["enum"].([]any); ok {
		matched := false
		for _, allowed := range enumRaw {
			if allowed == instance {
				matched = true
				break
			}
		}
		if !matched {
			return fmt.Errorf("%s: %v is not one of %v", path, instance, enumRaw)
		}
	}
	if limitRaw, ok := schema["maxLength"]; ok {
		if s, isStr := instance.(string); isStr {
			limit := toInt(limitRaw)
			if utf8.RuneCountInString(s) > limit {
				return fmt.Errorf("%s: exceeds maxLength %d", path, limit)
			}
		}
	}
	switch v := instance.(type) {
	case map[string]any:
		props, _ := schema["properties"].(map[string]any)
		for _, required := range asStringSlice(schema["required"]) {
			if _, present := v[required]; !present {
				return fmt.Errorf("%s: missing required field %q", path, required)
			}
		}
		for key, value := range v {
			subRaw, ok := props[key]
			if !ok {
				continue // additionalProperties unset: unknown keys are allowed
			}
			sub, ok := subRaw.(map[string]any)
			if !ok {
				continue
			}
			if err := validateSchemaNode(value, sub, path+"."+key); err != nil {
				return err
			}
		}
	case []any:
		itemsRaw, ok := schema["items"]
		if !ok {
			return nil
		}
		items, ok := itemsRaw.(map[string]any)
		if !ok {
			return nil
		}
		for i, el := range v {
			if err := validateSchemaNode(el, items, fmt.Sprintf("%s[%d]", path, i)); err != nil {
				return err
			}
		}
	}
	return nil
}

func checkSchemaType(instance any, want, path string) error {
	switch want {
	case "object":
		if _, ok := instance.(map[string]any); !ok {
			return fmt.Errorf("%s: want object, got %T", path, instance)
		}
	case "array":
		if _, ok := instance.([]any); !ok {
			return fmt.Errorf("%s: want array, got %T", path, instance)
		}
	case "string":
		if _, ok := instance.(string); !ok {
			return fmt.Errorf("%s: want string, got %T", path, instance)
		}
	case "boolean":
		if _, ok := instance.(bool); !ok {
			return fmt.Errorf("%s: want boolean, got %T", path, instance)
		}
	case "integer":
		switch n := instance.(type) {
		case float64:
			if n != math.Trunc(n) {
				return fmt.Errorf("%s: want integer, got non-integral %v", path, n)
			}
		case json.Number:
			if _, err := n.Int64(); err != nil {
				return fmt.Errorf("%s: want integer, got %v", path, n)
			}
		default:
			return fmt.Errorf("%s: want integer, got %T", path, instance)
		}
	}
	return nil
}

func asStringSlice(v any) []string {
	arr, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(arr))
	for _, el := range arr {
		if s, ok := el.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func toInt(v any) int {
	switch n := v.(type) {
	case float64:
		return int(n)
	case int:
		return n
	case json.Number:
		i, _ := n.Int64()
		return int(i)
	default:
		return 0
	}
}

// --- schema reference emission -----------------------------------------

func TestEncodeWithSchemaRefJSON(t *testing.T) {
	def := New("Ref Fixture")
	data, err := EncodeWithSchemaRef(def, FormatJSON)
	if err != nil {
		t.Fatal(err)
	}
	var obj map[string]any
	if err := json.Unmarshal(data, &obj); err != nil {
		t.Fatalf("schema-annotated JSON did not parse: %v\n%s", err, data)
	}
	if obj["$schema"] != SchemaURL {
		t.Fatalf("missing/wrong $schema: %v", obj["$schema"])
	}
	// Decode (codec.go, unchanged) must still parse the SAME definition,
	// ignoring the added key the same way it tolerates any unknown field.
	got, err := Decode(data, FormatJSON)
	if err != nil {
		t.Fatalf("Decode rejected a schema-annotated document: %v", err)
	}
	if got.Name != def.Name || got.Slug != def.Slug {
		t.Fatalf("schema annotation changed decoded data: %+v", got)
	}
}

func TestEncodeWithSchemaRefYAML(t *testing.T) {
	def := New("Ref Fixture")
	data, err := EncodeWithSchemaRef(def, FormatYAML)
	if err != nil {
		t.Fatal(err)
	}
	first := strings.SplitN(string(data), "\n", 2)[0]
	want := "# yaml-language-server: $schema=" + SchemaURL
	if first != want {
		t.Fatalf("first line = %q, want %q", first, want)
	}
	got, err := Decode(data, FormatYAML)
	if err != nil {
		t.Fatalf("Decode rejected a schema-annotated document: %v", err)
	}
	if got.Name != def.Name || got.Slug != def.Slug {
		t.Fatalf("schema annotation changed decoded data: %+v", got)
	}
}

func TestEncodeWithSchemaRefTOML(t *testing.T) {
	def := New("Ref Fixture")
	data, err := EncodeWithSchemaRef(def, FormatTOML)
	if err != nil {
		t.Fatal(err)
	}
	first := strings.SplitN(string(data), "\n", 2)[0]
	want := "#:schema " + SchemaURL
	if first != want {
		t.Fatalf("first line = %q, want %q", first, want)
	}
	got, err := Decode(data, FormatTOML)
	if err != nil {
		t.Fatalf("Decode rejected a schema-annotated document: %v", err)
	}
	if got.Name != def.Name || got.Slug != def.Slug {
		t.Fatalf("schema annotation changed decoded data: %+v", got)
	}
}

// Sanity check on the generated file's location, so a future repo-layout
// move fails loudly here instead of as a silent "file not found" above.
func TestSchemaPathResolvesUnderRepoRoot(t *testing.T) {
	abs, err := filepath.Abs(schemaPath)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(abs) != "commandem.agent.v1.json" || filepath.Base(filepath.Dir(abs)) != "schema" {
		t.Fatalf("unexpected resolved schema path: %s", abs)
	}
}
