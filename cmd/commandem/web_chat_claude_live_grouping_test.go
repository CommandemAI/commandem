package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
)

// The shared kind sequence is synthetic. This exercises the actual live HTTP
// handler and pinned fake provider, not a claim about an owner's Claude stream.
func TestWebClaudeLiveGroupingShared17Wire(t *testing.T) {
	type detail struct {
		ID, Kind, Text, Title, Output string
	}
	var corpus struct {
		Cases []struct {
			ID       string
			Messages []struct{ Details []detail }
		}
	}
	data, err := os.ReadFile(filepath.Join("..", "..", "contract", "fixtures", "transcript_presentation", "v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &corpus); err != nil {
		t.Fatal(err)
	}
	var details []detail
	for _, scenario := range corpus.Cases {
		if scenario.ID == "real_http_17_detail_kind_sequence" {
			if len(scenario.Messages) != 1 {
				t.Fatal("shared seventeen-detail case must contain one message")
			}
			details = scenario.Messages[0].Details
		}
	}
	if len(details) != 17 {
		t.Fatalf("shared fixture was not delivered: got %d details", len(details))
	}

	const session = "synthetic-claude-shared-17"
	const narration = "Synthetic narration before shared activity"
	const answer = "Synthetic final answer after shared activity"
	var blocks, outputs []map[string]any
	var wantKinds, wantThinking []string
	wantOrder := []string{"message:" + narration}
	var resultOrder []string
	wantCalls, wantOutputs := map[string]detail{}, map[string]string{}
	for _, item := range details {
		wantKinds = append(wantKinds, item.Kind)
		switch item.Kind {
		case "thinking":
			if item.Text == "" {
				t.Fatal("this live-route fixture covers readable reasoning only")
			}
			wantThinking = append(wantThinking, item.Text)
			wantOrder = append(wantOrder, "thinking:"+item.Text)
			blocks = append(blocks, map[string]any{"type": "thinking", "thinking": item.Text})
		case "tool":
			id := "synthetic-call-" + item.ID
			if _, exists := wantCalls[id]; exists {
				t.Fatal("duplicate synthetic call identity")
			}
			wantCalls[id], wantOutputs[id] = item, item.Output
			wantOrder = append(wantOrder, "tool:"+id)
			resultOrder = append(resultOrder, "tool_result:"+id)
			blocks = append(blocks, map[string]any{
				"type": "tool_use", "id": id, "name": item.Title,
				"input": map[string]string{"synthetic_input": item.Text},
			})
			outputs = append(outputs, map[string]any{
				"type": "tool_result", "tool_use_id": id, "content": item.Output,
			})
		default:
			t.Fatalf("unexpected shared fixture kind %q", item.Kind)
		}
	}
	if len(wantThinking) != 10 || len(wantCalls) != 7 {
		t.Fatalf("shared fixture shape changed: thinking=%d calls=%d", len(wantThinking), len(wantCalls))
	}
	wantOrder = append(wantOrder, resultOrder...)
	wantOrder = append(wantOrder, "message:"+answer, "result")
	message := func(role string, content any) map[string]any {
		return map[string]any{"type": role, "message": map[string]any{"role": role, "content": content}}
	}
	frames := []map[string]any{
		{"type": "system", "subtype": "init", "session_id": session, "model": "synthetic-claude", "slash_commands": []string{}},
		message("assistant", []map[string]string{{"type": "text", "text": narration}}),
		message("assistant", blocks),
		message("user", outputs),
		message("assistant", []map[string]string{{"type": "text", "text": answer}}),
		{"type": "result", "subtype": "success", "is_error": false, "total_cost_usd": 0,
			"result": answer, "stop_reason": "end_turn", "session_id": session},
	}
	var lines []string
	for _, frame := range frames {
		raw, err := json.Marshal(frame)
		if err != nil {
			t.Fatal(err)
		}
		lines = append(lines, string(raw))
	}

	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_REGISTRY_URL", "")
	t.Setenv("POLARIS_REGISTRY_URL", "")
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, ".claude"))
	repo := filepath.Join(home, "synthetic-project")
	if err := os.MkdirAll(repo, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: "synthetic-shared-live", WorkingDir: repo}); err != nil {
		t.Fatal(err)
	}
	witness := filepath.Join(home, "fake-invocations")
	t.Setenv("COMMANDEM_CLAUDE_GROUPING_WITNESS", witness)
	const delimiter = "CLAUDE_SYNTHETIC_GROUPING_EOF"
	payload := strings.Join(lines, "\n")
	if strings.Contains(payload, delimiter) {
		t.Fatal("synthetic payload conflicts with fixed fake script delimiter")
	}
	script := `#!/bin/sh
IFS= read -r turn || exit 9
case "$turn" in
  *'"type":"user"'*) ;;
  *) printf '%s\n' 'expected structured synthetic user envelope' >&2; exit 9 ;;
esac
printf 'invoked\n' >> "$COMMANDEM_CLAUDE_GROUPING_WITNESS" || exit 10
cat <<'` + delimiter + "'\n" + payload + "\n" + delimiter + "\n"
	bin := filepath.Join(home, "claude-synthetic")
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	// The explicit override is essential: a PATH fake could lose to the real
	// installed CLI and turn a hermetic transport test into a paid request.
	t.Setenv("COMMANDEM_CLAUDE_BIN", bin)
	srv := newTestWebServer(t)
	w := webReq(t, srv, http.MethodPost, "/api/chat", "test-web-token",
		`{"project":"synthetic-shared-live","agent":"claude","message":"Synthetic request","idempotency_key":"synthetic-shared-live-17"}`)
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "application/x-ndjson" {
		t.Fatalf("synthetic route status/content-type = %d/%q", w.Code, w.Header().Get("Content-Type"))
	}
	invocations, err := os.ReadFile(witness)
	if err != nil {
		t.Fatal(err)
	}
	if string(invocations) != "invoked\n" {
		t.Fatalf("expected exactly one owned fake invocation, got %q", invocations)
	}

	events := parseNDJSONEvents(t, w.Body.String())
	var kinds, thinking, texts, order []string
	calls, results := map[string]int{}, map[string]string{}
	sessions, terminals := 0, 0
	terminalSeen := false
	for _, event := range events {
		switch event.Event {
		case "error":
			t.Errorf("unexpected synthetic-route error: %s", event.Message)
		case "session":
			sessions++
			if event.Session != session {
				t.Errorf("session = %q, want synthetic session", event.Session)
			}
		case "thinking", "tool", "tool_result", "message":
			if terminalSeen && (event.Event != "message" || event.Role == "assistant") {
				t.Error("activity or assistant text appeared after the terminal result")
			}
			switch event.Event {
			case "thinking":
				kinds = append(kinds, "thinking")
				thinking = append(thinking, event.Text)
				order = append(order, "thinking:"+event.Text)
			case "tool":
				kinds = append(kinds, "tool")
				order = append(order, "tool:"+event.ToolID)
				calls[event.ToolID]++
				want, ok := wantCalls[event.ToolID]
				if !ok || event.Tool != want.Title || !strings.Contains(event.ToolInput, want.Text) {
					t.Errorf("unexpected synthetic call identity/input: %q/%q", event.ToolID, event.Tool)
				}
			case "tool_result":
				order = append(order, "tool_result:"+event.ToolID)
				if _, exists := results[event.ToolID]; exists {
					t.Errorf("duplicate result for %q", event.ToolID)
				}
				results[event.ToolID] = event.Text
				if event.ToolError {
					t.Errorf("synthetic result unexpectedly failed: %q", event.ToolID)
				}
			case "message":
				if event.Role == "assistant" {
					texts = append(texts, event.Text)
					order = append(order, "message:"+event.Text)
				}
			}
		case "result":
			terminals++
			terminalSeen = true
			order = append(order, "result")
			if event.Session != session || event.CostUSD != 0 {
				t.Errorf("terminal session/cost = %q/%v", event.Session, event.CostUSD)
			}
		}
	}
	if !reflect.DeepEqual(kinds, wantKinds) || !reflect.DeepEqual(thinking, wantThinking) {
		t.Errorf("shared ordered activity delivery changed: kinds=%v thinking=%v", kinds, thinking)
	}
	if len(calls) != 7 || !reflect.DeepEqual(results, wantOutputs) {
		t.Errorf("shared call/result delivery changed: calls=%v results=%v", calls, results)
	}
	for id := range wantCalls {
		if calls[id] != 1 {
			t.Errorf("call %q count = %d, want one", id, calls[id])
		}
	}
	if !reflect.DeepEqual(texts, []string{narration, answer}) || sessions != 1 || terminals != 1 {
		t.Errorf("narration/answer/session/terminal = %q/%d/%d", texts, sessions, terminals)
	}
	if !reflect.DeepEqual(order, wantOrder) {
		t.Errorf("actual synthetic wire order = %v, want %v", order, wantOrder)
	}

	// Preserve the actual received event objects for an external production
	// web-reducer bridge; never reconstruct its input from the scripted frames.
	var wire []json.RawMessage
	for _, line := range strings.Split(strings.TrimSpace(w.Body.String()), "\n") {
		if strings.TrimSpace(line) != "" {
			wire = append(wire, json.RawMessage(line))
		}
	}
	encoded, err := json.Marshal(wire)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("CLAUDE_SHARED_WIRE_JSON:%s", encoded)
}
