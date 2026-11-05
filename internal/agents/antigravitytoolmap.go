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
// LIVE EVIDENCE (agy 1.5.1, 2026-11-05 live test): the real file tools are
// write_file and edit_file with a "Path" argument; write_to_file,
// replace_file_content and multi_replace_file_content do not exist there. The
// older names stay mapped for older agy builds (unverified on 1.5.1, and
// sed_file/notebook_edit were never individually triggered). When acceptEdits
// cannot resolve a concrete mapped file target, the gate asks for a one-time
// decision. Full access retains its intentional bypass posture, subject to the
// hard floor.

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

// antigravityOtherToolPrefix marks a mapped tool name for an agy tool that is
// neither shell, file-edit, nor on the read-only allowlist. The gate asks (one
// call only, never reusable as a grant) for every such tool, and Full access
// keeps its documented non-floor bypass.
const antigravityOtherToolPrefix = "antigravity:"

// antigravityReadOnlyTools is the explicit allowlist of agy tools known not to
// change state. It is deliberately short and is the ONLY way a tool passes the
// Default gate without a decision or grant: anything else (including a tool
// agy adds or renames in a later release) asks there. Accept edits and Full
// access have their own disclosed automatic paths and protected exceptions. Names are the lowercased tool names agy documents
// for hook matchers. read_file/ask_question are confirmed in agy 1.5.1; the
// rest are older (1.4.x) names kept so an older agy does not start prompting on
// every read. search_web is NOT here: a query is outbound data.
var antigravityReadOnlyTools = map[string]bool{
	"read_file": true, "view_file": true, "list_dir": true,
	"grep_search": true, "find_by_name": true, "ask_question": true,
}

// antigravityStateChangingTools are tools seen in agy 1.5.1 that change state
// or reach outside the turn (tasks, schedules, messages, subagents). They are
// not on the allowlist, so they ask like any unknown tool; the set exists only
// so the card can say what kind of tool it is.
var antigravityStateChangingTools = map[string]bool{
	"manage_task": true, "schedule": true, "send_message": true,
	"invoke_subagent": true, "define_subagent": true, "manage_subagents": true,
}

// AntigravityToolIsReadOnly reports whether name is on the read-only allowlist.
func AntigravityToolIsReadOnly(name string) bool {
	return antigravityReadOnlyTools[strings.ToLower(strings.TrimSpace(name))]
}

// MapAntigravityToolCall translates one agy toolCall (name + raw args) into
// the shared (claude-shaped tool name, tool input map) vocabulary. The hook
// matcher is "*", so EVERY agy tool reaches this function; the result decides
// the gate's treatment:
//
//   - Bash/Write/Edit/MultiEdit/NotebookEdit: gated as before.
//   - Read: allowlisted read-only tool, allowed without a card.
//   - "antigravity:<name>": anything else, asks (labelled unrecognised or
//     state-changing). A renamed or new tool therefore fails closed instead of
//     silently becoming ungated, which is how agy 1.5.1's write_file/edit_file
//     bypassed the old name-list matcher.
func MapAntigravityToolCall(name string, args json.RawMessage) (tool string, input map[string]any) {
	var raw map[string]any
	_ = json.Unmarshal(args, &raw) // best-effort; a non-object args value leaves raw nil, every field below empty

	switch strings.ToLower(strings.TrimSpace(name)) {
	case "run_command":
		cmd, _ := raw["CommandLine"].(string)
		return "Bash", map[string]any{"command": cmd}
	case "write_file", "write_to_file":
		return "Write", map[string]any{
			"file_path": antigravityFirstStringField(raw, antigravityPathArgKeys...),
			"content":   antigravityFirstStringField(raw, "FileContents", "Content", "content"),
		}
	case "edit_file", "replace_file_content", "sed_file":
		return "Edit", map[string]any{"file_path": antigravityFirstStringField(raw, antigravityPathArgKeys...)}
	case "multi_replace_file_content":
		return "MultiEdit", map[string]any{"file_path": antigravityFirstStringField(raw, antigravityPathArgKeys...)}
	case "notebook_edit":
		keys := append([]string{"notebook_path"}, antigravityPathArgKeys...)
		return "NotebookEdit", map[string]any{"notebook_path": antigravityFirstStringField(raw, keys...)}
	}
	if AntigravityToolIsReadOnly(name) {
		return "Read", map[string]any{"file_path": antigravityFirstStringField(raw, antigravityPathArgKeys...)}
	}
	kind := "unrecognised"
	if antigravityStateChangingTools[strings.ToLower(strings.TrimSpace(name))] {
		kind = "state-changing"
	}
	return antigravityOtherToolPrefix + name, map[string]any{"antigravity_tool": name, "kind": kind, "args": string(args)}
}

// antigravityOtherToolPreview is the card text for an "antigravity:<name>"
// tool: it states why the card exists so the user is never shown a bare blob.
func antigravityOtherToolPreview(p hookPayload) string {
	var in struct {
		Tool string `json:"antigravity_tool"`
		Kind string `json:"kind"`
		Args string `json:"args"`
	}
	_ = json.Unmarshal(p.ToolInput, &in)
	label := "Unrecognised Antigravity tool"
	if in.Kind == "state-changing" {
		label = "State-changing Antigravity tool"
	}
	s := fmt.Sprintf("%s '%s' (not known to be read-only; review this call once). Arguments: %s", label, in.Tool, in.Args)
	s = strings.TrimSpace(strings.ReplaceAll(s, "\n", " "))
	if rs := []rune(s); len(rs) > 300 {
		s = string(rs[:300]) + "..."
	}
	return s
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
