package agents

// Antigravity (agy) PreToolUse hook payload mapping. agy's hooks.json
// contract (docs/antigravity-adapter-assessment.md's embedded hooks-doc
// excerpt, verified against the installed 1.4.7 binary in
// antigravity-hooks-probe-20261027 / antigravity-hooks-canary-20261027) sends
// camelCase protojson on the hook process's stdin:
//
//	{"toolCall":{"name":"run_command","args":{"CommandLine":"..."}},
//	 "stepIdx":19,"conversationId":"...","workspacePaths":["..."]}
//
// This file translates that native shape into the Bash/Edit/Write/MultiEdit/
// NotebookEdit vocabulary the EXISTING shared matchers already key on
// (MatchElevatedTool, MatchFloorTool, policy.Test via sharedActions/
// sharedDenied, suggestAllowPattern) -- the same vocabulary claude's own
// PreToolUse hook (chatperm.go's hookPayload) speaks, so the Go-side gate
// (antigravityapproval.go) needs no Antigravity-specific matching logic of
// its own, only this one mapping step.
//
// HONESTY LIMIT, recorded rather than hidden: only run_command's argument
// shape (a bare "CommandLine" string) is empirically verified -- the
// canary's real tool/tool_info.parameters payloads only ever exercised
// run_command. The write-shaped tools below (write_to_file,
// replace_file_content, multi_replace_file_content, sed_file, notebook_edit)
// were never driven through a live agy turn in this work (the lane brief
// forbids spending real model turns); their argument KEY names are a
// best-effort guess over plausible shapes. When acceptEdits cannot resolve a
// concrete mapped file target, the gate asks for a one-time decision. Full
// access retains its intentional bypass posture, subject to the hard floor.
// Re-verify this mapping against a live canary before relying on the Edit/
// Write/MultiEdit distinction for anything besides the approval card text.

import (
	"encoding/json"
	"fmt"
	"strings"
)

// antigravityPathArgKeys are the plausible argument keys naming the target
// file for Antigravity's write-shaped tools. Order matters only in that the
// first match wins; it does not encode a confidence ranking.
var antigravityPathArgKeys = []string{"Path", "FilePath", "TargetFile", "file_path", "path", "TargetPath"}

func antigravityFirstStringField(raw map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := raw[k].(string); ok && v != "" {
			return v
		}
	}
	return ""
}

// MapAntigravityToolCall translates one agy toolCall (name + raw args) into
// the shared (claude-shaped tool name, tool input map) vocabulary. An
// unrecognized tool name still maps to a generic, still-gated Write-shaped
// call rather than falling through ungated -- the hooks.json matcher
// (antigravityHookMatcher) is the real admission control over which tool
// names ever reach this function at all; this default exists only so a
// future agy release renaming/adding a matched tool degrades to "gate it,
// generically" instead of a confusing empty card.
func MapAntigravityToolCall(name string, args json.RawMessage) (tool string, input map[string]any) {
	var raw map[string]any
	_ = json.Unmarshal(args, &raw) // best-effort; a non-object args value leaves raw nil, every field below empty

	switch name {
	case "run_command":
		cmd, _ := raw["CommandLine"].(string)
		return "Bash", map[string]any{"command": cmd}
	case "write_to_file":
		return "Write", map[string]any{
			"file_path": antigravityFirstStringField(raw, antigravityPathArgKeys...),
			"content":   antigravityFirstStringField(raw, "FileContents", "Content", "content"),
		}
	case "replace_file_content", "sed_file":
		return "Edit", map[string]any{"file_path": antigravityFirstStringField(raw, antigravityPathArgKeys...)}
	case "multi_replace_file_content":
		return "MultiEdit", map[string]any{"file_path": antigravityFirstStringField(raw, antigravityPathArgKeys...)}
	case "notebook_edit":
		keys := append([]string{"notebook_path"}, antigravityPathArgKeys...)
		return "NotebookEdit", map[string]any{"notebook_path": antigravityFirstStringField(raw, keys...)}
	default:
		return "Write", map[string]any{"file_path": "(antigravity:" + name + ")", "content": string(args)}
	}
}

// antigravityHookForward is the payload the `__agy-permission-hook`
// subcommand dials to Commandem's gate socket with -- byte-for-byte the SAME
// wire shape claude's own hook speaks (chatperm.go's hookPayload: cwd /
// tool_name / tool_input / tool_use_id). This is the maximal-reuse point:
// the gate parses this with the EXACT SAME struct claude's gate uses, so no
// Antigravity-specific decoding lives on the gate side at all.
type antigravityHookForward struct {
	Cwd       string          `json:"cwd"`
	ToolName  string          `json:"tool_name"`
	ToolInput json.RawMessage `json:"tool_input"`
	ToolUseID string          `json:"tool_use_id"`
}

// antigravityNativePayload is agy's own PreToolUse stdin shape.
type antigravityNativePayload struct {
	ToolCall struct {
		Name string          `json:"name"`
		Args json.RawMessage `json:"args"`
	} `json:"toolCall"`
	StepIdx        int      `json:"stepIdx"`
	ConversationID string   `json:"conversationId"`
	WorkspacePaths []string `json:"workspacePaths"`
}

// BuildAntigravityHookForward decodes agy's native PreToolUse payload and
// builds the forward message the hook subcommand sends to the gate socket.
// ok is false for unreadable JSON or a missing tool name -- the caller (the
// cmd hook subcommand) fails closed on that, never panics on untrusted
// vendor-controlled input.
func BuildAntigravityHookForward(payload []byte) (forward []byte, ok bool) {
	var in antigravityNativePayload
	if json.Unmarshal(payload, &in) != nil || in.ToolCall.Name == "" {
		return nil, false
	}
	tool, input := MapAntigravityToolCall(in.ToolCall.Name, in.ToolCall.Args)
	inputJSON, err := json.Marshal(input)
	if err != nil {
		return nil, false
	}
	cwd := ""
	if len(in.WorkspacePaths) > 0 {
		cwd = in.WorkspacePaths[0]
	}
	out := antigravityHookForward{
		Cwd: cwd, ToolName: tool, ToolInput: inputJSON,
		ToolUseID: fmt.Sprintf("agy-%s-%d", in.ConversationID, in.StepIdx),
	}
	b, err := json.Marshal(out)
	if err != nil {
		return nil, false
	}
	return b, true
}

// isEditShapedAntigravityTool reports whether the MAPPED (claude-shaped)
// tool name is a file-edit shape, for the gate's acceptEdits auto-approve
// (mirrors claude's own acceptEdits semantics: edits apply, shell asks).
func isEditShapedAntigravityTool(tool string) bool {
	switch tool {
	case "Write", "Edit", "MultiEdit", "NotebookEdit":
		return true
	}
	return false
}

// antigravityHasConcreteEditTarget checks mapping confidence only. It does not
// certify the vendor argument schema, file existence, or sandbox enforcement.
// The mapper's generic fallback is descriptive preview text, never a target.
func antigravityHasConcreteEditTarget(p hookPayload) bool {
	key := "file_path"
	switch p.ToolName {
	case "Write", "Edit", "MultiEdit":
	case "NotebookEdit":
		key = "notebook_path"
	default:
		return false
	}
	var input map[string]any
	if json.Unmarshal(p.ToolInput, &input) != nil {
		return false
	}
	target, ok := input[key].(string)
	return ok && strings.TrimSpace(target) != "" && !strings.ContainsRune(target, 0) &&
		!strings.HasPrefix(target, "(antigravity:")
}
