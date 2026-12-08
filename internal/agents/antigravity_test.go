package agents

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/sandbox"
)

func TestAntigravityFullAccessNotice(t *testing.T) {
	var out bytes.Buffer
	err := ChatViaAgent(context.Background(), &antigravityAgent{}, ChatOpts{
		Project: "test", WorkingDir: t.TempDir(), Mode: "bypassPermissions",
	}, bytes.NewReader(nil), &out)
	if err != nil {
		t.Fatal(err)
	}
	if got := out.String(); !strings.Contains(got, "native bypass mode auto-approves all tools") ||
		!strings.Contains(got, "disables the terminal sandbox") || strings.Contains(got, "terminal sandbox enabled") {
		t.Fatalf("wrong full-access notice: %s", got)
	}
}

func TestAntigravityCommand(t *testing.T) {
	a, ok := LookupTurnAgent("antigravity")
	if !ok {
		t.Fatal("missing adapter")
	}
	cmd := a.Command(context.Background(), t.TempDir(), "exact-id", "hello", "account-model", "acceptEdits", "high")
	got := strings.Join(cmd.Args[1:], " ")
	for _, want := range []string{"--conversation exact-id", "--mode accept-edits", "--model account-model", "--effort high", "--sandbox", "--output-format stream-json", "-p hello"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %s: %s", want, got)
		}
	}
	if strings.Contains(got, "skip-permissions") || strings.Contains(got, "--continue") {
		t.Fatal(got)
	}
	if strings.Contains(got, "--new-project") {
		t.Fatalf("a resumed conversation must retain its native project: %s", got)
	}
	full := a.Command(context.Background(), "", "", "", "", "bypassPermissions", "")
	fullArgs := strings.Join(full.Args[1:], " ")
	if !strings.Contains(fullArgs, "--dangerously-skip-permissions") || !strings.Contains(fullArgs, "--new-project") || strings.Contains(fullArgs, "--sandbox") {
		t.Fatalf("new full-access chats must bind cwd as a native project and use bypass without sandbox: %s", fullArgs)
	}
}

func TestAntigravityStream(t *testing.T) {
	a := &antigravityAgent{}
	now := time.Now()
	events, sid := a.MapEvent([]byte(`{"event":"init","conversation_id":"saved"}`), now)
	if sid != "saved" || len(events) != 0 {
		t.Fatal(events, sid)
	}
	events, _ = a.MapEvent([]byte(`{"event":"step_update","step_update":{"conversation_id":"saved","step_type":"agent_response","text_delta":"hello"}}`), now)
	if len(events) != 1 || events[0].Event != "delta" || events[0].Text != "hello" {
		t.Fatal(events)
	}
	events, _ = a.MapEvent([]byte(`{"event":"step_update","step_update":{"conversation_id":"saved","step_index":4,"state":"DONE","step_type":"tool","tool_name":"run_command","tool_info":{"parameters":{"CommandLine":"echo hello"},"error":{"message":"permission denied"}}}}`), now)
	if len(events) != 2 || events[0].ToolID != events[1].ToolID || !events[1].ToolError {
		t.Fatal(events)
	}
	events, _ = a.MapEvent([]byte(`{"event":"result","result":{"conversation_id":"saved","status":"SUCCESS","response":"hello","usage":{"input_tokens":9999}}}`), now)
	if len(events) != 2 || events[0].Event != "message" || events[1].UsageReported == nil || *events[1].UsageReported || events[1].PromptTokens != 0 {
		t.Fatal(events)
	}
	for _, status := range []string{"ERROR", "CANCELED", "INTERRUPTED", "INVALID", "WAITING", "RUNNING", ""} {
		b, _ := json.Marshal(map[string]any{"event": "result", "result": map[string]string{"status": status}})
		events, _ = a.MapEvent(b, now)
		if len(events) != 1 || events[0].Event != "error" {
			t.Fatal(status, events)
		}
	}
}

func TestAntigravitySuccessfulPermissionDiagnostic(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "agy")
	script := "#!/bin/sh\nprintf '%s\\n' '{\"event\":\"init\",\"conversation_id\":\"exact-id\"}' '{\"event\":\"result\",\"result\":{\"conversation_id\":\"exact-id\",\"status\":\"SUCCESS\",\"response\":\"blocked\"}}'\nprintf '%s\\n' 'Permission denied: command requires approval' >&2\n"
	if err := os.WriteFile(bin, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_ANTIGRAVITY_BIN", bin)
	var events []ChatEvent
	sid, err := runAgentTurn(context.Background(), &antigravityAgent{}, ChatOpts{WorkingDir: dir, Project: "test", Mode: "default"}, "exact-id", "hi", func(e ChatEvent) { events = append(events, e) })
	if err != nil || sid != "exact-id" {
		t.Fatal(sid, err)
	}
	found := false
	for _, e := range events {
		if e.Event == "notice" && strings.Contains(e.Text, "Permission denied") {
			found = true
		}
	}
	if !found {
		t.Fatal(events)
	}
}

func TestAntigravityTurnUsesSelectedAccountHome(t *testing.T) {
	defaultHome, namedHome := t.TempDir(), t.TempDir()
	t.Setenv("HOME", defaultHome)
	t.Setenv("COMMANDEM_HOME", defaultHome)
	t.Setenv("COMMANDEM_SUPPORT_DIR", defaultHome)
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	temp, err := os.MkdirTemp("/tmp", "agy-home-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(temp) })
	t.Setenv("TMPDIR", temp)
	bin := filepath.Join(temp, "agy")
	var seen string // set per subtest inside the workspace, a sandbox writable root
	t.Setenv("COMMANDEM_ANTIGRAVITY_BIN", bin)
	const script = `#!/bin/sh
printf '%s' "$HOME" > "$FAKE_AGY_HOME_RECORD"
printf '%s\n' '{"event":"result","result":{"conversation_id":"fixture-id","status":"SUCCESS"}}'
`
	if err := os.WriteFile(bin, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	for _, route := range []struct {
		name, mode string
		watched    bool
	}{
		{"ordinary", "default", false},
		{"watched", "default", true},
		{"plan", "plan", true},
	} {
		for _, named := range []bool{false, true} {
			account, home, want := "default", "", defaultHome
			if named {
				account, home, want = "fixture-profile", namedHome, namedHome
			}
			t.Run(route.name+"/"+account, func(t *testing.T) {
				if route.watched && route.mode != "plan" && !sandbox.Available() {
					t.Skip("watched non-Plan turns require macOS seatbelt")
				}
				workdir := t.TempDir()
				seen = filepath.Join(workdir, "home")
				t.Setenv("FAKE_AGY_HOME_RECORD", seen)
				opts := ChatOpts{WorkingDir: workdir, Project: "fixture", Mode: route.mode,
					InteractiveApproval: route.watched, Account: account, AgentHome: home}
				if _, err := runAgentTurn(t.Context(), &antigravityAgent{}, opts, "fixture-id", "fixture", func(ChatEvent) {}); err != nil {
					t.Fatal(err)
				}
				got, err := os.ReadFile(seen)
				if err != nil || string(got) != want {
					t.Fatalf("child HOME = %q, want %q: %v", got, want, err)
				}
			})
		}
	}
}
