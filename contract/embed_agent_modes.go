// Package contractdata exposes the canonical cross-client contract assets.
package contractdata

import _ "embed"

// AgentModesJSON is the versioned chat-mode picker contract.
//
//go:embed agent_modes.json
var AgentModesJSON string

// CLICompatJSON declares which agent CLI versions a Commandem build supports.
//
//go:embed cli-compat.json
var CLICompatJSON string
