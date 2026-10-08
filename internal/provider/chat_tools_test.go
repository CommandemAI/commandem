package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func toolDefinition(name string) map[string]any {
	return map[string]any{"type": "function", "function": map[string]any{
		"name":        name,
		"description": "fixture tool",
		"parameters":  map[string]any{"type": "object"},
	}}
}

func noopToolHandle(context.Context, ToolCall) ToolResult { return ToolResult{} }

func TestStreamToolChatValidation(t *testing.T) {
	defs := []map[string]any{toolDefinition("shell")}
	for _, tc := range []struct {
		name    string
		p       Profile
		opts    ToolOptions
		wantErr string
	}{
		{"invalid profile", Profile{Name: "fixture", Family: "bogus", BaseURL: "https://example.test"},
			ToolOptions{Definitions: defs, Handle: noopToolHandle}, "family must be"},
		{"missing handler", Profile{Name: "fixture", Family: "anthropic", BaseURL: "https://example.test", DefaultModel: "fixture"},
			ToolOptions{Definitions: defs}, "requires a handler and declarations"},
		{"missing definitions", Profile{Name: "fixture", Family: "anthropic", BaseURL: "https://example.test", DefaultModel: "fixture"},
			ToolOptions{Handle: noopToolHandle}, "requires a handler and declarations"},
		{"no default model", Profile{Name: "fixture", Family: "anthropic", BaseURL: "https://example.test"},
			ToolOptions{Definitions: defs, Handle: noopToolHandle}, "no default_model"},
		{"unsupported family", Profile{Name: "fixture", Family: "openai-compatible", BaseURL: "https://example.test", DefaultModel: "fixture"},
			ToolOptions{Definitions: defs, Handle: noopToolHandle}, "do not use the native protocol tool loop"},
		{"bad credential ref", Profile{Name: "fixture", Family: "anthropic", BaseURL: "https://example.test", DefaultModel: "fixture",
			CredentialRef: "COMMANDEM_PROVIDERCOV_UNSET"}, ToolOptions{Definitions: defs, Handle: noopToolHandle}, "credential environment variable is unset"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := StreamToolChat(context.Background(), tc.p, "", []ChatMessage{{Role: "user", Content: "hi"}}, tc.opts, nil)
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("err = %v, want containing %q", err, tc.wantErr)
			}
		})
	}
}

