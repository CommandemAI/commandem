package agents

import (
	"encoding/json"
	"testing"
)

func TestMapAntigravityToolCallRunCommand(t *testing.T) {
	tool, input := MapAntigravityToolCall("run_command", json.RawMessage(`{"CommandLine":"npm test","WaitMsBeforeAsync":5000,"toolSummary":"run tests"}`))
	if tool != "Bash" {
		t.Fatalf("tool = %q, want Bash", tool)
	}
	if input["command"] != "npm test" {
		t.Fatalf("command = %v, want %q", input["command"], "npm test")
	}
}

func TestMapAntigravityToolCallWriteToFile(t *testing.T) {
	tool, input := MapAntigravityToolCall("write_to_file", json.RawMessage(`{"Path":"README.md","FileContents":"hello"}`))
	if tool != "Write" {
		t.Fatalf("tool = %q, want Write", tool)
	}
	if input["file_path"] != "README.md" || input["content"] != "hello" {
		t.Fatalf("input = %+v", input)
	}
}

func TestMapAntigravityToolCallReplaceFileContent(t *testing.T) {
	tool, input := MapAntigravityToolCall("replace_file_content", json.RawMessage(`{"FilePath":"main.go"}`))
	if tool != "Edit" || input["file_path"] != "main.go" {
		t.Fatalf("tool=%q input=%+v", tool, input)
	}
}

func TestMapAntigravityToolCallUnknownToolStillGated(t *testing.T) {
	// An unrecognized tool must never silently resolve to an ungated shape --
	// it still maps to a visible, matchable (Write) tool rather than being
	// dropped or causing the caller to skip gating entirely.
	tool, input := MapAntigravityToolCall("some_future_tool", json.RawMessage(`{"weird":"shape"}`))
	if tool != "Write" {
		t.Fatalf("tool = %q, want a gated fallback", tool)
	}
	if input["file_path"] == "" {
		t.Fatalf("expected a non-empty descriptive file_path, got %+v", input)
	}
}

func TestMapAntigravityToolCallMalformedArgsDoesNotPanic(t *testing.T) {
	// args is not even a JSON object -- must degrade gracefully, never panic.
	tool, input := MapAntigravityToolCall("run_command", json.RawMessage(`"not an object"`))
	if tool != "Bash" {
		t.Fatalf("tool = %q, want Bash", tool)
	}
	if input["command"] != "" {
		t.Fatalf("command = %v, want empty", input["command"])
	}
}

func TestBuildAntigravityHookForwardRoundTrip(t *testing.T) {
	// Shape taken from the embedded hooks.json doc (docs/
	// antigravity-adapter-assessment.md's "External approval interfaces
	// reviewed 2026-10-26" probe) plus the common input fields it documents.
	native := []byte(`{
		"conversationId": "ec33ebf9-0cba-4100-8142-c61503f6c587",
		"workspacePaths": ["/path/to/workspace"],
		"transcriptPath": "/path/to/workspace/.gemini/antigravity/transcript.jsonl",
		"toolCall": {"name": "run_command", "args": {"CommandLine": "npm test"}},
		"stepIdx": 19
	}`)
	forward, ok := BuildAntigravityHookForward(native)
	if !ok {
		t.Fatalf("BuildAntigravityHookForward: ok=false")
	}
	var p hookPayload
	if err := json.Unmarshal(forward, &p); err != nil {
		t.Fatalf("forward payload did not decode as the shared hookPayload shape: %v", err)
	}
	if p.Cwd != "/path/to/workspace" {
		t.Errorf("cwd = %q", p.Cwd)
	}
	if p.ToolName != "Bash" {
		t.Errorf("tool_name = %q, want Bash", p.ToolName)
	}
	var input map[string]any
	_ = json.Unmarshal(p.ToolInput, &input)
	if input["command"] != "npm test" {
		t.Errorf("tool_input.command = %v", input["command"])
	}
	if p.ToolUseID == "" {
		t.Errorf("tool_use_id must be non-empty for correlation")
	}
}

func TestBuildAntigravityHookForwardMalformedFailsClosed(t *testing.T) {
	cases := [][]byte{
		[]byte(`not json`),
		[]byte(`{}`),                       // no toolCall.name
		[]byte(`{"toolCall":{"name":""}}`), // empty name
		[]byte(`{"toolCall":{"args":"missing name"}}`),
	}
	for _, c := range cases {
		if _, ok := BuildAntigravityHookForward(c); ok {
			t.Errorf("BuildAntigravityHookForward(%s) = ok, want a failure", c)
		}
	}
}

func TestIsEditShapedAntigravityTool(t *testing.T) {
	for _, tool := range []string{"Write", "Edit", "MultiEdit", "NotebookEdit"} {
		if !isEditShapedAntigravityTool(tool) {
			t.Errorf("isEditShapedAntigravityTool(%q) = false, want true", tool)
		}
	}
	for _, tool := range []string{"Bash", "Read", "Grep"} {
		if isEditShapedAntigravityTool(tool) {
			t.Errorf("isEditShapedAntigravityTool(%q) = true, want false", tool)
		}
	}
}
