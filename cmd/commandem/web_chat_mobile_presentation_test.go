package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
)

func TestWebSessionCodexRetainsReadableAndOpaqueReasoning(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	t.Setenv("CODEX_HOME", filepath.Join(home, "codex"))
	t.Setenv("COMMANDEM_REGISTRY_URL", "")
	t.Setenv("POLARIS_REGISTRY_URL", "")
	repo := filepath.Join(home, "project")
	if err := os.MkdirAll(repo, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: "mobile-grouping", WorkingDir: repo}); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(home, "codex", "sessions")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	meta, err := json.Marshal(map[string]any{"type": "session_meta", "payload": map[string]string{"id": "mobile-session", "cwd": repo}})
	if err != nil {
		t.Fatal(err)
	}
	data := string(meta) + "\n" + `{"type":"response_item","payload":{"type":"reasoning","summary":[{"text":"Synthetic summary"},{"text":"Synthetic summary"}]}}
{"type":"response_item","payload":{"type":"reasoning","summary":[],"encrypted_content":"synthetic-opaque-record"}}
{"type":"response_item","payload":{"type":"custom_tool_call","call_id":"tool-1","name":"synthetic_tool","input":"{}"}}
{"type":"response_item","payload":{"type":"custom_tool_call_output","call_id":"tool-1","output":"Synthetic output"}}
{"type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Visible synthetic answer"}]}}
`
	if err := os.WriteFile(filepath.Join(dir, "rollout-mobile-session.jsonl"), []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	s := newTestWebServer(t, func(c *webConfig) { c.AllowDispatch = false })
	w := webReq(t, s, http.MethodGet, "/api/session?project=mobile-grouping&id=mobile-session&provider=codex", "test-web-token", "")
	if w.Code != http.StatusOK {
		t.Fatalf("read-only session status = %d", w.Code)
	}
	var body webSessionMessagesResponse
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Messages) != 1 || body.Messages[0].Text != "Visible synthetic answer" {
		t.Fatalf("answer changed: %#v", body.Messages)
	}
	details := body.Messages[0].Details
	if len(details) != 3 || details[0].Kind != "thinking" || details[0].Text != "Synthetic summary" ||
		details[1].Kind != "thinking" || details[1].Text != "" ||
		details[2].Kind != "tool" || details[2].CorrelationID != "tool-1" || details[2].Output != "Synthetic output" {
		t.Fatalf("HTTP activity projection lost identity, empty reasoning or attached output: %#v", details)
	}
	missing := webReq(t, s, http.MethodGet, "/api/session?project=mobile-grouping&id=not-this-session&provider=codex", "test-web-token", "")
	if missing.Code != http.StatusNotFound {
		t.Fatalf("a missing session selected another transcript: status %d", missing.Code)
	}
}

