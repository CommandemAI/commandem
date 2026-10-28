package contract

import (
	"encoding/json"
	"reflect"
	"sort"
	"strings"
	"testing"
)

func TestAgentCatalogSchemaShape(t *testing.T) {
	var spec PayloadSpec
	for _, candidate := range Payloads() {
		if candidate.ID == "agent_catalog" {
			spec = candidate
		}
	}
	if spec.Type == nil || spec.Type.Name() != "AgentCatalogResponse" {
		t.Fatal("agent_catalog is not registered with the canonical AgentCatalogResponse type")
	}
	raw, err := GenerateSchema(spec)
	if err != nil {
		t.Fatal(err)
	}
	var schema map[string]any
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatal(err)
	}
	properties := func(node map[string]any) map[string]any {
		t.Helper()
		return node["properties"].(map[string]any)
	}
	assertRequired := func(node map[string]any, want string) {
		t.Helper()
		var fields []string
		for _, value := range node["required"].([]any) {
			fields = append(fields, value.(string))
		}
		sort.Strings(fields)
		if strings.Join(fields, ",") != want {
			t.Fatalf("required fields = %v, want %s", fields, want)
		}
	}
	assertRequired(schema, "catalog,schema_version")
	root := properties(schema)
	if root["schema_version"].(map[string]any)["type"] != "integer" {
		t.Fatal("schema_version must be an integer")
	}
	catalog := root["catalog"].(map[string]any)
	entry := catalog["items"].(map[string]any)
	assertRequired(entry, "id,label,models")
	models := properties(entry)["models"].(map[string]any)
	assertRequired(models, "discover_cmd,effort_levels,static")
	modelProperties := properties(models)
	static := modelProperties["static"].(map[string]any)
	assertRequired(static["items"].(map[string]any), "id,label")
	// Keep the existing generator's slice-nullability rule. The CLI projection
	// guarantees [] for emitted empty arrays; arbitrary zero-valued Go structs
	// remain nullable in reflected schemas, as they do for other payloads.
	for _, array := range []map[string]any{catalog, static, modelProperties["discover_cmd"].(map[string]any), modelProperties["effort_levels"].(map[string]any)} {
		if !reflect.DeepEqual(array["type"], []any{"array", "null"}) {
			t.Fatalf("existing slice schema rule changed: %v", array["type"])
		}
	}
	for _, sample := range []string{
		`{"schema_version":1,"catalog":[]}`,
		`{"schema_version":1,"catalog":[{"id":"fixture","label":"Fixture","models":{"static":[],"discover_cmd":[],"effort_levels":[]}}]}`,
		`{"schema_version":1,"catalog":[{"id":"fixture","label":"Fixture","models":{"static":[{"id":"model-fixture","label":"Model fixture"}],"discover_cmd":["fixture-cli","models"],"effort_levels":["default","high"]}}]}`,
	} {
		var instance any
		if err := json.Unmarshal([]byte(sample), &instance); err != nil {
			t.Fatal(err)
		}
		if err := validateJSONSchema(instance, schema); err != nil {
			t.Fatalf("declared catalog shape rejected: %v", err)
		}
	}
	for name, sample := range map[string]string{
		"missing_version":      `{"catalog":[]}`,
		"missing_catalog":      `{"schema_version":1}`,
		"wrong_version_type":   `{"schema_version":"1","catalog":[]}`,
		"wrong_catalog_type":   `{"schema_version":1,"catalog":{}}`,
		"missing_entry_id":     `{"schema_version":1,"catalog":[{"label":"Fixture","models":{"static":[],"discover_cmd":[],"effort_levels":[]}}]}`,
		"missing_models":       `{"schema_version":1,"catalog":[{"id":"fixture","label":"Fixture"}]}`,
		"missing_discovery":    `{"schema_version":1,"catalog":[{"id":"fixture","label":"Fixture","models":{"static":[],"effort_levels":[]}}]}`,
		"missing_model_label":  `{"schema_version":1,"catalog":[{"id":"fixture","label":"Fixture","models":{"static":[{"id":"fixture"}],"discover_cmd":[],"effort_levels":[]}}]}`,
		"wrong_static_type":    `{"schema_version":1,"catalog":[{"id":"fixture","label":"Fixture","models":{"static":{},"discover_cmd":[],"effort_levels":[]}}]}`,
		"wrong_discovery_item": `{"schema_version":1,"catalog":[{"id":"fixture","label":"Fixture","models":{"static":[],"discover_cmd":[7],"effort_levels":[]}}]}`,
		"wrong_effort_item":    `{"schema_version":1,"catalog":[{"id":"fixture","label":"Fixture","models":{"static":[],"discover_cmd":[],"effort_levels":[true]}}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			var instance any
			if err := json.Unmarshal([]byte(sample), &instance); err != nil {
				t.Fatal(err)
			}
			if err := validateJSONSchema(instance, schema); err == nil {
				t.Fatal("malformed declaration passed schema validation")
			}
		})
	}
}

func TestAgentCatalogWireShape(t *testing.T) {
	if AgentCatalogSchemaVersion != 1 {
		t.Fatal("agent catalog version changed")
	}
	for _, tc := range []struct {
		name  string
		value AgentCatalogResponse
		want  string
	}{
		{"empty", AgentCatalogResponse{SchemaVersion: AgentCatalogSchemaVersion, Catalog: []AgentCatalogEntry{}}, `{"schema_version":1,"catalog":[]}`},
		{"empty_model_hints", AgentCatalogResponse{
			SchemaVersion: AgentCatalogSchemaVersion,
			Catalog: []AgentCatalogEntry{{ID: "fixture", Label: "Fixture", Models: AgentCatalogModels{
				Static: []AgentCatalogModel{}, DiscoverCmd: []string{}, EffortLevels: []string{},
			}}},
		}, `{"schema_version":1,"catalog":[{"id":"fixture","label":"Fixture","models":{"static":[],"discover_cmd":[],"effort_levels":[]}}]}`},
		{"declared_order_and_values", AgentCatalogResponse{
			SchemaVersion: AgentCatalogSchemaVersion,
			Catalog: []AgentCatalogEntry{
				{ID: "z-fixture", Label: "Last first", Models: AgentCatalogModels{
					Static:      []AgentCatalogModel{{ID: "z-model", Label: "Z model"}, {ID: "a-model", Label: "A model"}},
					DiscoverCmd: []string{"fixture-cli", "--models", "value with spaces"}, EffortLevels: []string{"high", "default"},
				}},
				{ID: "a-fixture", Label: "First last", Models: AgentCatalogModels{
					Static: []AgentCatalogModel{}, DiscoverCmd: []string{}, EffortLevels: []string{},
				}},
			},
		}, `{"schema_version":1,"catalog":[{"id":"z-fixture","label":"Last first","models":{"static":[{"id":"z-model","label":"Z model"},{"id":"a-model","label":"A model"}],"discover_cmd":["fixture-cli","--models","value with spaces"],"effort_levels":["high","default"]}},{"id":"a-fixture","label":"First last","models":{"static":[],"discover_cmd":[],"effort_levels":[]}}]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := json.Marshal(tc.value)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tc.want {
				t.Fatalf("wire shape changed: got %s, want %s", got, tc.want)
			}
		})
	}
}

func TestAgentCatalogGeneratedCSharpShape(t *testing.T) {
	files, err := GenerateCSharpFiles()
	if err != nil {
		t.Fatal(err)
	}
	generated, exists := files["AgentCatalog.g.cs"]
	if !exists {
		t.Fatal("agent_catalog is absent from generated C# clients")
	}
	for _, required := range []string{"AgentCatalogResponse", "AgentCatalogEntry", "AgentCatalogModels", "AgentCatalogModel", `JsonPropertyName("schema_version")`, `JsonPropertyName("catalog")`, `JsonPropertyName("discover_cmd")`, `JsonPropertyName("effort_levels")`} {
		if !strings.Contains(string(generated), required) {
			t.Errorf("generated catalog client is missing %q", required)
		}
	}
}