func TestNativeToolDefinitions(t *testing.T) {
	got, err := nativeToolDefinitions([]map[string]any{toolDefinition("shell")})
	if err != nil || len(got) != 1 || got[0].Name != "shell" || got[0].Description != "fixture tool" {
		t.Fatalf("nativeToolDefinitions = %+v, %v", got, err)
	}
	for _, tc := range []struct {
		name string
		raw  []map[string]any
	}{
		{"missing function", []map[string]any{{"type": "function"}}},
		{"missing name", []map[string]any{{"function": map[string]any{"parameters": map[string]any{}}}}},
		{"blank name", []map[string]any{{"function": map[string]any{"name": "  ", "parameters": map[string]any{}}}}},
		{"missing parameters", []map[string]any{{"function": map[string]any{"name": "shell"}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := nativeToolDefinitions(tc.raw); err == nil {
				t.Fatal("expected error")
			}
		})
	}
}

func TestAddUsage(t *testing.T) {
	var total StreamResult
	addUsage(&total, StreamResult{PromptTokens: 5, OutputTokens: 2, UsageReported: true})
	addUsage(&total, StreamResult{PromptTokens: 3, OutputTokens: 7})
	if total.PromptTokens != 8 || total.OutputTokens != 9 || !total.UsageReported {
		t.Fatalf("addUsage = %+v", total)
	}
}

func TestStreamAnthropicToolChatRoundTrip(t *testing.T) {
	t.Setenv("ANTHROPIC_TOOL_FIXTURE_KEY", "tool-fixture-secret")
	var requests []map[string]any
	var round int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		requests = append(requests, body)
		w.Header().Set("Content-Type", "text/event-stream")
		if atomic.AddInt32(&round, 1) == 1 {
			_, _ = w.Write([]byte("data: {\"type\":\"message_start\",\"message\":{\"usage\":{\"input_tokens\":10}}}\n\n"))
			_, _ = w.Write([]byte("data: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"tool_use\",\"id\":\"call-1\",\"name\":\"shell\"}}\n\n"))
			_, _ = w.Write([]byte("data: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"input_json_delta\",\"partial_json\":\"{\\\"cmd\\\":\\\"ls\\\"}\"}}\n\n"))
			_, _ = w.Write([]byte("data: {\"type\":\"content_block_delta\",\"index\":1,\"delta\":{\"type\":\"text_delta\",\"text\":\"Checking... \"}}\n\n"))
			_, _ = w.Write([]byte("data: {\"type\":\"message_delta\",\"usage\":{\"output_tokens\":4}}\n\n"))
			_, _ = w.Write([]byte("data: {\"type\":\"message_stop\"}\n\n"))
			return
		}
		_, _ = w.Write([]byte("data: {\"type\":\"message_start\",\"message\":{\"usage\":{\"input_tokens\":2}}}\n\n"))
		_, _ = w.Write([]byte("data: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"thinking_delta\",\"thinking\":\"think \"}}\n\n"))
		_, _ = w.Write([]byte("data: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"done\"}}\n\n"))
		_, _ = w.Write([]byte("data: {\"type\":\"message_delta\",\"usage\":{\"output_tokens\":1}}\n\n"))
		_, _ = w.Write([]byte("data: {\"type\":\"message_stop\"}\n\n"))
	}))
	defer srv.Close()

	p := Profile{Name: "anthropic", Family: "anthropic", BaseURL: srv.URL,
		CredentialRef: "ANTHROPIC_TOOL_FIXTURE_KEY", DefaultModel: "claude-fixture"}
	var handled []ToolCall
	opts := ToolOptions{
		Definitions: []map[string]any{toolDefinition("shell")},
		Handle: func(_ context.Context, call ToolCall) ToolResult {
			handled = append(handled, call)
			return ToolResult{Text: "ls output"}
		},
	}
	var deltas []StreamDelta
	result, err := StreamToolChat(context.Background(), p, "", []ChatMessage{{Role: "user", Content: "run ls"}}, opts,
		func(d StreamDelta) { deltas = append(deltas, d) })
	if err != nil {
		t.Fatal(err)
	}
	if len(requests) != 2 {
		t.Fatalf("requests = %d", len(requests))
	}
	firstTools, _ := requests[0]["tools"].([]any)
	toolSpec, _ := firstTools[0].(map[string]any)
	if len(firstTools) != 1 || toolSpec["name"] != "shell" || toolSpec["description"] != "fixture tool" {
		t.Fatalf("tool spec = %+v", firstTools)
	}
	if len(handled) != 1 || handled[0].ID != "call-1" || handled[0].Name != "shell" || handled[0].Arguments != `{"cmd":"ls"}` {
		t.Fatalf("handled = %+v", handled)
	}
	secondMessages, _ := requests[1]["messages"].([]any)
	if len(secondMessages) != 3 {
		t.Fatalf("round 2 messages = %+v", secondMessages)
	}
	assistant, _ := secondMessages[1].(map[string]any)
	if assistant["role"] != "assistant" {
		t.Fatalf("assistant message = %+v", assistant)
	}
	assistantBlocks, _ := assistant["content"].([]any)
	if len(assistantBlocks) != 2 {
		t.Fatalf("assistant blocks = %+v", assistantBlocks)
	}
	toolUseBlock, _ := assistantBlocks[1].(map[string]any)
	if toolUseBlock["type"] != "tool_use" || toolUseBlock["id"] != "call-1" || toolUseBlock["name"] != "shell" {
		t.Fatalf("tool_use block = %+v", toolUseBlock)
	}
	toolResultMsg, _ := secondMessages[2].(map[string]any)
	toolResultBlocks, _ := toolResultMsg["content"].([]any)
	resultBlock, _ := toolResultBlocks[0].(map[string]any)
	if resultBlock["type"] != "tool_result" || resultBlock["tool_use_id"] != "call-1" || resultBlock["content"] != "ls output" {
		t.Fatalf("tool_result block = %+v", resultBlock)
	}
	if result.Text != "Checking... done" || result.Thinking != "think" || result.PromptTokens != 12 || result.OutputTokens != 5 || !result.UsageReported {
		t.Fatalf("result = %+v", result)
	}
	if len(deltas) != 3 {
		t.Fatalf("deltas = %+v", deltas)
	}
}

