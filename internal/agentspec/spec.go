// Package agentspec declares passive coding-agent metadata. Its model lists
// describe existing selector defaults and discovery routes, not authenticated
// availability, version-qualified capabilities, or authorization to run tools.
package agentspec

// ApprovalChannel is vocabulary for future declarations. Defining these values
// does not assign an approval capability to any agent or transport.
type ApprovalChannel string

const (
	ApprovalHook      ApprovalChannel = "hook"
	ApprovalACP       ApprovalChannel = "acp"
	ApprovalAppServer ApprovalChannel = "app-server"
	ApprovalNone      ApprovalChannel = "none"
)

// ModelOption is a fallback selector choice, not a model entitlement.
type ModelOption struct {
	ID    string
	Label string
}

// ModelCatalog describes existing model-selection metadata. DiscoverCmd is
// Commandem argv, excluding the executable; an empty slice means no declared
// discovery route. EffortLevels excludes the caller's universal default
// sentinel. Neither static choices nor effort names certify vendor availability.
type ModelCatalog struct {
	Static       []ModelOption
	DiscoverCmd  []string
	EffortLevels []string
}

// Spec is a built-in agent's passive model declaration. Custom API and ACP
// profiles remain owned by their existing dynamic registries. Runtime routing
// and version-qualified evidence are intentionally not part of this projection.
type Spec struct {
	Name   string
	Label  string
	Models ModelCatalog
}

// The order is stable presentation metadata, not a dispatch precedence rule.
// Claude's fallback aliases/efforts and the other effort vocabularies are
// transcribed from cmd/commandem/web_chat.go. Discovery routes are the existing
// cmdModelAgent branches in cmd/commandem/model.go. Provider-specific discovery
// and account selection remain in those adapters; no discovery runs here.
var builtins = []Spec{
	{
		Name: "claude", Label: "Claude",
		Models: ModelCatalog{
			Static: []ModelOption{
				{ID: "sonnet", Label: "sonnet"},
				{ID: "opus", Label: "opus"},
				{ID: "haiku", Label: "haiku"},
			},
			EffortLevels: []string{"low", "medium", "high", "xhigh", "max"},
		},
	},
	{
		Name: "codex", Label: "Codex",
		Models: ModelCatalog{
			DiscoverCmd:  []string{"model", "--agent", "codex", "--json"},
			EffortLevels: []string{"minimal", "low", "medium", "high", "xhigh", "max", "ultra"},
		},
	},
	{Name: "gemini", Label: "Gemini"},
	{
		Name: "antigravity", Label: "Antigravity",
		Models: ModelCatalog{
			DiscoverCmd:  []string{"model", "--agent", "antigravity", "--json"},
			EffortLevels: []string{"low", "medium", "high"},
		},
	},
	{Name: "goose", Label: "Goose"},
	{
		Name: "local", Label: "Local",
		Models: ModelCatalog{DiscoverCmd: []string{"model", "--agent", "local", "--json"}},
	},
}

// Registry returns independent declarations in stable order. All model slices
// are non-nil, including absent routes, so an empty declaration stays explicit.
func Registry() []Spec {
	result := make([]Spec, len(builtins))
	for i, spec := range builtins {
		result[i] = clone(spec)
	}
	return result
}

// Lookup returns an independent declaration for an exact built-in routing ID.
// It neither normalizes identities nor resolves custom profiles.
func Lookup(name string) (Spec, bool) {
	for _, spec := range builtins {
		if spec.Name == name {
			return clone(spec), true
		}
	}
	return Spec{}, false
}

func clone(spec Spec) Spec {
	spec.Models.Static = append([]ModelOption{}, spec.Models.Static...)
	spec.Models.DiscoverCmd = append([]string{}, spec.Models.DiscoverCmd...)
	spec.Models.EffortLevels = append([]string{}, spec.Models.EffortLevels...)
	return spec
}