func TestWebCodexSnapshotPropagatesActivityCountsAndTruncation(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CODEX_HOME", filepath.Join(home, "codex"))
	repo := filepath.Join(home, "project")
	dir := filepath.Join(home, "codex", "sessions")
	if err := os.MkdirAll(repo, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	writeRecord := func(kind string, payload map[string]any) {
		raw, err := json.Marshal(map[string]any{"type": kind, "payload": payload})
		if err != nil {
			t.Fatal(err)
		}
		b.Write(raw)
		b.WriteByte('\n')
	}
	writeRecord("session_meta", map[string]any{"id": "activity-counts", "cwd": repo})
	for i := 0; i < 120; i++ {
		writeRecord("response_item", map[string]any{"type": "reasoning", "summary": []any{}})
	}
	for i := 0; i < 130; i++ {
		marker := fmt.Sprintf("content-%03d", i)
		if i%2 == 0 {
			writeRecord("response_item", map[string]any{"type": "reasoning", "summary": []map[string]string{{"text": marker}}})
		} else {
			id := fmt.Sprintf("call-%03d", i)
			writeRecord("response_item", map[string]any{"type": "custom_tool_call", "call_id": id, "name": "synthetic_tool", "input": marker})
			writeRecord("response_item", map[string]any{"type": "custom_tool_call_output", "call_id": id, "output": "output-" + marker})
		}
	}
	writeRecord("response_item", map[string]any{"type": "message", "role": "assistant", "content": []map[string]string{{"type": "output_text", "text": "Synthetic answer"}}})
	if err := os.WriteFile(filepath.Join(dir, "rollout-activity-counts.jsonl"), []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	snapshot, err := webSnapshotFor("codex", repo, "activity-counts")
	if err != nil || len(snapshot.Messages) != 1 {
		t.Fatalf("snapshot admission messages=%d err=%v", len(snapshot.Messages), err)
	}
	if !snapshot.Truncated {
		t.Error("Codex reader truncation did not reach web snapshot")
	}
	message := snapshot.Messages[0]
	encoded, err := json.Marshal(message)
	if err != nil {
		t.Fatal(err)
	}
	var wire map[string]any
	if err := json.Unmarshal(encoded, &wire); err != nil {
		t.Fatal(err)
	}
	if wire["earlierSteps"] != float64(10) {
		t.Errorf("snapshot earlier count=%v want10", wire["earlierSteps"])
	}
	quiet, content := 0, 0
	for _, item := range wire["details"].([]any) {
		detail := item.(map[string]any)
		if detail["kind"] == "thinking" && detail["text"] == "" {
			quiet++
			if detail["stepCount"] != float64(120) {
				t.Errorf("unreadable reasoning count=%v want120", detail["stepCount"])
			}
		} else {
			content++
		}
	}
	if quiet != 1 || content != 120 {
		t.Errorf("separate counter/content window quiet=%d content=%d", quiet, content)
	}
	last := message.Details[len(message.Details)-1]
	if last.CorrelationID != "call-129" || last.Output != "output-content-129" {
		t.Error("snapshot lost newest retained tool/output")
	}
}

func mobileActivityHTTPFixture(t *testing.T, empty int, contentPerAnswer []int) (*webServer, string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	t.Setenv("CODEX_HOME", filepath.Join(home, "codex"))
	t.Setenv("COMMANDEM_REGISTRY_URL", "")
	t.Setenv("POLARIS_REGISTRY_URL", "")
	repo := filepath.Join(home, "project")
	dir := filepath.Join(home, "codex", "sessions")
	if err := os.MkdirAll(repo, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: "mobile-count-window", WorkingDir: repo}); err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	writeRecord := func(payload map[string]any) {
		raw, err := json.Marshal(map[string]any{"type": "response_item", "payload": payload})
		if err != nil {
			t.Fatal(err)
		}
		b.Write(raw)
		b.WriteByte('\n')
	}
	meta, err := json.Marshal(map[string]any{"type": "session_meta", "payload": map[string]any{"id": "http-count-window", "cwd": repo}})
	if err != nil {
		t.Fatal(err)
	}
	b.Write(meta)
	b.WriteByte('\n')
	for i := 0; i < empty; i++ {
		writeRecord(map[string]any{"type": "reasoning", "summary": []any{}})
	}
	for answer, content := range contentPerAnswer {
		for i := 0; i < content; i++ {
			id := fmt.Sprintf("answer-%d-call-%03d", answer, i)
			marker := fmt.Sprintf("content-%d-%03d", answer, i)
			writeRecord(map[string]any{"type": "custom_tool_call", "call_id": id, "name": "synthetic_tool", "input": marker})
			writeRecord(map[string]any{"type": "custom_tool_call_output", "call_id": id, "output": "output-" + marker})
		}
		writeRecord(map[string]any{"type": "message", "role": "assistant", "content": []map[string]string{{"type": "output_text", "text": fmt.Sprintf("Synthetic answer %d", answer)}}})
	}
	if err := os.WriteFile(filepath.Join(dir, "rollout-http-count-window.jsonl"), []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	return newTestWebServer(t, func(c *webConfig) { c.AllowDispatch = false }), "/api/session?project=mobile-count-window&id=http-count-window&provider=codex"
}

func TestWebSessionCodexContentWindowKeepsNewestAndCountsAllEarlier(t *testing.T) {
	s, route := mobileActivityHTTPFixture(t, 120, []int{130})
	w := webReq(t, s, http.MethodGet, route, "test-web-token", "")
	if w.Code != http.StatusOK {
		t.Fatalf("read-only session status=%d", w.Code)
	}
	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	messages := body["messages"].([]any)
	if len(messages) != 1 {
		t.Fatalf("message count=%d", len(messages))
	}
	message := messages[0].(map[string]any)
	if message["earlierSteps"] != float64(99) {
		t.Errorf("earlier count=%v want reader10+HTTP89=99", message["earlierSteps"])
	}
	if body["truncated"] != true {
		t.Error("HTTP activity loss not disclosed as truncated")
	}
	details := message["details"].([]any)
	if len(details) != 32 {
		t.Errorf("physical HTTP cap=%d want32", len(details))
	}
	quiet, tools := 0, 0
	for _, value := range details {
		detail := value.(map[string]any)
		if detail["kind"] == "thinking" && detail["text"] == "" {
			quiet++
			if detail["stepCount"] != float64(120) {
				t.Errorf("quiet count=%v want120", detail["stepCount"])
			}
		} else if detail["kind"] == "tool" {
			tools++
		}
	}
	if quiet != 1 || tools != 31 {
		t.Errorf("HTTP retained physical rows quiet=%d tools=%d", quiet, tools)
	}
	last := details[len(details)-1].(map[string]any)
	if last["correlationID"] != "answer-0-call-129" || last["output"] != "output-content-0-129" {
		t.Error("HTTP fold lost newest retained tool/output")
	}
	// A cached request must not accumulate EarlierSteps by mutating the snapshot.
	again := webReq(t, s, http.MethodGet, route, "test-web-token", "")
	if again.Code != http.StatusOK || string(again.Body.Bytes()) != string(w.Body.Bytes()) {
		t.Error("repeated read-only request changed/accumulated count")
	}
}

func TestWebSessionCodexGlobalBudgetCountsOmittedQuietLogicalSteps(t *testing.T) {
	s, route := mobileActivityHTTPFixture(t, 120, []int{0, 32, 32, 32, 32, 32, 32})
	w := webReq(t, s, http.MethodGet, route, "test-web-token", "")
	if w.Code != http.StatusOK {
		t.Fatalf("read-only session status=%d", w.Code)
	}
	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	messages := body["messages"].([]any)
	if len(messages) != 7 {
		t.Fatalf("messages=%d want7", len(messages))
	}
	oldest := messages[0].(map[string]any)
	if oldest["earlierSteps"] != float64(120) {
		t.Errorf("omitted quiet count=%v want120 not1", oldest["earlierSteps"])
	}
	if _, present := oldest["details"]; present {
		t.Error("zero global budget must have zero physical detail rows")
	}
	physical, logicalEarlier := 0, 0
	for _, value := range messages {
		message := value.(map[string]any)
		if details, ok := message["details"].([]any); ok {
			physical += len(details)
		}
		if count, ok := message["earlierSteps"].(float64); ok {
			logicalEarlier += int(count)
		}
	}
	if physical != 160 || logicalEarlier != 152 || physical+logicalEarlier != 312 {
		t.Errorf("logical conservation physical=%d earlier=%d want160+152=312", physical, logicalEarlier)
	}
	if body["truncated"] != true {
		t.Error("global HTTP detail omissions not disclosed")
	}
}