func TestStreamAnthropicToolChatDirectReply(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\"hi\"}}\n\n"))
		_, _ = w.Write([]byte("data: {\"type\":\"message_stop\"}\n\n"))
	}))
	defer srv.Close()
	p := Profile{Name: "anthropic", Family: "anthropic", BaseURL: srv.URL, DefaultModel: "fixture"}
	handleCalled := false
	opts := ToolOptions{Definitions: []map[string]any{toolDefinition("shell")}, Handle: func(context.Context, ToolCall) ToolResult {
		handleCalled = true
		return ToolResult{}
	}}
	result, err := StreamToolChat(context.Background(), p, "", []ChatMessage{{Role: "user", Content: "hi"}}, opts, nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.Text != "hi" || handleCalled {
		t.Fatalf("result = %+v handleCalled=%v", result, handleCalled)
	}
}

func TestStreamAnthropicToolChatEmptyReplyErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"type\":\"message_stop\"}\n\n"))
	}))
	defer srv.Close()
	p := Profile{Name: "anthropic", Family: "anthropic", BaseURL: srv.URL, DefaultModel: "fixture"}
	opts := ToolOptions{Definitions: []map[string]any{toolDefinition("shell")}, Handle: noopToolHandle}
	_, err := StreamToolChat(context.Background(), p, "", []ChatMessage{{Role: "user", Content: "hi"}}, opts, nil)
	if err == nil || !strings.Contains(err.Error(), "empty chat response") {
		t.Fatalf("err = %v", err)
	}
}

func TestStreamAnthropicToolChatInvalidDeclarations(t *testing.T) {
	p := Profile{Name: "anthropic", Family: "anthropic", BaseURL: "https://example.test", DefaultModel: "fixture"}
	opts := ToolOptions{Definitions: []map[string]any{{"type": "function"}}, Handle: noopToolHandle}
	_, err := StreamToolChat(context.Background(), p, "", []ChatMessage{{Role: "user", Content: "hi"}}, opts, nil)
	if err == nil || !strings.Contains(err.Error(), "invalid API-profile tool declaration") {
		t.Fatalf("err = %v", err)
	}
}

func TestStreamAnthropicToolChatInvalidRole(t *testing.T) {
	p := Profile{Name: "anthropic", Family: "anthropic", BaseURL: "https://example.test", DefaultModel: "fixture"}
	opts := ToolOptions{Definitions: []map[string]any{toolDefinition("shell")}, Handle: noopToolHandle}
	_, err := StreamToolChat(context.Background(), p, "", []ChatMessage{{Role: "bogus", Content: "hi"}}, opts, nil)
	if err == nil || !strings.Contains(err.Error(), "cannot encode chat role") {
		t.Fatalf("err = %v", err)
	}
}

func TestStreamAnthropicToolChatStreamErrorRedaction(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"type\":\"error\",\"error\":{\"message\":\"tool-fixture-secret\"}}\n\n"))
	}))
	defer srv.Close()
	p := Profile{Name: "anthropic", Family: "anthropic", BaseURL: srv.URL, DefaultModel: "fixture"}
	opts := ToolOptions{Definitions: []map[string]any{toolDefinition("shell")}, Handle: noopToolHandle}
	_, err := StreamToolChat(context.Background(), p, "", []ChatMessage{{Role: "user", Content: "hi"}}, opts, nil)
	if err == nil || !strings.Contains(err.Error(), "reported an error") || strings.Contains(err.Error(), "tool-fixture-secret") {
		t.Fatalf("err = %v", err)
	}
}

