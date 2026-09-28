package sessiontrace

import (
	"os"
	"path/filepath"
	"testing"
)

// TestParseStitchesToolResults is the core: tool_use blocks become tool events,
// and a later user-role tool_result attaches its error status + latency to the
// call that produced it (matched by tool_use_id).
func TestParseStitchesToolResults(t *testing.T) {
	lines := []string{
		`{"type":"ai-title","title":"fix the retry race"}`,
		`{"type":"user","timestamp":"2026-06-25T10:00:00Z","message":{"content":"please fix the flaky test"}}`,
		`{"type":"assistant","timestamp":"2026-06-25T10:00:00.500Z","message":{"content":"I will inspect the failing package first."}}`,
		`{"type":"assistant","timestamp":"2026-06-25T10:00:01Z","message":{"content":[` +
			`{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"go test ./..."}},` +
			`{"type":"tool_use","id":"t2","name":"Edit","input":{"file_path":"/x/chat.go"}}]}}`,
		// tool results come back on a user-role message, keyed by tool_use_id.
		`{"type":"user","timestamp":"2026-06-25T10:00:03Z","message":{"content":[` +
			`{"type":"tool_result","tool_use_id":"t1","is_error":true},` +
			`{"type":"tool_result","tool_use_id":"t2","is_error":false}]}}`,
	}
	dir := t.TempDir()
	p := filepath.Join(dir, "s.jsonl")
	if err := os.WriteFile(p, []byte(join(lines)), 0o644); err != nil {
		t.Fatal(err)
	}

	tr, err := Parse(p, "s")
	if err != nil {
		t.Fatal(err)
	}
	if tr.Title != "fix the retry race" {
		t.Errorf("title = %q", tr.Title)
	}
	if tr.Prompts != 1 || tr.ToolCalls != 2 || tr.Errors != 1 {
		t.Errorf("counts: prompts=%d tools=%d errors=%d, want 1/2/1", tr.Prompts, tr.ToolCalls, tr.Errors)
	}
	if tr.ToolCounts["Bash"] != 1 || tr.ToolCounts["Edit"] != 1 {
		t.Errorf("tool counts = %v", tr.ToolCounts)
	}
	// 4 events: prompt, assistant message, Bash (errored, 2s), Edit (ok, 2s).
	if len(tr.Events) != 4 {
		t.Fatalf("events = %d, want 4", len(tr.Events))
	}
	if tr.Events[0].Kind != "prompt" || tr.Events[0].Detail != "please fix the flaky test" {
		t.Errorf("prompt event = %+v", tr.Events[0])
	}
	if tr.Events[1].Kind != "assistant" || tr.Events[1].Detail != "I will inspect the failing package first." {
		t.Errorf("assistant event = %+v", tr.Events[1])
	}
	bash := tr.Events[2]
	if bash.Tool != "Bash" || bash.Detail != "go test ./..." || !bash.ResultObserved || !bash.IsError || bash.DurMS != 2000 {
		t.Errorf("bash event = %+v, want Bash/'go test ./...'/error/2000ms", bash)
	}
	edit := tr.Events[3]
	if edit.Tool != "Edit" || edit.Detail != "/x/chat.go" || !edit.ResultObserved || edit.IsError {
		t.Errorf("edit event = %+v", edit)
	}
	if d := tr.Duration(); d.Seconds() != 3 {
		t.Errorf("duration = %v, want 3s", d)
	}
}

func TestParseEmptyOrMissing(t *testing.T) {
	if _, err := Parse(filepath.Join(t.TempDir(), "nope.jsonl"), "x"); err == nil {
		t.Error("missing file should error")
	}
}

func join(lines []string) string {
	out := ""
	for _, l := range lines {
		out += l + "\n"
	}
	return out
}
