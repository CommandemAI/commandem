package agentdef

// PRIVATE additional baseline target: internal/agentdef/managed_m4_export_null_test.go.
// A pure local omission must not normalize untouched imported wire shapes.

import (
	"reflect"
	"testing"
)

func TestManagedM4OmissionPreservesNullEmptyUnknownMCP(t *testing.T) {
	for _, wire := range []string{
		`{"name":"Null MCP","mcp_servers":null,"future_root":null}`,
		`{"name":"Empty MCP","mcp_servers":[],"future_root":[]}`,
		`{"name":"Absent MCP","future_root":{"keep":true}}`,
		`{"name":"Opaque MCP","mcp_servers":[{"type":"future_transport","name":"commandem","keep":null}]}`,
	} {
		t.Run(wire, func(t *testing.T) {
			def, err := ImportManaged([]byte(wire), FormatJSON)
			if err != nil {
				t.Fatal(err)
			}
			originalRaw := def.Managed.Raw
			def.MCPServers = append(def.MCPServers, MCPServer{Name: "local-commandem", Commandem: true})
			out, err := ExportManaged(def, FormatJSON)
			if err != nil {
				t.Fatalf("D4 omission should preserve the untouched original shape: %v", err)
			}
			got, err := DecodeObject(out, FormatJSON)
			if err != nil {
				t.Fatal(err)
			}
			want, err := DecodeObject([]byte(wire), FormatJSON)
			if err != nil || !reflect.DeepEqual(got, want) || def.Managed.Raw != originalRaw {
				t.Fatalf("omission normalized an untouched imported field or mutated provenance: err=%v got=%#v want=%#v", err, got, want)
			}
		})
	}
}

func TestManagedM4ExplicitURLTypeWithoutEndpointStillRefused(t *testing.T) {
	def := New("Explicit URL fixture")
	def.Model = Model{ID: "claude-opus-5-5"}
	def.MCPServers = []MCPServer{{Name: "incomplete-hosted", Commandem: true, Type: "url"}}
	if object, err := OriginateManaged(def); err == nil || object != nil {
		t.Fatal("explicit url transport without an endpoint must not be silently omitted as local stdio")
	}
}