func TestStreamAnthropicToolChatInvalidEvent(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: not-json\n\n"))
	}))
	defer srv.Close()
	p := Profile{Name: "anthropic", Family: "anthropic", BaseURL: srv.URL, DefaultModel: "fixture"}
	opts := ToolOptions{Definitions: []map[string]any{toolDefinition("shell")}, Handle: noopToolHandle}
	_, err := StreamToolChat(context.Background(), p, "", []ChatMessage{{Role: "user", Content: "hi"}}, opts, nil)
	if err == nil || !strings.Contains(err.Error(), "invalid Anthropic chat stream event") {
		t.Fatalf("err = %v", err)
	}
}

func TestStreamAnthropicToolChatRoundLimit(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"tool_use\",\"id\":\"call\",\"name\":\"shell\"}}\n\n"))
		_, _ = w.Write([]byte("data: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"input_json_delta\",\"partial_json\":\"{}\"}}\n\n"))
		_, _ = w.Write([]byte("data: {\"type\":\"message_stop\"}\n\n"))
	}))
	defer srv.Close()
	p := Profile{Name: "anthropic", Family: "anthropic", BaseURL: srv.URL, DefaultModel: "fixture"}
	calls := 0
	opts := ToolOptions{Definitions: []map[string]any{toolDefinition("shell")}, Handle: func(context.Context, ToolCall) ToolResult {
		calls++
		return ToolResult{Text: "ok"}
	}}
	_, err := StreamToolChat(context.Background(), p, "", []ChatMessage{{Role: "user", Content: "hi"}}, opts, nil)
	if err == nil || !strings.Contains(err.Error(), "12-round safety limit") {
		t.Fatalf("err = %v", err)
	}
	if calls != maxProfileToolRounds {
		t.Fatalf("calls = %d, want %d", calls, maxProfileToolRounds)
	}
}

func TestStreamAnthropicToolChatFallbackIDAndArgs(t *testing.T) {
	var round int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		if atomic.AddInt32(&round, 1) == 1 {
			_, _ = w.Write([]byte("data: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"tool_use\",\"name\":\"shell\"}}\n\n"))
			_, _ = w.Write([]byte("data: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"input_json_delta\",\"partial_json\":\"not-json\"}}\n\n"))
			_, _ = w.Write([]byte("data: {\"type\":\"message_stop\"}\n\n"))
			return
		}
		_, _ = w.Write([]byte("data: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\"done\"}}\n\n"))
		_, _ = w.Write([]byte("data: {\"type\":\"message_stop\"}\n\n"))
	}))
	defer srv.Close()
	p := Profile{Name: "anthropic", Family: "anthropic", BaseURL: srv.URL, DefaultModel: "fixture"}
	var handled ToolCall
	opts := ToolOptions{Definitions: []map[string]any{toolDefinition("shell")}, Handle: func(_ context.Context, call ToolCall) ToolResult {
		handled = call
		return ToolResult{Text: "ok"}
	}}
	result, err := StreamToolChat(context.Background(), p, "", []ChatMessage{{Role: "user", Content: "hi"}}, opts, nil)
	if err != nil {
		t.Fatal(err)
	}
	if handled.ID != "commandem-1-0" {
		t.Fatalf("handled.ID = %q", handled.ID)
	}
	if handled.Arguments != "not-json" {
		t.Fatalf("handled.Arguments = %q", handled.Arguments)
	}
	if result.Text != "done" {
		t.Fatalf("result = %+v", result)
	}
}

func TestStreamAnthropicToolChatDirectInput(t *testing.T) {
	var round int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		if atomic.AddInt32(&round, 1) == 1 {
			_, _ = w.Write([]byte("data: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"tool_use\",\"id\":\"call-2\",\"name\":\"shell\",\"input\":{\"direct\":true}}}\n\n"))
			_, _ = w.Write([]byte("data: {\"type\":\"message_stop\"}\n\n"))
			return
		}
		_, _ = w.Write([]byte("data: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\"done\"}}\n\n"))
		_, _ = w.Write([]byte("data: {\"type\":\"message_stop\"}\n\n"))
	}))
	defer srv.Close()
	p := Profile{Name: "anthropic", Family: "anthropic", BaseURL: srv.URL, DefaultModel: "fixture"}
	var handled ToolCall
	opts := ToolOptions{Definitions: []map[string]any{toolDefinition("shell")}, Handle: func(_ context.Context, call ToolCall) ToolResult {
		handled = call
		return ToolResult{Text: "ok"}
	}}
	if _, err := StreamToolChat(context.Background(), p, "", []ChatMessage{{Role: "user", Content: "hi"}}, opts, nil); err != nil {
		t.Fatal(err)
	}
	if handled.ID != "call-2" || handled.Arguments != `{"direct":true}` {
		t.Fatalf("handled = %+v", handled)
	}
}

