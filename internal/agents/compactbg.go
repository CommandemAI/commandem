package agents

import (
	"encoding/json"
	"regexp"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/squadron"
)

var reBashBgID = regexp.MustCompile(`(?i)running in background with ID:\s*([A-Za-z0-9_-]+)`)

// bgOutstandingLocked counts background tasks launched and not yet finished,
// dropping any older than bgMaxAge. Callers hold t.mu.
func (t *compactTracker) bgOutstandingLocked() int {
	cutoff := t.now().Add(-bgMaxAge)
	for id, at := range t.bg {
		if at.Before(cutoff) {
			delete(t.bg, id)
		}
	}
	return len(t.bg)
}

// ObserveRaw feeds one raw claude stream line. It tracks background launches
// and their terminal task-notifications, and the usage of the latest API call
// (the real context size). Sidechain lines (a sub-agent's own turns) are
// ignored. It never blocks.
func (t *compactTracker) ObserveRaw(raw []byte) {
	if t == nil || len(raw) == 0 {
		return
	}
	s := string(raw)
	if !strings.Contains(s, "run_in_background") && !strings.Contains(s, "task-notification") &&
		!strings.Contains(s, "running in background") && !strings.Contains(s, "Async agent launched") &&
		!strings.Contains(s, `"usage"`) {
		return
	}
	var head struct {
		Type            string `json:"type"`
		ParentToolUseID string `json:"parent_tool_use_id"`
		Message         struct {
			Content json.RawMessage `json:"content"`
			Usage   *struct {
				Input       int `json:"input_tokens"`
				CacheRead   int `json:"cache_read_input_tokens"`
				CacheCreate int `json:"cache_creation_input_tokens"`
			} `json:"usage"`
		} `json:"message"`
	}
	if json.Unmarshal(raw, &head) != nil || head.ParentToolUseID != "" {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if head.Type == "assistant" {
		if u := head.Message.Usage; u != nil {
			if n := u.Input + u.CacheRead + u.CacheCreate; n > 0 {
				t.lastCall = n
			}
		}
		var blocks []struct {
			Type  string          `json:"type"`
			ID    string          `json:"id"`
			Input json.RawMessage `json:"input"`
		}
		if json.Unmarshal(head.Message.Content, &blocks) == nil {
			for _, b := range blocks {
				if b.Type != "tool_use" || b.ID == "" {
					continue
				}
				var in struct {
					Background bool `json:"run_in_background"`
				}
				if json.Unmarshal(b.Input, &in) == nil && in.Background {
					if t.bg == nil {
						t.bg = map[string]time.Time{}
					}
					t.bg[b.ID] = t.now()
				}
			}
		}
		return
	}
	// Launch results name the task id; notifications finish the task.
	var blocks []struct {
		Type      string          `json:"type"`
		ToolUseID string          `json:"tool_use_id"`
		Content   json.RawMessage `json:"content"`
	}
	if json.Unmarshal(head.Message.Content, &blocks) == nil {
		for _, b := range blocks {
			if b.Type != "tool_result" {
				continue
			}
			if m := reBashBgID.FindStringSubmatch(bgResultText(b.Content)); m != nil {
				t.aliasLocked(m[1], b.ToolUseID)
			}
		}
	}
	for _, ev := range squadron.ParseClaudeSubagentEvents(raw) {
		switch ev.Kind {
		case squadron.SubagentLaunched:
			t.aliasLocked(ev.TaskID, ev.ToolUseID)
		case squadron.SubagentNotify:
			if !squadron.ClassifySubagent(ev).Terminal {
				continue
			}
			id := ev.ToolUseID
			if id == "" {
				id = t.bgAlias[ev.TaskID]
			}
			delete(t.bg, id)
		}
	}
}

func (t *compactTracker) aliasLocked(taskID, toolUseID string) {
	if taskID == "" || toolUseID == "" {
		return
	}
	if t.bgAlias == nil {
		t.bgAlias = map[string]string{}
	}
	t.bgAlias[taskID] = toolUseID
}

func bgResultText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var parts []struct {
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &parts) != nil {
		return ""
	}
	var b strings.Builder
	for _, p := range parts {
		b.WriteString(p.Text)
	}
	return b.String()
}
