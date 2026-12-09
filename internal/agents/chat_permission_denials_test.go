package agents

import (
	"os"
	"strings"
	"testing"
	"time"
)

// Mission m-7d8da19f task 2: result.permission_denials is claude's
// authoritative per-turn record of blocked tool calls
// ([{tool_name, tool_use_id, tool_input}]).

func resultEvents(raw string) []ChatEvent {
	return mapClaudeEvent([]byte(raw), time.Unix(0, 0))
}

func TestPermissionDenialsShowOneLinePerTurn(t *testing.T) {
	home, _ := os.UserHomeDir()
	evs := resultEvents(`{"type":"result","subtype":"success","is_error":false,"total_cost_usd":0.1,"permission_denials":[` +
		`{"tool_name":"Bash","tool_use_id":"t1","tool_input":{"command":"rm -rf /tmp/some/very/long/path/that/keeps/going/and/going/forever"}},` +
		`{"tool_name":"Write","tool_use_id":"t2","tool_input":{"file_path":"` + home + `/.ssh/id_ed25519","content":"x"}}]}`)
	if len(evs) != 2 || evs[0].Event != "message" || evs[0].Role != "system" || evs[1].Event != "result" {
		t.Fatalf("want a system note then the result, got %+v", evs)
	}
	got := evs[0].Text
	if !strings.HasPrefix(got, "Blocked this turn: Bash(rm -rf /tmp/some/very/long/path") || !strings.Contains(got, "...), Write(~/.ssh/id_ed25519)") {
		t.Fatalf("note = %q", got)
	}
	if strings.Contains(got, home) || strings.Contains(got, "\n") {
		t.Fatalf("note must use ~ and stay one line: %q", got)
	}
}

func TestPermissionDenialsMaskSecretsAndCap(t *testing.T) {
	// Built at run time so the secret scan does not flag the fixture.
	fakeKey := "sk-ant-" + "api03-abcdefghijklmnopqrstuvwxyz0123456789"
	evs := resultEvents(`{"type":"result","is_error":false,"permission_denials":[` +
		`{"tool_name":"Bash","tool_input":{"command":"curl -H 'Authorization: Bearer ` + fakeKey + `' x"}},` +
		`{"tool_name":"A","tool_input":{}},{"tool_name":"B","tool_input":{}},{"tool_name":"C","tool_input":{}},{"tool_name":"D","tool_input":{}},{"tool_name":"E","tool_input":{}},{"tool_name":"F","tool_input":{}}]}`)
	if len(evs) != 2 {
		t.Fatalf("events = %+v", evs)
	}
	if strings.Contains(evs[0].Text, "sk-ant-api03") {
		t.Fatalf("secret leaked: %q", evs[0].Text)
	}
	if !strings.Contains(evs[0].Text, "+2 more") {
		t.Fatalf("cap not applied: %q", evs[0].Text)
	}
}

func TestNoPermissionDenialsNoNote(t *testing.T) {
	for _, raw := range []string{
		`{"type":"result","is_error":false,"permission_denials":[]}`,
		`{"type":"result","is_error":false}`,
	} {
		if evs := resultEvents(raw); len(evs) != 1 || evs[0].Event != "result" {
			t.Fatalf("%s -> %+v", raw, evs)
		}
	}
}

func TestPermissionDenialsAlsoShownOnAnErrorResult(t *testing.T) {
	evs := resultEvents(`{"type":"result","is_error":true,"result":"boom","permission_denials":[{"tool_name":"Bash","tool_input":{"command":"ls"}}]}`)
	if len(evs) != 2 || evs[0].Role != "system" || evs[1].Event != "error" {
		t.Fatalf("events = %+v", evs)
	}
}
