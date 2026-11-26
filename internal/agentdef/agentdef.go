// Package agentdef owns portable agent definitions; it does not execute them.
package agentdef

import (
	"strings"

	"github.com/CommandemAI/commandem/internal/asknote"
)

const (
	SchemaName          = "commandem.agent"
	CurrentVersion      = 1
	MaxFileBytes        = 1 << 20
	MaxNameChars        = 256
	MaxDescriptionChars = 2048
	MaxSystemChars      = 100000
	MaxSlugBytes        = 128
)

type Engine string

const (
	EngineClaude      Engine = "claude"
	EngineCodex       Engine = "codex"
	EngineGemini      Engine = "gemini"
	EngineAntigravity Engine = "antigravity"
	EngineLocal       Engine = "local"
)

func Engines() []Engine {
	return []Engine{EngineClaude, EngineCodex, EngineGemini, EngineAntigravity, EngineLocal}
}

type PermissionMode string

const (
	PermissionPlan PermissionMode = "plan"
	PermissionAsk  PermissionMode = "ask"
	PermissionEdit PermissionMode = "edit"
)

func PermissionModes() []PermissionMode {
	return []PermissionMode{PermissionPlan, PermissionAsk, PermissionEdit}
}

type PropertyKind string

const (
	PropertyOutcome  PropertyKind = "outcome"
	PropertySchedule PropertyKind = "schedule"
	PropertyArtifact PropertyKind = "artifact"
)

func PropertyKinds() []PropertyKind {
	return []PropertyKind{PropertyOutcome, PropertySchedule, PropertyArtifact}
}

type ArtifactKind string

const (
	ArtifactMarkdown ArtifactKind = "markdown"
	ArtifactJSON     ArtifactKind = "json"
	ArtifactCSV      ArtifactKind = "csv"
	ArtifactPNG      ArtifactKind = "png"
)

func ArtifactKinds() []ArtifactKind {
	return []ArtifactKind{ArtifactMarkdown, ArtifactJSON, ArtifactCSV, ArtifactPNG}
}

// PersonaRole is the declared TEAM ROLE of an agent definition: who the agent
// is on the team (what an operator-note card draws), as opposed to
// routing.role, which picks a model binding in `commandem roles`. The ids are
// the exact lowercase role ids the app's role mascots and note cards use.
type PersonaRole string

const (
	PersonaOrchestrator PersonaRole = "orchestrator"
	PersonaDeveloper    PersonaRole = "developer"
	PersonaDebugger     PersonaRole = "debugger"
	PersonaReviewer     PersonaRole = "reviewer"
	PersonaPlanner      PersonaRole = "planner"
	PersonaTester       PersonaRole = "tester"
	PersonaResearcher   PersonaRole = "researcher"
)

func PersonaRoles() []PersonaRole {
	return []PersonaRole{PersonaOrchestrator, PersonaDeveloper, PersonaDebugger, PersonaReviewer, PersonaPlanner, PersonaTester, PersonaResearcher}
}

type CompileTarget string

const (
	CompileClaude      CompileTarget = "claude"
	CompileCodex       CompileTarget = "codex"
	CompileGemini      CompileTarget = "gemini"
	CompileAntigravity CompileTarget = "antigravity"
	CompileLocal       CompileTarget = "local"
	CompileManaged     CompileTarget = "managed-agents"
)

func CompileTargets() []CompileTarget {
	return []CompileTarget{CompileClaude, CompileCodex, CompileGemini, CompileAntigravity, CompileLocal, CompileManaged}
}

type MappingClass string

const (
	MappingExact         MappingClass = "exact"
	MappingMapped        MappingClass = "mapped"
	MappingLossyExport   MappingClass = "lossy-export"
	MappingLossyImport   MappingClass = "lossy-import"
	MappingCommandemOnly MappingClass = "cmd-only"
	MappingPassthrough   MappingClass = "passthrough"
)

func MappingClasses() []MappingClass {
	return []MappingClass{MappingExact, MappingMapped, MappingLossyExport, MappingLossyImport, MappingCommandemOnly, MappingPassthrough}
}

