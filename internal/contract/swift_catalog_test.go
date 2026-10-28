package contract

import (
	"bytes"
	"reflect"
	"strings"
	"testing"
)

type SwiftRequiredStrings struct {
	Value []string `json:"value"`
}
type SwiftOptionalStrings struct {
	Value []string `json:"value,omitempty"`
}
type SwiftNestedStrings struct {
	Value [][]string `json:"value"`
}
type SwiftIntegerSlice struct {
	Value []int `json:"value"`
}
type SwiftBooleanSlice struct {
	Value []bool `json:"value"`
}
type SwiftNamedString string
type SwiftNamedStringSlice struct {
	Value []SwiftNamedString `json:"value"`
}
type SwiftStringList []string
type SwiftNamedSlice struct {
	Value SwiftStringList `json:"value"`
}
type SwiftStaticField struct {
	Value string `json:"static"`
}

// Catalog selection, scalar arrays and field-keyword escaping are separate
// controls so an unsupported selector cannot mask a graph-level failure.
func TestSwiftAgentCatalogSelectedGraph(t *testing.T) {
	catalog, err := GenerateSwiftFiles([]string{"agent_catalog"})
	if err != nil {
		t.Fatalf("AGENT_CATALOG_SWIFT_SELECTION_REQUIRED: %v", err)
	}
	if len(catalog) != 1 {
		t.Fatalf("catalog output count: %d", len(catalog))
	}
	data, ok := catalog["AgentCatalog.g.swift"]
	if !ok {
		t.Fatal("missing AgentCatalog.g.swift")
	}
	for _, want := range []string{
		"public struct AgentCatalogResponse: Decodable, Equatable",
		"public struct AgentCatalogEntry: Decodable, Equatable",
		"public struct AgentCatalogModels: Decodable, Equatable",
		"public struct AgentCatalogModel: Decodable, Equatable",
		"public let schemaVersion: Int64",
		"public let catalog: [AgentCatalogEntry]?",
		"public let `static`: [AgentCatalogModel]?",
		"public let discoverCmd: [String]?",
		"public let effortLevels: [String]?",
		"case schemaVersion = \"schema_version\"",
		"case `static` = \"static\"",
		"case discoverCmd = \"discover_cmd\"",
		"case effortLevels = \"effort_levels\"",
		"catalog = try values.decode([AgentCatalogEntry]?.self, forKey: .catalog)",
		"`static` = try values.decode([AgentCatalogModel]?.self, forKey: .`static`)",
		"discoverCmd = try values.decode([String]?.self, forKey: .discoverCmd)",
		"effortLevels = try values.decode([String]?.self, forKey: .effortLevels)",
	} {
		if !bytes.Contains(data, []byte(want)) {
			t.Errorf("catalog output missing %q", want)
		}
	}
	if bytes.Contains(data, []byte("decodeIfPresent")) || bytes.Contains(data, []byte("Identifiable")) {
		t.Fatal("catalog loosened required-key decoding or invented identity")
	}
	newsIDs := []string{"project_news", "project_news_unavailable"}
	news, err := GenerateSwiftFiles(newsIDs)
	if err != nil {
		t.Fatal(err)
	}
	all, err := GenerateSwiftFiles([]string{"project_news", "agent_catalog", "project_news_unavailable"})
	if err != nil || len(all) != 3 {
		t.Fatalf("combined selection: count=%d error=%v", len(all), err)
	}
	reversed, err := GenerateSwiftFiles([]string{"project_news_unavailable", "agent_catalog", "project_news"})
	if err != nil || !reflect.DeepEqual(all, reversed) {
		t.Fatalf("combined selection not deterministic: %v", err)
	}
	for name, expected := range news {
		if !bytes.Equal(all[name], expected) {
			t.Errorf("catalog selection changed existing news output %s", name)
		}
	}
	if !bytes.Equal(all["AgentCatalog.g.swift"], data) {
		t.Fatal("combined catalog differs from single selection")
	}
}

func TestSwiftRequiredStringArrayGraph(t *testing.T) {
	out, err := generateSwiftSpecs([]PayloadSpec{{ID: "required_strings", Type: reflect.TypeOf(SwiftRequiredStrings{})}})
	if err != nil {
		t.Fatalf("REQUIRED_STRING_ARRAY_SWIFT_GENERATION_REQUIRED: %v", err)
	}
	if len(out) != 1 {
		t.Fatalf("unexpected output count: %d", len(out))
	}
	got := string(out["RequiredStrings.g.swift"])
	for _, want := range []string{
		"public let value: [String]?",
		"value = try values.decode([String]?.self, forKey: .value)",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("required string-array output missing %q", want)
		}
	}
	if strings.Contains(got, "decodeIfPresent") || strings.Contains(got, "values.contains") {
		t.Fatal("required nullable array was emitted as an optional key")
	}
}

func TestSwiftEscapedKeywordFields(t *testing.T) {
	for _, tc := range []struct {
		name  string
		value any
		wire  string
	}{
		{"static", SwiftStaticField{}, "static"},
		{"class", SwiftKeyword{}, "class"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, err := generateSwiftSpecs([]PayloadSpec{{ID: "keyword", Type: reflect.TypeOf(tc.value)}})
			if err != nil {
				t.Fatalf("ESCAPED_SWIFT_FIELD_REQUIRED: %v", err)
			}
			if len(out) != 1 {
				t.Fatalf("unexpected output count: %d", len(out))
			}
			got := string(out["Keyword.g.swift"])
			identifier := "`" + tc.wire + "`"
			for _, want := range []string{
				"public let " + identifier + ": String",
				"case " + identifier + " = \"" + tc.wire + "\"",
				identifier + " = try values.decode(String.self, forKey: ." + identifier + ")",
			} {
				if !strings.Contains(got, want) {
					t.Errorf("escaped field output missing %q", want)
				}
			}
		})
	}
}

func TestSwiftStringArrayExtensionKeepsUnsupportedGraphsAtomic(t *testing.T) {
	healthy := PayloadSpec{ID: "healthy", Type: reflect.TypeOf(SwiftGood{})}
	for _, value := range []any{
		SwiftOptionalStrings{}, SwiftNestedStrings{}, SwiftIntegerSlice{},
		SwiftBooleanSlice{}, SwiftNamedStringSlice{}, SwiftNamedSlice{},
		SwiftMap{}, SwiftNestedSlice{}, SwiftRecursive{}, SwiftCollision{},
	} {
		typ := reflect.TypeOf(value)
		t.Run(typ.Name(), func(t *testing.T) {
			out, err := generateSwiftSpecs([]PayloadSpec{healthy, {ID: "unsupported", Type: typ}})
			if err == nil || out != nil {
				t.Fatalf("unsupported graph accepted or returned partial output: %v %v", out, err)
			}
		})
	}
}

func TestSwiftAgentCatalogSelectionKeepsRefusalAtomic(t *testing.T) {
	for _, ids := range [][]string{
		{"agent_catalog", "agent_catalog"},
		{"agent_catalog", "status"},
		{"agent_catalog", "unknown"},
		{"agent_catalog", ""},
	} {
		t.Run(strings.Join(ids, "+"), func(t *testing.T) {
			out, err := GenerateSwiftFiles(ids)
			if err == nil || out != nil {
				t.Fatalf("selection must refuse before any output: %v %v", out, err)
			}
		})
	}
}