func TestStreamAnthropicToolChatEmptyToolResultDefaults(t *testing.T) {
	var secondBody map[string]any
	var round int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		if atomic.AddInt32(&round, 1) == 1 {
			_, _ = w.Write([]byte("data: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"tool_use\",\"id\":\"call-1\",\"name\":\"shell\"}}\n\n"))
			_, _ = w.Write([]byte("data: {\"type\":\"message_stop\"}\n\n"))
			return
		}
		_ = json.NewDecoder(r.Body).Decode(&secondBody)
		_, _ = w.Write([]byte("data: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\"done\"}}\n\n"))
		_, _ = w.Write([]byte("data: {\"type\":\"message_stop\"}\n\n"))
	}))
	defer srv.Close()
	p := Profile{Name: "anthropic", Family: "anthropic", BaseURL: srv.URL, DefaultModel: "fixture"}
	opts := ToolOptions{Definitions: []map[string]any{toolDefinition("shell")}, Handle: noopToolHandle}
	if _, err := StreamToolChat(context.Background(), p, "", []ChatMessage{{Role: "user", Content: "hi"}}, opts, nil); err != nil {
		t.Fatal(err)
	}
	messages, _ := secondBody["messages"].([]any)
	if len(messages) == 0 {
		t.Fatalf("second request = %+v", secondBody)
	}
	results, _ := messages[len(messages)-1].(map[string]any)
	blocks, _ := results["content"].([]any)
	block, _ := blocks[0].(map[string]any)
	if block["content"] != "Tool returned no output." {
		t.Fatalf("tool result block = %+v", block)
	}
}

func TestStreamGeminiToolChatRoundTrip(t *testing.T) {
	var requests []map[string]any
	var round int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		requests = append(requests, body)
		w.Header().Set("Content-Type", "text/event-stream")
		if atomic.AddInt32(&round, 1) == 1 {
			_, _ = w.Write([]byte("data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"Thinking \",\"thought\":true},{\"functionCall\":{\"name\":\"shell\",\"args\":{\"cmd\":\"ls\"},\"id\":\"call-1\"},\"extra\":\"zzz\"}]}}],\"usageMetadata\":{\"promptTokenCount\":6,\"candidatesTokenCount\":2}}\n\n"))
			return
		}
		_, _ = w.Write([]byte("data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"done\"}]}}],\"usageMetadata\":{\"promptTokenCount\":1,\"candidatesTokenCount\":1}}\n\n"))
	}))
	defer srv.Close()

	p := Profile{Name: "gemini", Family: "gemini", BaseURL: srv.URL, DefaultModel: "models/gemini-fixture"}
	var handled []ToolCall
	opts := ToolOptions{
		Definitions: []map[string]any{toolDefinition("shell")},
		Handle: func(_ context.Context, call ToolCall) ToolResult {
			handled = append(handled, call)
			return ToolResult{Text: "ls output"}
		},
	}
	var deltas []StreamDelta
	result, err := StreamToolChat(context.Background(), p, "", []ChatMessage{{Role: "user", Content: "run ls"}}, opts,
		func(d StreamDelta) { deltas = append(deltas, d) })
	if err != nil {
		t.Fatal(err)
	}
	if len(requests) != 2 {
		t.Fatalf("requests = %d", len(requests))
	}
	if len(handled) != 1 || handled[0].ID != "call-1" || handled[0].Name != "shell" || handled[0].Arguments != `{"cmd":"ls"}` {
		t.Fatalf("handled = %+v", handled)
	}
	contents, _ := requests[1]["contents"].([]any)
	if len(contents) != 3 {
		t.Fatalf("round 2 contents = %+v", contents)
	}
	modelMsg, _ := contents[1].(map[string]any)
	if modelMsg["role"] != "model" {
		t.Fatalf("model message = %+v", modelMsg)
	}
	modelParts, _ := modelMsg["parts"].([]any)
	if len(modelParts) != 2 {
		t.Fatalf("model parts = %+v", modelParts)
	}
	secondPart, _ := modelParts[1].(map[string]any)
	if secondPart["extra"] != "zzz" {
		t.Fatalf("raw model part lost extra field: %+v", secondPart)
	}
	userMsg, _ := contents[2].(map[string]any)
	if userMsg["role"] != "user" {
		t.Fatalf("user message = %+v", userMsg)
	}
	userParts, _ := userMsg["parts"].([]any)
	responsePart, _ := userParts[0].(map[string]any)
	functionResponse, _ := responsePart["functionResponse"].(map[string]any)
	if functionResponse["id"] != "call-1" || functionResponse["name"] != "shell" {
		t.Fatalf("function response = %+v", functionResponse)
	}
	response, _ := functionResponse["response"].(map[string]any)
	if response["output"] != "ls output" {
		t.Fatalf("response = %+v", response)
	}
	if result.Text != "done" || result.Thinking != "Thinking" || result.PromptTokens != 7 || result.OutputTokens != 3 || !result.UsageReported {
		t.Fatalf("result = %+v", result)
	}
	if len(deltas) != 2 {
		t.Fatalf("deltas = %+v", deltas)
	}
}

