package e2e

import (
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

func TestCodexTraceArchivedOutputsThroughRealCLI(t *testing.T) {
	c := newCLI(t)
	cwd := c.gitRepo("codex-trace")
	path := filepath.Join(c.home, ".codex", "sessions", "2026", "10", "10", "rollout-fixture-owned.jsonl")
	body := fmt.Sprintf(`{"type":"session_meta","payload":{"id":"owned","cwd":%q}}
{"type":"event_msg","payload":{"type":"user_message","message":"fixture prompt"}}
{"type":"response_item","payload":{"type":"custom_tool_call","call_id":"c1","name":"shell","input":"fixture input"}}
{"type":"response_item","payload":{"type":"custom_tool_call_output","call_id":"c1","output":"fixture output; no status inference"}}
{"type":"event_msg","payload":{"type":"agent_message","message":"fixture reply"}}
`, cwd)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	writeF(t, path, body)
	out, stderr, code := c.run("trace", "codex-trace", "--agent", "codex", "--session", "owned", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("exit=%d stderr=%s", code, stderr)
	}
	var got struct {
		Trace providertrace.Trace `json:"trace"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Trace.Events) != 4 || string(got.Trace.Events[2].Kind) != "tool_result" || got.Trace.Events[2].Text != "fixture output; no status inference" || got.Trace.Events[2].IsError != nil {
		t.Fatalf("lost output or invented status: %s", out)
	}
	if after, err := os.ReadFile(path); err != nil || string(after) != body {
		t.Fatal("read-only trace changed archive")
	}
	out, stderr, code = c.run("trace", "codex-trace", "--agent", "codex", "--session", "owned")
	if code != 0 || stderr != "" || (!strings.Contains(out, "fixture input") || !strings.Contains(out, "fixture output") || !strings.Contains(out, "status unknown")) {
		t.Fatalf("text output=%s stderr=%s exit=%d", out, stderr, code)
	}
	// Synthetic saved run/receipt only; the actual replay command must use
	// its receipt owner, load this archive and serialize the complete body.
	t.Setenv("HOME", c.home)
	t.Setenv("COMMANDEM_HOME", "")
	t.Setenv("CODEX_HOME", "")
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	run := &agents.AgentRun{RunID: "saved", Project: "codex-trace", Agent: "codex", Account: "default", SessionID: "owned", Phase: agents.Done, EnqueuedAt: now, StartedAt: now, EndedAt: now}
	if err := store.PutRun(run); err != nil {
		t.Fatal(err)
	}
	if err := agents.AppendReceipt(agents.Receipt{RunID: run.RunID, Project: run.Project, Agent: run.Agent, Account: run.Account, SessionID: run.SessionID, Reason: "done", FinishedAt: now}); err != nil {
		t.Fatal(err)
	}
	out, stderr, code = c.run("replay", "saved", "--json")
	var replay struct {
		Events []struct {
			ID, Kind, Parent string
			Detail           map[string]any
		} `json:"events"`
	}
	if code != 0 || stderr != "" || json.Unmarshal([]byte(out), &replay) != nil {
		t.Fatalf("replay exit=%d stderr=%s output=%s", code, stderr, out)
	}
	callID := ""
	for _, e := range replay.Events {
		if e.Kind == "tool" {
			callID = e.ID
		}
	}
	var results int
	for _, e := range replay.Events {
		if e.Kind != "tool_result" {
			continue
		}
		results++
		if callID == "" || e.Parent != callID || e.Detail["body"] != "fixture output; no status inference" || e.Detail["status"] != "unknown" || e.Detail["error"] != nil {
			t.Fatalf("replay body/join/status=%+v", e)
		}
	}
	if results != 1 {
		t.Fatalf("saved replay result lost: %s", out)
	}
	if after, err := os.ReadFile(path); err != nil || string(after) != body {
		t.Fatal("replay changed archive")
	}
}
