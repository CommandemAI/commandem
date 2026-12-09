package agents

import (
	"strings"
	"testing"
	"time"
)

// A foreground Agent call can run for tens of minutes. claude reports its
// progress as system/task_progress (real CLI 2.1.322 sample, trimmed); the
// mapper used to drop every non-init system subtype, so the row showed only
// the start. It must surface a tool_progress event keyed by the Agent
// tool_use_id.
func TestMapClaudeEventSubagentTaskProgress(t *testing.T) {
	raw := []byte(`{"type":"system","subtype":"task_progress","task_id":"af99","tool_use_id":"toolu_01Ep","description":"Running ls /tmp | head -3","subagent_type":"general-purpose","usage":{"total_tokens":16113,"tool_uses":2,"duration_ms":65000},"last_tool_name":"Bash","session_id":"s1"}`)
	evs := mapClaudeEvent(raw, time.Unix(0, 0))
	if len(evs) != 1 {
		t.Fatalf("want 1 event, got %d: %+v", len(evs), evs)
	}
	e := evs[0]
	if e.Event != "tool_progress" || e.ToolID != "toolu_01Ep" || e.Tool != "Bash" {
		t.Fatalf("bad event: %+v", e)
	}
	for _, want := range []string{"Running ls /tmp | head -3", "2 tools", "1m 5s"} {
		if !strings.Contains(e.Text, want) {
			t.Errorf("text %q missing %q", e.Text, want)
		}
	}
	// Without a tool_use_id there is no row to attach to.
	if got := mapClaudeEvent([]byte(`{"type":"system","subtype":"task_progress","description":"x"}`), time.Unix(0, 0)); len(got) != 0 {
		t.Fatalf("progress without tool_use_id must be dropped, got %+v", got)
	}
}
