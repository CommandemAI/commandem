package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/providertrace"
)

func writeCodexTraceTools(t *testing.T, home, cwd, id, output string) {
	t.Helper()
	writeCodexAccountSession(t, home, cwd, id)
	path := filepath.Join(home, "sessions", "2026", "09", "21", "rollout-test-"+id+".jsonl")
	body := fmt.Sprintf(`{"type":"session_meta","payload":{"id":%q,"cwd":%q}}
{"timestamp":"2026-09-27T10:00:00Z","type":"event_msg","payload":{"type":"user_message","message":"inspect tools"}}
{"timestamp":"2026-09-27T10:00:00Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"inspect tools"}]}}
{"timestamp":"2026-09-27T10:00:01Z","type":"response_item","payload":{"type":"function_call","call_id":"call-1","name":"exec_command","arguments":"{\"cmd\":\"fixture\"}"}}
{"timestamp":"2026-09-27T10:00:02Z","type":"response_item","payload":{"type":"function_call_output","call_id":"call-1","output":%q}}
{"timestamp":"2026-09-27T10:00:03Z","type":"response_item","payload":{"type":"custom_tool_call","call_id":"call-2","name":"apply_patch","input":"synthetic patch"}}
{"timestamp":"2026-09-27T10:00:04Z","type":"response_item","payload":{"type":"custom_tool_call_output","call_id":"call-2","output":[{"type":"text","text":"patch receipt"}]}}
{"timestamp":"2026-09-27T10:00:05Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"checked"}]}}
{"timestamp":"2026-09-27T10:00:05Z","type":"event_msg","payload":{"type":"agent_message","message":"checked"}}
`, id, cwd, output)
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestTraceCodexSavedToolsAndBodiesFollowSelectedProfile(t *testing.T) {
	project, cwd := registerTraceFixture(t)
	named, err := agentaccount.Add("codex", "work")
	if err != nil {
		t.Fatal(err)
	}
	writeCodexTraceTools(t, filepath.Join(os.Getenv("HOME"), ".codex"), cwd, "same-tools", "default body; status unknown")
	writeCodexTraceTools(t, named.Home, cwd, "same-tools", "named body; status unknown")
	t.Setenv("CODEX_HOME", named.Home)
	for _, profile := range []string{"default", "work"} {
		code, output := execVerb(t, "trace", project, "--agent", "codex", "--account", profile, "--session", "same-tools", "--json")
		trace := decodeTraceOutput(t, code, output).Trace
		if len(trace.Events) != 6 || trace.Events[1].Kind != providertrace.EventTool || string(trace.Events[2].Kind) != "tool_result" || trace.Events[2].IsError != nil {
			t.Fatalf("saved tools/results lost or invented: %+v", trace)
		}
		want := "default body; status unknown"
		if profile == "work" {
			want = "named body; status unknown"
		}
		if trace.Identity.Profile != profile || trace.Events[2].Text != want || trace.Events[4].Text != "patch receipt" {
			t.Fatalf("wrong owner/body: %+v", trace)
		}
	}
}

func TestReplayCodexSavedBodyHasCallParentAndUnknownStatus(t *testing.T) {
	project, cwd := registerTraceFixture(t)
	writeCodexTraceTools(t, filepath.Join(os.Getenv("HOME"), ".codex"), cwd, "saved-tools", "output includes failed but status is unknown")
	snapshot := buildProviderReplay(t, project, "codex", "default", "saved-tools")
	var calls, results int
	for _, event := range snapshot.Events {
		if event.Source != "transcript" {
			continue
		}
		if event.Kind == "tool" {
			calls++
		}
		if event.Kind == "tool_result" {
			results++
			if event.Parent == "" || event.Detail["body_available"] != true || event.Detail["error"] != nil {
				t.Fatalf("untruthful result: %+v", event)
			}
		}
	}
	if calls != 2 || results != 2 {
		t.Fatalf("calls=%d results=%d; %+v", calls, results, snapshot)
	}
}
