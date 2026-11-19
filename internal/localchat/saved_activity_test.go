package localchat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/sessiongraph"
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

func TestSavedActivityBodyTooLargeRefusesWithoutUnreadableWrite(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	wd := t.TempDir()
	if err := Append(wd, "body-size", "user", "Synthetic existing prompt"); err != nil {
		t.Fatal(err)
	}
	path := sessionPath(wd, "body-size")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := "synthetic-private-body" + strings.Repeat("\u2028", historyRecordBytes/6)
	err = Append(wd, "body-size", "assistant", text)
	var sizeError *SavedMessageSizeError
	if !errors.As(err, &sizeError) || sizeError.MaxBytes != historyRecordBytes || sizeError.SerializedBytes <= historyRecordBytes {
		t.Fatalf("observable typed size refusal missing: %v", err)
	}
	if strings.Contains(err.Error(), "synthetic-private-body") || !strings.Contains(err.Error(), "serialized bytes including newline=") {
		t.Fatal("size diagnostic leaked content or omitted cause")
	}
	after, readErr := os.ReadFile(path)
	if readErr != nil || string(after) != string(before) {
		t.Fatal("refused body appended an unreadable or partial record")
	}
	history, readErr := ReadHistory(wd, "body-size")
	if readErr != nil || len(history.Messages) != 1 {
		t.Fatal("refused body made earlier history unreadable")
	}
}

func TestSavedActivityByteAdmissionKeepsQuietCounterAndNewestWholeCalls(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	wd := t.TempDir()
	details := []sessiongraph.ActivityDetail{{Kind: "thinking", StepCount: 120}}
	for i := range 3 {
		details = append(details, sessiongraph.ActivityDetail{Kind: "tool", CorrelationID: fmt.Sprint(i), Text: strings.Repeat("x", 500), Output: strings.Repeat("y", 500)})
	}
	if err := appendMessage(wd, "byte-window", Msg{Role: "assistant", Text: strings.Repeat("a", historyRecordBytes-2600), Details: details}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(sessionPath(wd, "byte-window"))
	if err != nil || len(raw) > historyRecordBytes {
		t.Fatal("admitted serialized record exceeds unchanged reader cap")
	}
	history, err := ReadHistory(wd, "byte-window")
	if err != nil || len(history.Messages) != 1 {
		t.Fatal("admitted saved record unreadable")
	}
	message := history.Messages[0]
	if !history.Truncated || !message.ActivityTruncated || message.EarlierSteps != 1 || len(message.Details) != 3 || message.Details[0].StepCount != 120 || message.Details[1].CorrelationID != "1" || message.Details[2].CorrelationID != "2" || message.Details[2].Output != strings.Repeat("y", 500) {
		t.Fatal("whole-record omission/quiet counter/newest exact output changed")
	}
	if len(details) != 4 || details[1].CorrelationID != "0" {
		t.Fatal("serialization changed the caller's original activity slice")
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
