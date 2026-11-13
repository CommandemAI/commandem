package main

import (
	"encoding/json"
	"sort"
	"strings"

	"github.com/CommandemAI/commandem/internal/agentdef"
)

func mcpNames(def agentdef.Definition) []string {
	var out []string
	for _, s := range def.MCPServers {
		if n := strings.TrimSpace(s.Name); n != "" {
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
}

// claudeMCPConfig builds the --mcp-config JSON from the persona's declared MCP
// servers: a url server as a remote entry, the Commandem server as a stdio
// entry. Declared servers are the ONLY servers the chat runs (the ambient set
// is not inherited), but they are ADDITIVE in one respect: a declared `url`
// server is started even if it was never in the owner's ambient config, and a
// project persona file is agent-writable. Gating that on the ambient config is
// not built (docs/known-limitations.md).
func claudeMCPConfig(def agentdef.Definition) string {
	servers := map[string]any{}
	for _, s := range def.MCPServers {
		name := strings.TrimSpace(s.Name)
		switch {
		case name == "":
		case s.Commandem:
			args := []string{"mcp"}
			if len(s.Projects) > 0 {
				args = append(args, "--projects", strings.Join(s.Projects, ","))
			}
			servers[name] = map[string]any{"command": "commandem", "args": args}
		case strings.TrimSpace(s.URL) != "":
			typ := strings.TrimSpace(s.Type)
			if typ == "" {
				typ = "http"
			}
			servers[name] = map[string]any{"type": typ, "url": s.URL}
		}
	}
	b, _ := json.Marshal(map[string]any{"mcpServers": servers})
	return string(b)
}