func TestStreamGeminiToolChatDirectReply(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"hi\"}]}}]}\n\n"))
	}))
	defer srv.Close()
	p := Profile{Name: "gemini", Family: "gemini", BaseURL: srv.URL, DefaultModel: "fixture"}
	handleCalled := false
	opts := ToolOptions{Definitions: []map[string]any{toolDefinition("shell")}, Handle: func(context.Context, ToolCall) ToolResult {
		handleCalled = true
		return ToolResult{}
	}}
	result, err := StreamToolChat(context.Background(), p, "", []ChatMessage{{Role: "user", Content: "hi"}}, opts, nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.Text != "hi" || handleCalled {
		t.Fatalf("result = %+v handleCalled=%v", result, handleCalled)
	}
}

func TestStreamGeminiToolChatEmptyReplyErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"candidates\":[]}\n\n"))
	}))
	defer srv.Close()
	p := Profile{Name: "gemini", Family: "gemini", BaseURL: srv.URL, DefaultModel: "fixture"}
	opts := ToolOptions{Definitions: []map[string]any{toolDefinition("shell")}, Handle: noopToolHandle}
	_, err := StreamToolChat(context.Background(), p, "", []ChatMessage{{Role: "user", Content: "hi"}}, opts, nil)
	if err == nil || !strings.Contains(err.Error(), "empty chat response") {
		t.Fatalf("err = %v", err)
	}
}

func TestStreamGeminiToolChatInvalidDeclarations(t *testing.T) {
	p := Profile{Name: "gemini", Family: "gemini", BaseURL: "https://example.test", DefaultModel: "fixture"}
	opts := ToolOptions{Definitions: []map[string]any{{"type": "function"}}, Handle: noopToolHandle}
	_, err := StreamToolChat(context.Background(), p, "", []ChatMessage{{Role: "user", Content: "hi"}}, opts, nil)
	if err == nil || !strings.Contains(err.Error(), "invalid API-profile tool declaration") {
		t.Fatalf("err = %v", err)
	}
}

func TestStreamGeminiToolChatInvalidRole(t *testing.T) {
	p := Profile{Name: "gemini", Family: "gemini", BaseURL: "https://example.test", DefaultModel: "fixture"}
	opts := ToolOptions{Definitions: []map[string]any{toolDefinition("shell")}, Handle: noopToolHandle}
	_, err := StreamToolChat(context.Background(), p, "", []ChatMessage{{Role: "bogus", Content: "hi"}}, opts, nil)
	if err == nil || !strings.Contains(err.Error(), "cannot encode chat role") {
		t.Fatalf("err = %v", err)
	}
}