type Definition struct {
	Schema      string   `toml:"schema" yaml:"schema" json:"schema"`
	Version     int      `toml:"version" yaml:"version" json:"version"`
	Name        string   `toml:"name" yaml:"name" json:"name"`
	Slug        string   `toml:"slug" yaml:"slug" json:"slug"`
	Description string   `toml:"description,omitempty" yaml:"description,omitempty" json:"description,omitempty"`
	System      string   `toml:"system,omitempty" yaml:"system,omitempty" json:"system,omitempty"`
	Model       Model    `toml:"model,omitempty" yaml:"model,omitempty" json:"model,omitempty"`
	Routing     Routing  `toml:"routing,omitempty" yaml:"routing,omitempty" json:"routing,omitempty"`
	Persona     *Persona `toml:"persona,omitempty" yaml:"persona,omitempty" json:"persona,omitempty"`
	// Delegation is the "how to ask this agent" note (additive, commandem-only
	// guidance for delegating agents and the owner; never exported, never
	// enforced: permissions are unchanged).
	Delegation  *asknote.AskNote `toml:"delegation,omitempty" yaml:"delegation,omitempty" json:"delegation,omitempty"`
	Tools       Tools            `toml:"tools,omitempty" yaml:"tools,omitempty" json:"tools,omitempty"`
	Permissions Permissions      `toml:"permissions,omitempty" yaml:"permissions,omitempty" json:"permissions,omitempty"`
	MCPServers  []MCPServer      `toml:"mcp_servers,omitempty" yaml:"mcp_servers,omitempty" json:"mcp_servers,omitempty"`
	Skills      []string         `toml:"skills,omitempty" yaml:"skills,omitempty" json:"skills,omitempty"`
	Multiagent  *Multiagent      `toml:"multiagent,omitempty" yaml:"multiagent,omitempty" json:"multiagent,omitempty"`
	Properties  Properties       `toml:"properties,omitempty" yaml:"properties,omitempty" json:"properties,omitempty"`
	Metadata    map[string]any   `toml:"metadata,omitempty" yaml:"metadata,omitempty" json:"metadata,omitempty"`
	Provenance  Provenance       `toml:"provenance,omitempty" yaml:"provenance,omitempty" json:"provenance,omitempty"`
	Managed     Managed          `toml:"managed,omitempty" yaml:"managed,omitempty" json:"managed,omitempty"`
}

type Model struct {
	ID           string `toml:"id,omitempty" yaml:"id,omitempty" json:"id,omitempty"`
	Effort       string `toml:"effort,omitempty" yaml:"effort,omitempty" json:"effort,omitempty"`
	Speed        string `toml:"speed,omitempty" yaml:"speed,omitempty" json:"speed,omitempty"`
	InferenceGeo string `toml:"inference_geo,omitempty" yaml:"inference_geo,omitempty" json:"inference_geo,omitempty"`
}

type Routing struct {
	Role    string `toml:"role,omitempty" yaml:"role,omitempty" json:"role,omitempty"`
	Engine  Engine `toml:"engine,omitempty" yaml:"engine,omitempty" json:"engine,omitempty"`
	Account string `toml:"account,omitempty" yaml:"account,omitempty" json:"account,omitempty"`
}

// Persona declares the agent's team role (additive, commandem-only: it has no
// Managed Agents or engine-file counterpart and is never exported). Distinct
// from Routing.Role, which selects a model binding.
type Persona struct {
	Role PersonaRole `toml:"role,omitempty" yaml:"role,omitempty" json:"role,omitempty"`
	// Loadout optionally names a Loadout (its id or its name) the desktop app
	// applies to a chat tab when this persona is picked there, and only when
	// the tab has no Loadout the owner chose. A Commandem-only app hint: it is
	// never exported or compiled, and an unknown value is simply ignored by
	// the app. Additive; absent keeps every existing definition unchanged.
	Loadout string `toml:"loadout,omitempty" yaml:"loadout,omitempty" json:"loadout,omitempty"`
}

// MaxPersonaLoadoutChars bounds persona.loadout (a short id or display name).
const MaxPersonaLoadoutChars = 64

type Tools struct {
	Allow  []string         `toml:"allow,omitempty" yaml:"allow,omitempty" json:"allow,omitempty"`
	Custom []map[string]any `toml:"custom,omitempty" yaml:"custom,omitempty" json:"custom,omitempty"`
}

type Permissions struct {
	Mode     PermissionMode `toml:"mode,omitempty" yaml:"mode,omitempty" json:"mode,omitempty"`
	Policy   string         `toml:"policy,omitempty" yaml:"policy,omitempty" json:"policy,omitempty"`
	AllowWeb bool           `toml:"allow_web,omitempty" yaml:"allow_web,omitempty" json:"allow_web,omitempty"`
}

type MCPServer struct {
	Name      string   `toml:"name" yaml:"name" json:"name"`
	Type      string   `toml:"type,omitempty" yaml:"type,omitempty" json:"type,omitempty"`
	URL       string   `toml:"url,omitempty" yaml:"url,omitempty" json:"url,omitempty"`
	Commandem bool     `toml:"commandem,omitempty" yaml:"commandem,omitempty" json:"commandem,omitempty"`
	Tools     []string `toml:"tools,omitempty" yaml:"tools,omitempty" json:"tools,omitempty"`
	Projects  []string `toml:"projects,omitempty" yaml:"projects,omitempty" json:"projects,omitempty"`
}

