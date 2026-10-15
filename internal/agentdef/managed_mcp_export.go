package agentdef

import "fmt"

// ManagedExportWarning describes a deliberate omission from a Managed payload.
// It is separate from the payload so diagnostics never become API wire fields.
type ManagedExportWarning struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

// ManagedExportWarnings reports known local-only fields omitted by successful
// ExportManaged or OriginateManaged calls. Present these after a successful
// payload construction; other unsupported edits still return errors.
func ManagedExportWarnings(def Definition) []ManagedExportWarning {
	warnings := []ManagedExportWarning{}
	for _, server := range def.MCPServers {
		if managedCommandemStdio(server) {
			warnings = append(warnings, ManagedExportWarning{
				Field:   "mcp_servers",
				Message: fmt.Sprintf("omitted commandem stdio MCP server %q because Managed Agents cannot reach local stdio; the source definition is unchanged and no remote endpoint was added", server.Name),
			})
		}
	}
	return warnings
}

func managedCommandemStdio(server MCPServer) bool {
	return server.Commandem && server.Type == "" && server.URL == ""
}

// Keep all other entries for the existing hosted-mapping validation. In
// particular, a supplied URL or an unsupported explicit transport must not be
// silently dropped just because commandem=true is also present.
func managedMCPExportSelection(current []MCPServer) []MCPServer {
	if current == nil {
		return nil
	}
	selected := make([]MCPServer, 0, len(current))
	for _, server := range current {
		if !managedCommandemStdio(server) {
			selected = append(selected, server)
		}
	}
	if len(selected) == 0 && len(current) != 0 {
		return nil
	}
	return selected
}
