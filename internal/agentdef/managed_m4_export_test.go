package agentdef

// PRIVATE baseline target: internal/agentdef/managed_m4_export_test.go.
// Uses existing public APIs: old source must fail by refusal, not compilation.

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"
)

func TestManagedM4StdioMCPOmissionPreservesImportedObject(t *testing.T) {
	for _, format := range []Format{FormatJSON, FormatYAML} {
		t.Run(string(format), func(t *testing.T) {
			wire := []byte(`{"name":"M4 export fixture","model":"claude-opus-5-5","mcp_servers":[{"type":"url","name":"hosted","url":"https://hosted.invalid/mcp","future":{"keep":true}},{"type":"future_transport","name":"commandem","future":[null,{"keep":"opaque"}]}],"future_root":{"keep":null}}`)
			def, err := ImportManaged(wire, FormatJSON)
			if err != nil {
				t.Fatal(err)
			}
			def.MCPServers = append(def.MCPServers, MCPServer{Name: "local-commandem", Commandem: true, Tools: []string{"status"}, Projects: []string{"@self"}})
			before := managedM4DefinitionBytes(t, def)
			if err := Validate(def); err != nil {
				t.Fatalf("omission treatment was not admitted: %v", err)
			}
			out, err := ExportManaged(def, format)
			if err != nil {
				t.Fatalf("D4 requires unhosted commandem MCP omission, not export refusal: %v", err)
			}
			got, err := DecodeObject(out, format)
			if err != nil {
				t.Fatal(err)
			}
			want, err := DecodeObject(wire, FormatJSON)
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("omission changed hosted/opaque original data or inserted a remote endpoint: err=%v got=%#v want=%#v", err, got, want)
			}
			if !bytes.Equal(before, managedM4DefinitionBytes(t, def)) {
				t.Fatal("export mutated source definition or retained Managed.Raw")
			}
		})
	}
}

func TestManagedM4OriginationOmitsOnlyUnhostedCommandem(t *testing.T) {
	for _, commandemURL := range []string{"", "https://provided.invalid/mcp"} {
		t.Run(commandemURL, func(t *testing.T) {
			def := managedM4ExportBase()
			def.MCPServers = []MCPServer{{Name: "hosted", Type: "url", URL: "https://hosted.invalid/mcp"}, {Name: "local-commandem", Commandem: true, URL: commandemURL, Tools: nil}}
			before := managedM4DefinitionBytes(t, def)
			object, err := OriginateManaged(def)
			if err != nil {
				t.Fatalf("D4 origination refused instead of omitting only unhosted stdio: %v", err)
			}
			entries, ok := object["mcp_servers"].([]any)
			want := []any{map[string]any{"type": "url", "name": "hosted", "url": "https://hosted.invalid/mcp"}}
			if commandemURL != "" {
				want = append(want, map[string]any{"type": "url", "name": "local-commandem", "url": commandemURL})
			}
			if !ok || !reflect.DeepEqual(entries, want) {
				t.Fatalf("only unhosted commandem may be omitted; explicit hosted URL must remain: got=%#v want=%#v", entries, want)
			}
			if !bytes.Equal(before, managedM4DefinitionBytes(t, def)) {
				t.Fatal("origination changed source definition")
			}
		})
	}
}

func TestManagedM4HostedMCPHealthyOpposite(t *testing.T) {
	def := managedM4ExportBase()
	// A server's name alone never makes it Commandem stdio.
	def.MCPServers = []MCPServer{{Name: "commandem", Type: "url", URL: "https://explicit.invalid/mcp"}}
	object, err := OriginateManaged(def)
	if err != nil {
		t.Fatal(err)
	}
	want := []any{map[string]any{"type": "url", "name": "commandem", "url": "https://explicit.invalid/mcp"}}
	if !reflect.DeepEqual(object["mcp_servers"], want) {
		t.Fatal("hosted server was silently dropped by name")
	}
	wire := []byte(`{"name":"Hosted","mcp_servers":[{"type":"url","name":"hosted","url":"https://hosted.invalid/mcp","future":{"keep":true}},{"type":"future_transport","future":[]}],"future_root":null}`)
	imported, err := ImportManaged(wire, FormatJSON)
	if err != nil {
		t.Fatal(err)
	}
	out, err := ExportManaged(imported, FormatJSON)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := DecodeObject(out, FormatJSON)
	wantObject, _ := DecodeObject(wire, FormatJSON)
	if !reflect.DeepEqual(got, wantObject) {
		t.Fatal("healthy hosted/unknown imported object changed")
	}
}

func TestManagedM4ArbitraryUnsupportedMCPStillRefused(t *testing.T) {
	cases := []struct {
		name   string
		server MCPServer
	}{
		{"unhosted non-commandem", MCPServer{Name: "arbitrary"}},
		{"unsupported transport", MCPServer{Name: "arbitrary", Type: "future", URL: "https://unsupported.invalid/mcp"}},
		{"commandem unsupported transport", MCPServer{Name: "local-commandem", Commandem: true, Type: "future"}},
		{"unmapped hosted tool selection", MCPServer{Name: "arbitrary", URL: "https://hosted.invalid/mcp", Tools: []string{"unknown-tool"}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			def := managedM4ExportBase()
			def.MCPServers = []MCPServer{tc.server}
			before := managedM4DefinitionBytes(t, def)
			if object, err := OriginateManaged(def); err == nil || object != nil {
				t.Fatal("unsupported arbitrary MCP must still refuse, not silently disappear")
			}
			imported, err := ImportManaged([]byte(`{"name":"Imported"}`), FormatJSON)
			if err != nil {
				t.Fatal(err)
			}
			imported.MCPServers = []MCPServer{tc.server}
			if out, err := ExportManaged(imported, FormatJSON); err == nil || out != nil {
				t.Fatal("unsupported arbitrary MCP export must still refuse without output")
			}
			if !bytes.Equal(before, managedM4DefinitionBytes(t, def)) {
				t.Fatal("refused origination mutated its source")
			}
		})
	}
}

func managedM4ExportBase() Definition {
	def := New("M4 export fixture")
	def.Model = Model{ID: "claude-opus-5-5"}
	return def
}

func managedM4DefinitionBytes(t *testing.T, def Definition) []byte {
	t.Helper()
	data, err := json.Marshal(def)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
