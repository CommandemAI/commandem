package agents

import (
	"runtime"
	"strings"

	"github.com/CommandemAI/commandem/internal/sandbox"
)

// EnginePosture is the truthful record of how one engine was actually run:
// which permission mode it received and what, if anything, enforces its
// limits. Additive and omitempty everywhere it is persisted or emitted.
//
// Enforcement uses the launch vocabulary (contract/vocab.json
// launch_enforced_by): deny_list, agent_sandbox, kernel_sandbox, none,
// unknown. "unknown" means Commandem has not verified the mechanism.
type EnginePosture struct {
	SandboxDimensions *SandboxDimensions `json:"sandbox_dimensions,omitempty"`
	Engine            string             `json:"engine"`
	ModeUsed          string             `json:"mode_used"`
	Enforcement       string             `json:"enforced_by"`
	CostReported      string             `json:"cost_reported"` // yes | no | unknown
	OperativeCap      string             `json:"operative_cap"` // budget | turns | none
}

// SandboxDimensions records the enforcement status of independent Windows
// sandbox boundaries. They stay unknown until qualified on a native launch.
type SandboxDimensions struct {
	FilesystemRead  string `json:"filesystem_read"`
	FilesystemWrite string `json:"filesystem_write"`
	Network         string `json:"network"`
	ProcessTree     string `json:"process_tree"`
	PeerProcesses   string `json:"peer_processes"`
}

// PostureFor derives the posture from the engine name and the mode its turn
// was handed. claudeMode is only read for claude; every other engine runs
// plan or UnattendedAgentMode. Antigravity workers require host seatbelt support.
func PostureFor(agent string, plan bool, claudeMode string) EnginePosture {
	return postureForPlatform(runtime.GOOS, agent, plan, claudeMode)
}

func postureForPlatform(platform string, agent string, plan bool, claudeMode string) EnginePosture {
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
	case "antigravity":
		if platform == "darwin" && sandbox.Available() {
			p.Enforcement = "kernel_sandbox"
		}
	case "goose":
		p.Enforcement, p.CostReported = "none", "no"
	case "local":
		p.Enforcement, p.CostReported = "none", "no"
	}
	if platform == "windows" {
		p.SandboxDimensions = &SandboxDimensions{
			FilesystemRead:  "unknown",
			FilesystemWrite: "unknown",
			Network:         "unknown",
			ProcessTree:     "unknown",
			PeerProcesses:   "unknown",
		}
		if p.Enforcement == "agent_sandbox" || p.Enforcement == "kernel_sandbox" {
			p.Enforcement = "unknown"
		}
	}
	return p
}

// SingleInvocation records that the run is one provider invocation per phase
// (the runner and approve execute path), not an autopilot loop. For a
// non-claude engine that has no dollar cap (cost is not reported) and no
// --max-turns either, so the truthful operative cap is "none": the provider's
// own internal turn count and wall time are unbounded by Commandem. Claude
// keeps its budget cap. Engine canary finding 6 (2026-11-12): the runner
// recorded "turns" although it has no turn flag.
func (p EnginePosture) SingleInvocation() EnginePosture {
	if p.OperativeCap == "turns" {
		p.OperativeCap = "none"
	}
	return p
}
