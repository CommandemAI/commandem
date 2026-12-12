package contract

import (
	"encoding/json"

	contractdata "github.com/CommandemAI/commandem/contract"
)

// AgentModeTable carries picker availability, independently of stored chat state.
type AgentModeTable struct {
	SchemaVersion   int                              `json:"schema_version"`
	LegacyPrefixKey string                           `json:"legacy_prefix_key"`
	Modes           []AgentMode                      `json:"modes"`
	Agents          map[string]AgentModeAvailability `json:"agents"`
}

// AgentMode identifies a stored mode and describes where its control appears.
type AgentMode struct {
	ID             string `json:"id"`
	LabelKey       string `json:"label_key,omitempty"`
	Placement      string `json:"placement"`
	Autonomy       string `json:"autonomy,omitempty"`
	OwnerToggleKey string `json:"owner_toggle_key,omitempty"`
}

// AgentModeAvailability describes the picker choices for one provider.
type AgentModeAvailability struct {
	Default     string            `json:"default"`
	Available   []string          `json:"available"`
	Unavailable map[string]string `json:"unavailable"`
	LabelKeys   map[string]string `json:"label_keys,omitempty"`
	// Native says, per offered mode, which setting of the agent's own CLI the
	// mode starts and what Commandem adds around it. the modes note (internal) renders it.
	Native map[string]string `json:"native,omitempty"`
}

// ChatAgentModes loads a fresh value from the embedded picker contract.
func ChatAgentModes() (AgentModeTable, error) {
	var table AgentModeTable
	err := json.Unmarshal([]byte(contractdata.AgentModesJSON), &table)
	return table, err
}