type Multiagent struct {
	Workflows *AgentGroup `toml:"workflows,omitempty" yaml:"workflows,omitempty" json:"workflows,omitempty"`
	Subagents *AgentGroup `toml:"subagents,omitempty" yaml:"subagents,omitempty" json:"subagents,omitempty"`
	Advisor   *Advisor    `toml:"advisor,omitempty" yaml:"advisor,omitempty" json:"advisor,omitempty"`
}

type AgentGroup struct {
	Enabled       bool       `toml:"enabled" yaml:"enabled" json:"enabled"`
	Inline        bool       `toml:"inline" yaml:"inline" json:"inline"`
	SwarmTemplate string     `toml:"swarm_template,omitempty" yaml:"swarm_template,omitempty" json:"swarm_template,omitempty"`
	Agents        []AgentRef `toml:"agents,omitempty" yaml:"agents,omitempty" json:"agents,omitempty"`
}

type AgentRef struct {
	Slug    string `toml:"slug,omitempty" yaml:"slug,omitempty" json:"slug,omitempty"`
	ID      string `toml:"id,omitempty" yaml:"id,omitempty" json:"id,omitempty"`
	Version int    `toml:"version,omitempty" yaml:"version,omitempty" json:"version,omitempty"`
}

type Advisor struct {
	Enabled bool   `toml:"enabled" yaml:"enabled" json:"enabled"`
	Role    string `toml:"role,omitempty" yaml:"role,omitempty" json:"role,omitempty"`
	Model   string `toml:"model,omitempty" yaml:"model,omitempty" json:"model,omitempty"`
}

type Properties struct {
	Outcome  *Outcome  `toml:"outcome,omitempty" yaml:"outcome,omitempty" json:"outcome,omitempty"`
	Schedule *Schedule `toml:"schedule,omitempty" yaml:"schedule,omitempty" json:"schedule,omitempty"`
	Artifact *Artifact `toml:"artifact,omitempty" yaml:"artifact,omitempty" json:"artifact,omitempty"`
}

type Outcome struct {
	Goal string `toml:"goal" yaml:"goal" json:"goal"`
	Gate string `toml:"gate,omitempty" yaml:"gate,omitempty" json:"gate,omitempty"`
}

type Schedule struct {
	Cron string `toml:"cron" yaml:"cron" json:"cron"`
	Mode string `toml:"mode" yaml:"mode" json:"mode"`
}

type Artifact struct {
	Kind ArtifactKind `toml:"kind" yaml:"kind" json:"kind"`
	Path string       `toml:"path" yaml:"path" json:"path"`
}

type Provenance struct {
	Template     *TemplateRef `toml:"template,omitempty" yaml:"template,omitempty" json:"template,omitempty"`
	ImportedFrom string       `toml:"imported_from,omitempty" yaml:"imported_from,omitempty" json:"imported_from,omitempty"`
	SourceSHA256 string       `toml:"source_sha256,omitempty" yaml:"source_sha256,omitempty" json:"source_sha256,omitempty"`
	Managed      *ManagedRef  `toml:"managed,omitempty" yaml:"managed,omitempty" json:"managed,omitempty"`
}

type TemplateRef struct {
	Name    string `toml:"name" yaml:"name" json:"name"`
	Version int    `toml:"version" yaml:"version" json:"version"`
}

type ManagedRef struct {
	AgentID string `toml:"agent_id" yaml:"agent_id" json:"agent_id"`
	Version int    `toml:"version" yaml:"version" json:"version"`
}

type Managed struct {
	Raw string `toml:"raw,omitempty" yaml:"raw,omitempty" json:"raw,omitempty"`
}

// New constructs a portable definition with the conservative fleet defaults.
func New(name string) Definition {
	return Definition{Schema: SchemaName, Version: CurrentVersion, Name: name, Slug: NormalizeSlug(name), Permissions: Permissions{Mode: PermissionAsk, Policy: "fleet"}}
}

// NormalizeSlug preserves the existing agents command's identifier convention.
func NormalizeSlug(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			dash = false
		case r == ' ' || r == '-' || r == '_':
			if !dash && b.Len() > 0 {
				b.WriteByte('-')
				dash = true
			}
		}
	}
	return strings.Trim(b.String(), "-")
}

func IsSlug(s string) bool {
	if s == "" || len(s) > MaxSlugBytes || strings.Trim(s, "-") != s {
		return false
	}
	for _, r := range s {
		if !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-') {
			return false
		}
	}
	return !strings.Contains(s, "--")
}