func TestStreamGeminiToolChatErrorPaths(t *testing.T) {
	for _, tc := range []struct {
		name, body, wantErr string
	}{
		{"invalid event", "not-json", "invalid Gemini chat stream event"},
		{"stream error field", "{\"error\":{\"message\":\"tool-fixture-secret\"}}", "reported an error"},
		{"invalid part", "{\"candidates\":[{\"content\":{\"parts\":[123]}}]}", "invalid Gemini content part"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = w.Write([]byte("data: " + tc.body + "\n\n"))
			}))
			defer srv.Close()
			p := Profile{Name: "gemini", Family: "gemini", BaseURL: srv.URL, DefaultModel: "fixture"}
			opts := ToolOptions{Definitions: []map[string]any{toolDefinition("shell")}, Handle: noopToolHandle}
			_, err := StreamToolChat(context.Background(), p, "", []ChatMessage{{Role: "user", Content: "hi"}}, opts, nil)
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) || strings.Contains(err.Error(), "tool-fixture-secret") {
				t.Fatalf("err = %v", err)
			}
		})
	}
}

func TestStreamGeminiToolChatRoundLimit(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"candidates\":[{\"content\":{\"parts\":[{\"functionCall\":{\"name\":\"shell\",\"args\":{},\"id\":\"call\"}}]}}]}\n\n"))
	}))
	defer srv.Close()
	p := Profile{Name: "gemini", Family: "gemini", BaseURL: srv.URL, DefaultModel: "fixture"}
	calls := 0
	opts := ToolOptions{Definitions: []map[string]any{toolDefinition("shell")}, Handle: func(context.Context, ToolCall) ToolResult {
		calls++
		return ToolResult{Text: "ok"}
	}}
	_, err := StreamToolChat(context.Background(), p, "", []ChatMessage{{Role: "user", Content: "hi"}}, opts, nil)
	if err == nil || !strings.Contains(err.Error(), "12-round safety limit") {
		t.Fatalf("err = %v", err)
	}
	if calls != maxProfileToolRounds {
		t.Fatalf("calls = %d, want %d", calls, maxProfileToolRounds)
	}
}

func TestStreamGeminiToolChatFallbackIDAndEmptyResult(t *testing.T) {
	var secondBody map[string]any
	var round int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		if atomic.AddInt32(&round, 1) == 1 {
			_, _ = w.Write([]byte("data: {\"candidates\":[{\"content\":{\"parts\":[{\"functionCall\":{\"name\":\"shell\",\"args\":{}}}]}}]}\n\n"))
			return
		}
		_ = json.NewDecoder(r.Body).Decode(&secondBody)
		_, _ = w.Write([]byte("data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"done\"}]}}]}\n\n"))
	}))
	defer srv.Close()
	p := Profile{Name: "gemini", Family: "gemini", BaseURL: srv.URL, DefaultModel: "fixture"}
	var handled ToolCall
	opts := ToolOptions{Definitions: []map[string]any{toolDefinition("shell")}, Handle: func(_ context.Context, call ToolCall) ToolResult {
		handled = call
		return ToolResult{}
	}}
	if _, err := StreamToolChat(context.Background(), p, "", []ChatMessage{{Role: "user", Content: "hi"}}, opts, nil); err != nil {
		t.Fatal(err)
	}
	if handled.ID != "commandem-1-0" {
		t.Fatalf("handled.ID = %q", handled.ID)
	}
	contents, _ := secondBody["contents"].([]any)
	userMsg, _ := contents[len(contents)-1].(map[string]any)
	parts, _ := userMsg["parts"].([]any)
	part, _ := parts[0].(map[string]any)
	functionResponse, _ := part["functionResponse"].(map[string]any)
	response, _ := functionResponse["response"].(map[string]any)
	if response["output"] != "Tool returned no output." {
		t.Fatalf("function response = %+v", functionResponse)
	}
}
