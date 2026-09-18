package agents

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestReceiptRecordsMCPToolNames(t *testing.T) {
	for _, tc := range []struct {
		name    string
		content string
		want    []string
	}{
		{"mixed", `{"type":"tool_use","name":"mcp__figma__get_file"},{"type":"tool_use","name":"Bash"}`, []string{"figma"}},
		{"sorted unique servers", `{"type":"tool_use","name":"mcp__zeta__read"},{"type":"tool_use","name":"mcp__figma__get_file"},{"type":"tool_use","name":"mcp__figma__edit_file"}`, []string{"figma", "zeta"}},
		{"no second separator", `{"type":"tool_use","name":"mcp__local"}`, []string{"local"}},
		{"prefix only", `{"type":"tool_use","name":"Bash"},{"type":"tool_use","name":"other_mcp__figma__read"}`, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Session arrives after the tool event: observations must survive
			// until the caller knows the session ID, including on an error.
			stream := `{"type":"assistant","message":{"role":"assistant","content":[` + tc.content + `]}}
{"type":"system","subtype":"init","session_id":"receipt-mcp-test"}
{"type":"result","is_error":true,"result":"stopped","session_id":"receipt-mcp-test"}
`
			_, session, errMsg, _, servers, err := parseAgentRun(strings.NewReader(stream), "fixture", nil)
			if err != nil || errMsg == "" || session != "receipt-mcp-test" {
				t.Fatalf("parse: session=%q errMsg=%q err=%v", session, errMsg, err)
			}
			if !reflect.DeepEqual(servers, tc.want) {
				t.Fatalf("servers = %v, want %v", servers, tc.want)
			}
			RecordMCPTools(session, servers)
			RecordMCPTools(session, servers) // resumed turns deduplicate
			r := Receipt{SessionID: session, MCPTools: MCPToolsForSession(session)}
			if !reflect.DeepEqual(r.MCPTools, tc.want) {
				t.Fatalf("receipt servers = %v, want %v", r.MCPTools, tc.want)
			}
			if got := MCPToolsForSession(session); len(got) != 0 {
				t.Fatalf("consumed session retained %v", got)
			}
			wire, err := json.Marshal(r)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(wire), `"mcp_tools":`) != (len(tc.want) > 0) {
				t.Fatalf("mcp_tools presence wrong: %s", wire)
			}
			var decoded Receipt
			if err := json.Unmarshal(wire, &decoded); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(decoded.MCPTools, tc.want) {
				t.Fatalf("round trip = %v, want %v", decoded.MCPTools, tc.want)
			}
		})
	}

	t.Run("merge turns and isolate sessions", func(t *testing.T) {
		RecordMCPTools("mcp-session-a", []string{"zeta"})
		RecordMCPTools("mcp-session-b", []string{"other"})
		RecordMCPTools("mcp-session-a", []string{"figma", "zeta"})
		RecordMCPTools("mcp-session-a", nil) // an ordinary turn cannot erase evidence
		RecordMCPTools("", []string{"unkeyed"})
		for session, want := range map[string][]string{
			"mcp-session-a": {"figma", "zeta"},
			"mcp-session-b": {"other"},
			"":              nil,
		} {
			if got := MCPToolsForSession(session); !reflect.DeepEqual(got, want) {
				t.Errorf("session %q: %v, want %v", session, got, want)
			}
		}
	})
}
