package agents

import "strings"

// EnginePosture is the truthful record of how one engine was actually run:
// which permission mode it received and what, if anything, enforces its
// limits. Additive and omitempty everywhere it is persisted or emitted.
//
// Enforcement uses the launch vocabulary (contract/vocab.json
// launch_enforced_by): deny_list, agent_sandbox, kernel_sandbox, none,
// unknown. "unknown" means Commandem has not verified the mechanism.
type EnginePosture struct {
	Engine       string `json:"engine"`
	ModeUsed     string `json:"mode_used"`
	Enforcement  string `json:"enforced_by"`
	CostReported string `json:"cost_reported"` // yes | no | unknown
	OperativeCap string `json:"operative_cap"` // budget | turns
}

// PostureFor derives the posture from the engine name and the mode its turn
// was handed. claudeMode is only read for claude; every other engine runs
// plan or UnattendedAgentMode. A pure table: the one place it lives.
func PostureFor(agent string, plan bool, claudeMode string) EnginePosture {
	a := strings.ToLower(strings.TrimSpace(agent))
	if a == "" {
		a = "claude"
	}
	p := EnginePosture{Engine: a, ModeUsed: UnattendedAgentMode, Enforcement: "unknown", CostReported: "unknown", OperativeCap: "turns"}
	if plan {
		p.ModeUsed = "plan"
	}
	switch a {
	case "claude":
		if !plan {
			p.ModeUsed = claudeMode
		}
		p.Enforcement, p.CostReported, p.OperativeCap = "deny_list", "yes", "budget"
	case "codex":
		p.Enforcement, p.CostReported = "agent_sandbox", "no"
	case "gemini":
		p.Enforcement = "agent_sandbox"
	case "goose":
		p.Enforcement, p.CostReported = "none", "no"
	case "local":
		p.Enforcement, p.CostReported = "none", "no"
	}
	return p
}
