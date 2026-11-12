package contract

// AgentCatalogSchemaVersion is the version emitted by the static declaration
// catalog. The CLI projection supplies this value and non-nil empty slices.
const AgentCatalogSchemaVersion = 1

// AgentCatalogResponse describes built-in agent declarations, independent of
// installed binaries, accounts, discovery results, or runtime support.
type AgentCatalogResponse struct {
	SchemaVersion int                 `json:"schema_version"`
	Catalog       []AgentCatalogEntry `json:"catalog"`
}

// AgentCatalogEntry retains one declaration's stable identity and model hints.
type AgentCatalogEntry struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	// Summary is one plain sentence describing the agent for pickers.
	// Additive: absent for an older binary.
	Summary string             `json:"summary,omitempty"`
	Models  AgentCatalogModels `json:"models"`
}

// AgentCatalogModels describes static options and a discovery command's argv.
// DiscoverCmd is declaration data, not a request to execute that command.
type AgentCatalogModels struct {
	Static       []AgentCatalogModel `json:"static"`
	DiscoverCmd  []string            `json:"discover_cmd"`
	EffortLevels []string            `json:"effort_levels"`
}

// AgentCatalogModel is one ordered, declared model option.
type AgentCatalogModel struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}
