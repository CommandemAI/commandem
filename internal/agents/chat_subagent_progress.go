package agents

import (
	"encoding/json"
	"fmt"
	"strings"
)

// mapTaskProgress turns claude's system/task_progress frame into a
// tool_progress event. Text is a one-line summary ("Running ls (2 tools,
// 1m 5s)"), Tool the sub-agent's latest tool, ToolID the Agent call it
// belongs to. A frame with no tool_use_id has no row to attach to.
func mapTaskProgress(raw []byte, ts string) []ChatEvent {
	var tp struct {
		ToolUseID   string `json:"tool_use_id"`
		Description string `json:"description"`
		LastTool    string `json:"last_tool_name"`
		Usage       struct {
			ToolUses   int `json:"tool_uses"`
			DurationMs int `json:"duration_ms"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(raw, &tp); err != nil || tp.ToolUseID == "" {
		return nil
	}
	desc := strings.TrimSpace(tp.Description)
	if r := []rune(desc); len(r) > 120 {
		desc = string(r[:120]) + "..."
	}
	var meta []string
	if n := tp.Usage.ToolUses; n > 0 {
		unit := "tools"
		if n == 1 {
			unit = "tool"
		}
		meta = append(meta, fmt.Sprintf("%d %s", n, unit))
	}
	if secs := tp.Usage.DurationMs / 1000; secs >= 60 {
		meta = append(meta, fmt.Sprintf("%dm %ds", secs/60, secs%60))
	} else if secs > 0 {
		meta = append(meta, fmt.Sprintf("%ds", secs))
	}
	text := desc
	if len(meta) > 0 {
		text += " (" + strings.Join(meta, ", ") + ")"
	}
	return []ChatEvent{{Event: "tool_progress", Ts: ts, ToolID: tp.ToolUseID, Tool: tp.LastTool, Text: text}}
}
