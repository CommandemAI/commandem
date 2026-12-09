package agents

import (
	"testing"
	"time"
)

// Mission m-7d8da19f task 3: claude's system/init lists mcp_servers
// ([{name, status, source}]; status connected, failed, needs-auth, pending or
// disabled), tools, skills and plugins ([{name, path, source}]).

const initWithFailedMCP = `{"type":"system","subtype":"init","session_id":"sess-init-1","model":"claude-x","slash_commands":["/help"],` +
	`"tools":["Bash","Read","mcp__good__ping"],"skills":["review","deploy"],"plugins":[{"name":"p1","path":"/x","source":"p1@mkt"}],` +
	`"mcp_servers":[{"name":"good","status":"connected"},{"name":"broken","status":"failed"},{"name":"login","status":"needs-auth"}]}`

func TestInitReportsFailedMCPServersOnly(t *testing.T) {
	evs := mapClaudeEvent([]byte(initWithFailedMCP), time.Unix(0, 0))
	if len(evs) != 2 || evs[0].Event != "session" || evs[0].Session != "sess-init-1" {
		t.Fatalf("want the session event then one note, got %+v", evs)
	}
	if evs[1].Event != "message" || evs[1].Role != "system" ||
		evs[1].Text != "MCP server broken failed to connect; its tools are unavailable" {
		t.Fatalf("note = %+v", evs[1])
	}
}

func TestInitWithHealthyServersAddsNoNote(t *testing.T) {
	evs := mapClaudeEvent([]byte(`{"type":"system","subtype":"init","session_id":"s2","mcp_servers":[{"name":"a","status":"connected"}]}`), time.Unix(0, 0))
	if len(evs) != 1 || evs[0].Event != "session" {
		t.Fatalf("events = %+v", evs)
	}
}

func TestInitRetainsSessionInfo(t *testing.T) {
	mapClaudeEvent([]byte(initWithFailedMCP), time.Unix(0, 0))
	info, ok := ClaudeSessionInit("sess-init-1")
	if !ok {
		t.Fatal("init info not retained")
	}
	if len(info.Tools) != 3 || len(info.Skills) != 2 || len(info.Plugins) != 1 || info.Plugins[0].Name != "p1" {
		t.Fatalf("lists = %+v", info)
	}
	if len(info.MCPServers) != 3 || info.MCPServers[1].Name != "broken" || info.MCPServers[1].Status != "failed" {
		t.Fatalf("mcp = %+v", info.MCPServers)
	}
	if _, ok := ClaudeSessionInit("nope"); ok {
		t.Fatal("unknown session must report not found")
	}
}

func TestInitInfoStoreIsBounded(t *testing.T) {
	for i := 0; i < 200; i++ {
		rememberClaudeInit("bounded-"+string(rune('a'+i%26))+string(rune('a'+i/26)), ClaudeInitInfo{Tools: []string{"x"}})
	}
	claudeInitStore.Lock()
	n := len(claudeInitStore.byID)
	claudeInitStore.Unlock()
	if n > claudeInitStoreMax {
		t.Fatalf("store grew to %d, cap %d", n, claudeInitStoreMax)
	}
}
