package agentdef

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/policy"
)

// Validate checks portable structure and policy; it never resolves accounts,
// executes tools, or ranks imported model/advisor pairings. Future versions
// may be read, but all store writers apply the version ceiling separately.
func Validate(def Definition) error {
	if def.Schema != SchemaName {
		return fmt.Errorf("agent schema must be %q", SchemaName)
	}
	if def.Version < 1 {
		return fmt.Errorf("agent version must be positive")
	}
	if !utf8.ValidString(def.Name) || strings.TrimSpace(def.Name) == "" || utf8.RuneCountInString(def.Name) > MaxNameChars {
		return fmt.Errorf("agent name requires 1-%d characters", MaxNameChars)
	}
	if !IsSlug(def.Slug) {
		return fmt.Errorf("invalid agent slug %q: use 1-%d lowercase letters, digits and single hyphens", def.Slug, MaxSlugBytes)
	}
	if !utf8.ValidString(def.Description) || utf8.RuneCountInString(def.Description) > MaxDescriptionChars {
		return fmt.Errorf("agent description exceeds %d characters or contains invalid UTF-8", MaxDescriptionChars)
	}
	if !utf8.ValidString(def.System) || utf8.RuneCountInString(def.System) > MaxSystemChars {
		return fmt.Errorf("agent system exceeds %d characters or contains invalid UTF-8", MaxSystemChars)
	}
	if def.Routing.Engine != "" && !contains(Engines(), def.Routing.Engine) {
		return fmt.Errorf("unknown agent engine %q", def.Routing.Engine)
	}
	if def.Persona != nil && def.Persona.Role != "" && !contains(PersonaRoles(), def.Persona.Role) {
		return fmt.Errorf("unknown persona role %q: use one of %s", def.Persona.Role, joinRoles(PersonaRoles()))
	}
	if def.Persona != nil {
		if l := def.Persona.Loadout; !utf8.ValidString(l) || utf8.RuneCountInString(l) > MaxPersonaLoadoutChars || strings.ContainsAny(l, "\n\r\x00") {
			return fmt.Errorf("persona loadout must be a single line of at most %d characters", MaxPersonaLoadoutChars)
		}
	}
	if def.Delegation != nil {
		if err := def.Delegation.Validate(); err != nil {
			return fmt.Errorf("delegation: %w", err)
		}
	}
	switch def.Model.Effort {
	case "", "low", "medium", "high", "xhigh", "max":
	default:
		return fmt.Errorf("unknown agent effort %q", def.Model.Effort)
	}
	if def.Permissions.Mode != "" && !contains(PermissionModes(), def.Permissions.Mode) {
		return fmt.Errorf("unknown agent permission mode %q", def.Permissions.Mode)
	}
	if def.Permissions.Policy != "" && def.Permissions.Policy != "fleet" {
		return fmt.Errorf("agent permissions.policy must be fleet; a definition cannot remove the policy floor")
	}
	for _, tool := range def.Tools.Allow {
		if floor, ok := hardFloorLift(tool); ok {
			return fmt.Errorf("agent tools.allow %q would lift hard floor %s", tool, floor)
		}
		switch tool {
		case "read", "grep", "glob", "edit", "write", "bash", "web_fetch", "web_search":
			continue
		}
		if strings.HasPrefix(tool, "Bash(") && strings.HasSuffix(tool, ":*)") && strings.TrimSpace(policy.FriendlyName(tool)) != "" {
			continue
		}
		return fmt.Errorf("unknown agent capability %q", tool)
	}
	seen := map[string]bool{}
	for _, server := range def.MCPServers {
		if strings.TrimSpace(server.Name) == "" || seen[server.Name] {
			return fmt.Errorf("MCP server names must be nonempty and unique: %q", server.Name)
		}
		seen[server.Name] = true
		if !server.Commandem && server.URL == "" {
			return fmt.Errorf("MCP server %q requires a URL or commandem=true", server.Name)
		}
		if server.Type != "" && server.Type != "url" {
			return fmt.Errorf("MCP server %q has unsupported type %q", server.Name, server.Type)
		}
	}
	if len(def.Metadata) > 16 {
		return fmt.Errorf("agent metadata exceeds 16 keys")
	}
	if def.Properties.Schedule != nil && def.Properties.Schedule.Mode != "stage" {
		return fmt.Errorf("agent schedules must use mode=stage; schedules never execute agents")
	}
	if a := def.Properties.Artifact; a != nil {
		if !contains(ArtifactKinds(), a.Kind) {
			return fmt.Errorf("unknown artifact kind %q", a.Kind)
		}
		if err := confinedPath(a.Path); err != nil {
			return fmt.Errorf("agent artifact.path: %w", err)
		}
	}
	if o := def.Properties.Outcome; o != nil {
		if strings.TrimSpace(o.Goal) == "" {
			return fmt.Errorf("agent outcome.goal is required")
		}
		if o.Gate != "" {
			if err := confinedPath(o.Gate); err != nil {
				return fmt.Errorf("agent outcome.gate: %w", err)
			}
		}
	}
	if def.Provenance.SourceSHA256 != "" {
		if b, err := hex.DecodeString(def.Provenance.SourceSHA256); err != nil || len(b) != 32 {
			return fmt.Errorf("agent provenance.source_sha256 must be a SHA-256 hex digest")
		}
	}
	if def.Managed.Raw != "" {
		var raw map[string]json.RawMessage
		if err := json.Unmarshal([]byte(def.Managed.Raw), &raw); err != nil || raw == nil {
			return fmt.Errorf("agent managed.raw must contain a JSON object")
		}
	}
	return nil
}

func contains[T comparable](values []T, want T) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func hardFloorLift(tool string) (string, bool) {
	command := strings.ToLower(strings.Join(strings.Fields(policy.FriendlyName(policy.NormalizeEntry(tool))), " "))
	for _, floor := range policy.ProtectedFloor() {
		prefix := strings.ToLower(policy.FriendlyName(floor))
		if command == prefix || strings.HasPrefix(command, prefix+" ") {
			return floor, true
		}
	}
	return "", false
}

func confinedPath(path string) error {
	if path == "" || filepath.IsAbs(path) || filepath.VolumeName(path) != "" || strings.Contains(path, "\\") || strings.Contains(path, ":") {
		return fmt.Errorf("path must be relative to the project")
	}
	clean := filepath.Clean(path)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return fmt.Errorf("path escapes the project")
	}
	return nil
}

func joinRoles(roles []PersonaRole) string {
	parts := make([]string, len(roles))
	for i, r := range roles {
		parts[i] = string(r)
	}
	return strings.Join(parts, ", ")
}

// PersonaLoadoutOf returns the declared default Loadout id/name, or "".
func PersonaLoadoutOf(def Definition) string {
	if def.Persona == nil {
		return ""
	}
	return strings.TrimSpace(def.Persona.Loadout)
}

// PersonaRoleOf returns the declared persona role, or "" when none is set.
func PersonaRoleOf(def Definition) PersonaRole {
	if def.Persona == nil {
		return ""
	}
	return def.Persona.Role
}
