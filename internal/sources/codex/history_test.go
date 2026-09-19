package codex

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHistoryIdentityAndCodexHome(t *testing.T) {
	root := t.TempDir()
	t.Setenv("CODEX_HOME", root)
	dir := filepath.Join(root, "sessions", "2026", "09", "12")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	meta, _ := json.Marshal(map[string]any{"type": "session_meta", "payload": map[string]string{"id": "thread-1", "cwd": "/fixture/project"}})
	path := filepath.Join(dir, "rollout-date-thread-1.jsonl")
	data := string(meta) + `\n{"type":"event_msg","payload":{"type":"user_message","message":"older"}}`
	data = strings.ReplaceAll(data, `\n`, "\n")
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	if got, ok := SessionPath("/fixture/project", "thread-1"); !ok || got != path {
		t.Fatalf("SessionPath = %q, %v; want %q, true", got, ok, path)
	}
	if _, ok := SessionPath("/another/project", "thread-1"); ok {
		t.Fatal("SessionPath accepted a session from another project")
	}
	h, err := ReadHistory("/fixture/project", "thread-1")
	if err != nil || len(h.Messages) != 1 || h.Messages[0].Text != "older" {
		t.Fatalf("%+v %v", h, err)
	}
	for _, tc := range []struct{ cwd, id string }{{"/another/project", "thread-1"}, {"/fixture/project", "missing"}} {
		if _, err := ReadHistory(tc.cwd, tc.id); err == nil {
			t.Fatal("accepted a different session/project")
		}
	}
	// Read the newest tail, including files beyond the byte cap.
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.WriteString("\n" + strings.Repeat(" ", historyBytes) + "\n" + `{"type":"event_msg","payload":{"type":"agent_message","message":"newest"}}`)
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	h, err = ReadHistory("/fixture/project", "thread-1")
	if err != nil || !h.Truncated || len(h.Messages) != 1 || h.Messages[0].Text != "newest" {
		t.Fatalf("tail: %+v %v", h, err)
	}
}

func TestHistoryDeduplicatesAndBoundsDisplay(t *testing.T) {
	data := `{"type":"turn_context","payload":{"model":"gpt-6-astra","effort":"medium"}}
{"type":"event_msg","payload":{"type":"user_message","message":"hello"}}
{"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"hello"}]}}
{"type":"response_item","payload":{"type":"message","role":"developer","content":[{"type":"input_text","text":"hidden"}]}}
{"type":"response_item","payload":{"type":"reasoning","summary":[{"type":"summary_text","text":"Checking the failing path."}]}}
{"type":"response_item","payload":{"type":"custom_tool_call","id":"tool-1","call_id":"call-1","name":"shell","input":"go test ./..."}}
{"type":"response_item","payload":{"type":"custom_tool_call_output","call_id":"call-1","output":[{"type":"text","text":"ok"}]}}
{"type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"reply"}]}}
malformed
`
	h, err := readHistory(strings.NewReader(data))
	if err != nil || len(h.Messages) != 2 || h.Messages[1].Text != "reply" {
		t.Fatalf("%+v %v", h, err)
	}
	if h.Model != "gpt-6-astra" || h.Effort != "medium" {
		t.Fatalf("selection = %q/%q", h.Model, h.Effort)
	}
	if details := h.Messages[1].Details; len(details) != 2 ||
		details[0].Kind != "thinking" || details[0].Text != "Checking the failing path." ||
		details[1].Kind != "tool" || details[1].CorrelationID != "call-1" ||
		details[1].Output != "ok" {
		t.Fatalf("activity details = %+v", details)
	}
	var b strings.Builder
	for i := 0; i < historyRows+10; i++ {
		fmt.Fprintf(&b, "{\"type\":\"event_msg\",\"payload\":{\"type\":\"user_message\",\"message\":\"%d\"}}\n", i)
	}
	long, _ := json.Marshal(map[string]any{"type": "event_msg", "payload": map[string]string{"type": "agent_message", "message": strings.Repeat("界", historyTextRunes+1)}})
	b.Write(long)
	h, err = readHistory(strings.NewReader(b.String()))
	if err != nil || len(h.Messages) != historyRows || !h.Truncated || h.Messages[0].Text != "11" {
		t.Fatalf("bounds: count=%d truncated=%v err=%v", len(h.Messages), h.Truncated, err)
	}
	if !strings.HasSuffix(h.Messages[len(h.Messages)-1].Text, "[Message truncated for display]") {
		t.Fatal("missing truncation explanation")
	}
}
