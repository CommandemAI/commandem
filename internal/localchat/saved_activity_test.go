package localchat

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSavedActivityPersistsSuccessfulToolEvents(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	wd := t.TempDir()
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		w.Header().Set("Content-Type", "text/event-stream")
		if requests == 1 {
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"reasoning\":\"Synthetic reasoning\",\"tool_calls\":[{\"index\":0,\"id\":\"saved-call\",\"function\":{\"name\":\"read_file\",\"arguments\":\"{}\"}}]}}]}\n\n")
		} else {
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Synthetic answer\"}}]}\n\n")
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer server.Close()
	var id string
	err := RunTurnEvents(t.Context(), TurnOpts{WorkingDir: wd, Prompt: "Synthetic prompt", Model: "synthetic", BaseURL: server.URL, SystemPrompt: "Synthetic system", HandleTool: func(context.Context, ToolCall) ToolResult { return ToolResult{Text: "Synthetic output"} }}, func(event Event) {
		if event.Event == "session" {
			id = event.Session
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if requests != 2 || id == "" {
		t.Fatal("synthetic treatment was not delivered")
	}
	history, err := ReadHistory(wd, id)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(history.Messages[len(history.Messages)-1])
	if err != nil {
		t.Fatal(err)
	}
	var saved struct {
		Details []struct{ Kind, CorrelationID, Text, Output string }
	}
	if err := json.Unmarshal(raw, &saved); err != nil {
		t.Fatal(err)
	}
	if len(saved.Details) != 2 || saved.Details[0].Kind != "thinking" || saved.Details[1].Kind != "tool" || saved.Details[1].CorrelationID != "saved-call" || saved.Details[1].Output != "Synthetic output" {
		t.Fatalf("successful activity not saved: %s", raw)
	}
}

func TestSavedActivityFailureDoesNotPublishAndLegacyShape(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	wd := t.TempDir()
	if err := Append(wd, "failure", "user", "existing prompt"); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "Synthetic refusal", http.StatusBadGateway)
	}))
	defer server.Close()
	err := RunTurnEvents(t.Context(), TurnOpts{WorkingDir: wd, ResumeID: "failure", Prompt: "Synthetic prompt", Model: "synthetic", BaseURL: server.URL, SystemPrompt: "Synthetic system"}, func(Event) {})
	if err == nil {
		t.Fatal("fake failure did not reach the turn")
	}
	history, err := ReadHistory(wd, "failure")
	if err != nil || len(history.Messages) != 1 {
		t.Fatalf("failed turn published activity: %#v %v", history, err)
	}
	raw, err := json.Marshal(history.Messages[0])
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"details", "earlierSteps", "activityTruncated"} {
		if strings.Contains(string(raw), key) {
			t.Fatalf("legacy row gained %s", key)
		}
	}
}
