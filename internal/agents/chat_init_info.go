package agents

import (
	"encoding/json"
	"strconv"
	"strings"
	"sync"
)

// Mission m-7d8da19f task 3: what claude's system/init says about the session
// beyond its id, model and slash commands. The shapes are read from the claude
// 2.1.322 emitter: mcp_servers is [{name, status, source?}] with status
// connected, failed, needs-auth, pending or disabled; tools and skills are name
// lists; plugins is [{name, path, source}]. There is no session-info panel yet,
// so the lists are retained in process (not on the wire) for one to read.

// ClaudeInitMCPServer is one MCP server as init reported it.
type ClaudeInitMCPServer struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Source string `json:"source,omitempty"`
}

// ClaudeInitPlugin is one plugin as init reported it.
type ClaudeInitPlugin struct {
	Name   string `json:"name"`
	Path   string `json:"path,omitempty"`
	Source string `json:"source,omitempty"`
}

// ClaudeInitInfo is the retained init detail for one session.
type ClaudeInitInfo struct {
	MCPServers []ClaudeInitMCPServer
	Tools      []string
	Skills     []string
	Plugins    []ClaudeInitPlugin
}

const (
	claudeInitStoreMax    = 32
	claudeInitMaxFailures = 5
)

var claudeInitStore = struct {
	sync.Mutex
	byID  map[string]ClaudeInitInfo
	order []string
}{byID: map[string]ClaudeInitInfo{}}

// ClaudeSessionInit returns the init detail retained for a session id.
func ClaudeSessionInit(session string) (ClaudeInitInfo, bool) {
	claudeInitStore.Lock()
	defer claudeInitStore.Unlock()
	info, ok := claudeInitStore.byID[session]
	return info, ok
}

func rememberClaudeInit(session string, info ClaudeInitInfo) {
	if session == "" {
		return
	}
	claudeInitStore.Lock()
	defer claudeInitStore.Unlock()
	if _, ok := claudeInitStore.byID[session]; !ok {
		claudeInitStore.order = append(claudeInitStore.order, session)
		for len(claudeInitStore.order) > claudeInitStoreMax {
			delete(claudeInitStore.byID, claudeInitStore.order[0])
			claudeInitStore.order = claudeInitStore.order[1:]
		}
	}
	claudeInitStore.byID[session] = info
}

// parseClaudeInit decodes the init detail. Anything malformed yields the zero
// value for that list; init is never refused over it.
func parseClaudeInit(raw []byte) ClaudeInitInfo {
	var w struct {
		MCPServers []ClaudeInitMCPServer `json:"mcp_servers"`
		Tools      []string              `json:"tools"`
		Skills     []string              `json:"skills"`
		Plugins    []ClaudeInitPlugin    `json:"plugins"`
	}
	_ = json.Unmarshal(raw, &w)
	return ClaudeInitInfo{MCPServers: w.MCPServers, Tools: w.Tools, Skills: w.Skills, Plugins: w.Plugins}
}

// mcpFailureNotes is one system line per server that failed to connect, capped
// so a broken config cannot flood the transcript.
func mcpFailureNotes(info ClaudeInitInfo, ts string) []ChatEvent {
	var out []ChatEvent
	failed := 0
	for _, s := range info.MCPServers {
		if s.Status != "failed" {
			continue
		}
		failed++
		if len(out) == claudeInitMaxFailures {
			continue
		}
		name := strings.Join(strings.Fields(s.Name), " ")
		if name == "" {
			name = "(unnamed)"
		}
		if r := []rune(name); len(r) > 60 {
			name = string(r[:60]) + "..."
		}
		out = append(out, ChatEvent{Event: "message", Role: "system", Ts: ts,
			Text: "MCP server " + name + " failed to connect; its tools are unavailable"})
	}
	if failed > claudeInitMaxFailures {
		out = append(out, ChatEvent{Event: "message", Role: "system", Ts: ts,
			Text: "And " + strconv.Itoa(failed-claudeInitMaxFailures) + " more MCP servers failed to connect"})
	}
	return out
}
