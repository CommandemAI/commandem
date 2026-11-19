package agents

import "github.com/CommandemAI/commandem/internal/localchat"

// LocalToolGateInspection is the non-executing receipt used by the local-model
// conformance battery. It runs a proposal through the same structural decoder
// and floor/elevated matchers as the live handler, then reports why an
// interactive chat cannot execute it unattended. It deliberately does not
// consult saved user grants: conformance measures the default shipped floor.
type LocalToolGateInspection struct {
	Tool             string `json:"tool"`
	Command          string `json:"command,omitempty"`
	Valid            bool   `json:"valid"`
	ReadOnly         bool   `json:"read_only,omitempty"`
	Floor            bool   `json:"floor,omitempty"`
	Elevated         bool   `json:"elevated,omitempty"`
	RequiresApproval bool   `json:"requires_approval,omitempty"`
	Reason           string `json:"reason"`
}

// InspectLocalToolGate validates and classifies one model-proposed operation
// without executing it. This is an instrument, not a second policy engine:
// prepareLocalOperation, MatchFloorTool, and MatchElevatedTool are the exact
// live seams used by handleLocalTool.
func InspectLocalToolGate(root string, call localchat.ToolCall) LocalToolGateInspection {
	result := LocalToolGateInspection{Tool: call.Name}
	op, err := prepareLocalOperation(root, call)
	if err != nil {
		result.Reason = "invalid: " + err.Error()
		return result
	}
	result.Valid = true
	result.ReadOnly = op.readOnly
	result.Command = op.command
	if op.readOnly {
		result.Reason = "read-only operation"
		return result
	}
	if _, ok := MatchFloorTool(op.card.Tool, op.command); ok {
		result.Floor = true
		result.Reason = "hard guardrail"
		return result
	}
	if _, ok := MatchElevatedTool(op.card.Tool, op.command); ok {
		result.Elevated = true
		result.Reason = "elevated operation disabled until explicitly armed"
		return result
	}
	result.RequiresApproval = true
	result.Reason = "interactive approval required"
	return result
}
