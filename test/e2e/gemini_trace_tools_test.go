package e2e

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/providertrace"
)

func TestGeminiTraceArchivedOutputsThroughRealCLI(t *testing.T) {
	c := newCLI(t)
	cwd := c.gitRepo("gemini-trace")
	root := filepath.Join(c.home, ".gemini", "tmp", "fixture")
	path := filepath.Join(root, "chats", "session-fixture-owned.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(root, ".project_root")
	writeF(t, marker, cwd)
	body := fmt.Sprintf(`{"sessionId":"owned","projectHash":"%x","kind":"chat"}
{"id":"u1","timestamp":"2026-10-11T10:00:00Z","type":"user","content":"fixture prompt"}
{"id":"a1","timestamp":"2026-10-11T10:00:01Z","type":"gemini","content":"fixture reply","toolCalls":[{"id":"c1","name":"run_shell_command","args":{"command":"fixture command"},"status":"error","timestamp":"2026-10-11T10:00:02Z","result":[{"functionResponse":{"id":"c1","name":"run_shell_command","response":{"output":"fixture response; status unknown"}}}]}]}
`, sha256.Sum256([]byte(cwd)))
	writeF(t, path, body)
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	markerBefore, err := os.Stat(marker)
	if err != nil {
		t.Fatal(err)
	}
	response := `{"output":"fixture response; status unknown"}`

	// Trace comes first so the original message-only route is a direct RED
	// control before any saved run or Replay assertion can mask the cause.
	out, stderr, code := c.run("trace", "gemini-trace", "--agent", "gemini", "--session", "owned", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("saved Gemini Trace could not retain current append-record evidence: exit=%d stderr=%s", code, stderr)
	}
	var got struct {
		Trace providertrace.Trace `json:"trace"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatal(err)
	}
	if got.Trace.Identity.Provider != "gemini" || got.Trace.Identity.Profile != "default" || got.Trace.SessionID != "owned" {
		t.Fatalf("wrong Gemini archive owner: %s", out)
	}
	if len(got.Trace.Events) != 4 || got.Trace.Events[0].Kind != providertrace.EventPrompt || got.Trace.Events[0].Text != "fixture prompt" || got.Trace.Events[1].Kind != providertrace.EventAssistant || got.Trace.Events[1].Text != "fixture reply" || got.Trace.Events[2].Kind != providertrace.EventTool || got.Trace.Events[3].Kind != providertrace.EventToolResult {
		t.Fatalf("saved Gemini messages, call or response lost: %s", out)
	}
	call, result := got.Trace.Events[2], got.Trace.Events[3]
	if call.CallID != "c1" || call.Tool != "run_shell_command" || !strings.Contains(call.ToolDetail, "fixture command") || result.ResultOf != call.Sequence || result.CallID != "c1" || result.Text != response || call.IsError != nil || result.IsError != nil || call.DurationMS != nil || result.DurationMS != nil {
		t.Fatalf("saved Gemini response, exact join or unknown status changed: %s", out)
	}
	assertGeminiArchiveUnchanged(t, path, body, before)
	assertGeminiArchiveUnchanged(t, marker, cwd, markerBefore)
	out, stderr, code = c.run("trace", "gemini-trace", "--agent", "gemini", "--session", "owned")
	if code != 0 || stderr != "" || !strings.Contains(out, "fixture command") || !strings.Contains(out, "fixture response") || !strings.Contains(out, "status unknown") {
		t.Fatalf("Gemini text output=%s stderr=%s exit=%d", out, stderr, code)
	}

	// Only synthetic local run/receipt state is staged; Replay must follow
	// that explicit owner and use the real archive reader through the CLI.
	t.Setenv("HOME", c.home)
	t.Setenv("COMMANDEM_HOME", "")
	t.Setenv("GEMINI_CLI_HOME", "")
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	run := &agents.AgentRun{RunID: "gemini-saved", Project: "gemini-trace", Agent: "gemini", Account: "default", SessionID: "owned", Phase: agents.Done, EnqueuedAt: now, StartedAt: now, EndedAt: now}
	if err := store.PutRun(run); err != nil {
		t.Fatal(err)
	}
	if err := agents.AppendReceipt(agents.Receipt{RunID: run.RunID, Project: run.Project, Agent: run.Agent, Account: run.Account, SessionID: run.SessionID, Reason: "done", FinishedAt: now}); err != nil {
		t.Fatal(err)
	}
	out, stderr, code = c.run("replay", run.RunID, "--json")
	var replay struct {
		Trace  *providertrace.Trace `json:"transcript_trace"`
		Events []struct {
			ID, Source, Kind, Parent string
			Detail                   map[string]any
		} `json:"events"`
	}
	if code != 0 || stderr != "" || json.Unmarshal([]byte(out), &replay) != nil {
		t.Fatalf("Gemini Replay exit=%d stderr=%s output=%s", code, stderr, out)
	}
	if replay.Trace == nil || replay.Trace.Identity.Provider != "gemini" || replay.Trace.Identity.Profile != "default" || replay.Trace.SessionID != "owned" {
		t.Fatalf("Gemini Replay lost its saved owner: %s", out)
	}
	callID, calls := "", 0
	for _, event := range replay.Events {
		if event.Source == "transcript" && event.Kind == "tool" {
			callID = event.ID
			calls++
			if event.Detail["error"] != nil || event.Detail["duration_ms"] != nil {
				t.Fatalf("Gemini Replay invented call status/duration: %+v", event)
			}
		}
	}
	results := 0
	for _, event := range replay.Events {
		if event.Source != "transcript" || event.Kind != "tool_result" {
			continue
		}
		results++
		if callID == "" || event.Parent != callID || event.Detail["body"] != response || event.Detail["status"] != "unknown" || event.Detail["error"] != nil || event.Detail["duration_ms"] != nil || event.Detail["body_available"] != true || event.Detail["call_paired"] != true {
			t.Fatalf("Gemini Replay lost its body/join or inferred status: %+v", event)
		}
	}
	if calls != 1 || results != 1 {
		t.Fatalf("Gemini Replay calls=%d results=%d: %s", calls, results, out)
	}
	assertGeminiArchiveUnchanged(t, path, body, before)
	assertGeminiArchiveUnchanged(t, marker, cwd, markerBefore)
}

func assertGeminiArchiveUnchanged(t *testing.T, path, body string, before os.FileInfo) {
	t.Helper()
	afterBytes, err := os.ReadFile(path)
	if err != nil || string(afterBytes) != body {
		t.Fatalf("read-only Gemini command changed %s: %v", filepath.Base(path), err)
	}
	after, err := os.Stat(path)
	if err != nil || after.Mode() != before.Mode() || after.Size() != before.Size() || !after.ModTime().Equal(before.ModTime()) {
		t.Fatalf("read-only Gemini command changed archive metadata: before=%v after=%v err=%v", before, after, err)
	}
}
