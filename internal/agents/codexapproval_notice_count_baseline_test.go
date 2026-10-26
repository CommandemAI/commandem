package agents

// Regression controls added 2026-10-26 for the owner request to remove
// Full autonomy count notices while retaining approval actions and audit history.
// The fake provider executes one fixed private marker write only after the
// real approval handler accepts; no shell/model/provider/network action runs.
import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/interactionevents"
)

func TestCodexNoticeCountFixtureProcess(t *testing.T) {
	if os.Getenv("COMMANDEM_NOTICE_COUNT_RPC_FIXTURE") != "1" {
		return
	}
	root, mode := os.Getenv("COMMANDEM_NOTICE_COUNT_ROOT"), os.Getenv("COMMANDEM_NOTICE_COUNT_MODE")
	if !filepath.IsAbs(root) || filepath.Clean(root) != root || (mode != "allow" && mode != "deny" && mode != "unrelated") {
		os.Exit(20)
	}
	enc, dec := json.NewEncoder(os.Stdout), json.NewDecoder(os.Stdin)
	log := func(value string) {
		f, err := os.OpenFile(filepath.Join(root, "fixture.log"), os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
		if err != nil {
			os.Exit(21)
		}
		if _, err = fmt.Fprintln(f, value); err != nil {
			_ = f.Close()
			os.Exit(22)
		}
		if f.Close() != nil {
			os.Exit(23)
		}
	}
	send := func(value any) {
		if enc.Encode(value) != nil {
			os.Exit(24)
		}
	}
	note := func(method string, p any) { send(map[string]any{"method": method, "params": p}) }
	complete := func() {
		note("item/completed", map[string]any{"threadId": "owned-thread", "turnId": "turn", "item": map[string]any{"type": "agentMessage", "id": "answer", "text": "fixture-complete"}})
		note("turn/completed", map[string]any{"threadId": "owned-thread", "turn": map[string]string{"id": "turn", "status": "completed"}})
	}
	for {
		var m struct {
			ID     json.RawMessage
			Method string
			Params json.RawMessage
			Result struct{ Decision string }
			Error  *struct{ Code int }
		}
		if dec.Decode(&m) != nil {
			os.Exit(0)
		}
		response := func(v any) { send(map[string]any{"id": m.ID, "result": v}) }
		switch m.Method {
		case "initialize":
			response(map[string]any{"userAgent": "notice-fixture"})
		case "initialized":
		case "thread/start", "thread/resume":
			var p struct{ ApprovalPolicy, Sandbox, ApprovalsReviewer string }
			if json.Unmarshal(m.Params, &p) != nil {
				os.Exit(25)
			}
			policy, sandbox := "untrusted", "danger-full-access"
			if mode == "unrelated" {
				policy, sandbox = "on-request", "workspace-write"
			}
			if p.ApprovalPolicy != policy || p.Sandbox != sandbox || p.ApprovalsReviewer != "user" {
				os.Exit(26)
			}
			response(map[string]any{"thread": map[string]string{"id": "owned-thread"}})
		case "turn/start":
			var p struct {
				ThreadID      string
				Input         []struct{ Text string }
				SandboxPolicy struct{ Type string }
			}
			if json.Unmarshal(m.Params, &p) != nil || p.ThreadID != "owned-thread" || len(p.Input) != 1 || p.Input[0].Text != "fixture" {
				os.Exit(27)
			}
			want := "dangerFullAccess"
			if mode == "unrelated" {
				want = "workspaceWrite"
			}
			if p.SandboxPolicy.Type != want {
				os.Exit(28)
			}
			response(map[string]any{"turn": map[string]string{"id": "turn"}})
			log("request")
			if mode == "unrelated" {
				send(map[string]any{"id": 17, "method": "fixture/unsupportedInteraction", "params": map[string]any{"threadId": "owned-thread", "turnId": "turn"}})
			} else {
				send(map[string]any{"id": 17, "method": "item/commandExecution/requestApproval", "params": map[string]any{"threadId": "owned-thread", "turnId": "turn", "itemId": "tool", "command": "printf notice-fixture", "cwd": root}})
			}
		case "":
			if string(m.ID) != "17" {
				os.Exit(29)
			}
			if mode == "unrelated" {
				if m.Error == nil || m.Error.Code != -32601 {
					os.Exit(30)
				}
				log("unsupported_replied")
				complete()
				continue
			}
			if mode == "deny" {
				if m.Result.Decision != "decline" {
					os.Exit(31)
				}
				log("declined")
				complete()
				continue
			}
			if m.Result.Decision != "accept" {
				os.Exit(32)
			}
			log("accepted")
			note("item/started", map[string]any{"threadId": "owned-thread", "turnId": "turn", "item": map[string]any{"type": "commandExecution", "id": "tool", "command": "printf notice-fixture"}})
			if os.WriteFile(filepath.Join(root, "tool-executed"), []byte("one fixed fake tool body\n"), 0o600) != nil {
				os.Exit(33)
			}
			log("tool_executed")
			note("item/completed", map[string]any{"threadId": "owned-thread", "turnId": "turn", "item": map[string]any{"type": "commandExecution", "id": "tool", "status": "completed", "aggregatedOutput": "fixed fake tool body completed", "exitCode": 0}})
			complete()
		default:
			os.Exit(34)
		}
	}
}

type codexNoticeCountObserved struct {
	notices []string
	events  []ChatEvent
}

func codexNoticeCountBaseline(t *testing.T, mode string) codexNoticeCountObserved {
	t.Helper()
	home := t.TempDir()
	root := filepath.Join(home, "work")
	state := filepath.Join(home, "state")
	for _, p := range []string{root, state} {
		if err := os.Mkdir(p, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", home)
	t.Setenv("CODEX_HOME", filepath.Join(home, "codex-home"))
	t.Setenv("COMMANDEM_HOME", state)
	t.Setenv("POLARIS_HOME", state)
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_NOTICE_COUNT_ROOT", root)
	t.Setenv("COMMANDEM_NOTICE_COUNT_MODE", mode)
	t.Cleanup(interactionevents.FlushApprovalJournal)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	wrapper := filepath.Join(home, "codex")
	body := "#!/bin/sh\nCOMMANDEM_NOTICE_COUNT_RPC_FIXTURE=1 exec '" + strings.ReplaceAll(exe, "'", "'\\''") + "' -test.run=^TestCodexNoticeCountFixtureProcess$\n"
	if err = os.WriteFile(wrapper, []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CODEX_BIN", wrapper)
	if mode == "deny" {
		if err = os.WriteFile(filepath.Join(state, "policy.toml"), []byte("deny = [\"Bash(printf:*)\"]\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	opts := ChatOpts{WorkingDir: root, Project: "notice-fixture", Mode: "bypassPermissions", Autonomy: AutonomyFull, InteractiveApproval: true}
	if mode == "unrelated" {
		opts.Mode = "default"
		opts.Autonomy = AutonomyGuarded
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var observed codexNoticeCountObserved
	sid, err := runCodexApprovalTurn(ctx, opts, "owned-thread", "fixture", func(e ChatEvent) {
		observed.events = append(observed.events, e)
		if e.Event == "notice" {
			observed.notices = append(observed.notices, e.Text)
		}
	})
	if err != nil || sid != "owned-thread" {
		t.Fatalf("INSTRUMENT_INVALID: fake turn not complete: sid=%q error=%v", sid, err)
	}
	data, err := os.ReadFile(filepath.Join(root, "fixture.log"))
	if err != nil {
		t.Fatalf("INSTRUMENT_INVALID: no request delivery witness: %v", err)
	}
	want := "request\naccepted\ntool_executed\n"
	if mode == "deny" {
		want = "request\ndeclined\n"
	}
	if mode == "unrelated" {
		want = "request\nunsupported_replied\n"
	}
	if string(data) != want {
		t.Fatalf("INSTRUMENT_INVALID: fixture sequence %q want %q", data, want)
	}
	tool, toolResult, answer := 0, 0, 0
	for _, e := range observed.events {
		switch e.Event {
		case "confirm":
			t.Fatal("INSTRUMENT_INVALID: unexpectedly presented a card")
		case "tool":
			tool++
		case "tool_result":
			if e.ToolError {
				t.Fatal("INSTRUMENT_INVALID: fake tool failed")
			}
			toolResult++
		case "message":
			if e.Text == "fixture-complete" {
				answer++
			}
		}
	}
	wantTools := 0
	if mode == "allow" {
		wantTools = 1
	}
	if tool != wantTools || toolResult != wantTools || answer != 1 {
		t.Fatalf("INSTRUMENT_INVALID: delivered events tool=%d results=%d answer=%d", tool, toolResult, answer)
	}
	marker, readErr := os.ReadFile(filepath.Join(root, "tool-executed"))
	if mode == "allow" {
		if readErr != nil || string(marker) != "one fixed fake tool body\n" {
			t.Fatal("INSTRUMENT_INVALID: accepted fake tool did not execute")
		}
	} else if !os.IsNotExist(readErr) {
		t.Fatal("INSTRUMENT_INVALID: declined/unsupported fake tool executed")
	}
	interactionevents.FlushApprovalJournal()
	if mode != "unrelated" {
		evidence, stats := interactionevents.Read(filepath.Join(state, "interaction_go.jsonl"))
		if stats.Missing || stats.Unavailable || stats.Invalid != 0 || len(evidence) != 2 {
			t.Fatalf("INSTRUMENT_INVALID: audit unavailable: stats=%+v records=%d", stats, len(evidence))
		}
		a, b := evidence[0], evidence[1]
		outcome, surface := "allow", "full_autonomy"
		if mode == "deny" {
			outcome, surface = "deny", "policy"
		}
		if a.Stage != "requested" || a.Source != "provider" || a.Provider != "codex" || a.SessionID != "owned-thread" || b.Stage != "resolved" || b.Outcome != outcome || b.Source != "policy" || b.Surface != surface || b.Provider != "codex" || b.SessionID != "owned-thread" || a.ApprovalID == "" || a.ApprovalID != b.ApprovalID {
			t.Fatalf("INSTRUMENT_INVALID: action audit identity or semantics changed: %+v", evidence)
		}
	}
	return observed
}

func TestCodexFullAutonomyCountNoticeRemoved(t *testing.T) {
	got := codexNoticeCountBaseline(t, "allow")
	for _, n := range got.notices {
		if strings.Contains(n, "Full autonomy auto-approved") || strings.Contains(n, "Allowed this request by Full autonomy") {
			t.Fatalf("S3_CHAT_FULL_AUTO_COUNT_NOTICE_VISIBLE: %q", n)
		}
	}
}
func TestCodexFullAutonomyAuditAndToolExecutionRemain(t *testing.T) {
	_ = codexNoticeCountBaseline(t, "allow")
}
func TestCodexFullAutonomyPolicyDenyStillBlocksTool(t *testing.T) {
	_ = codexNoticeCountBaseline(t, "deny")
}
func TestCodexUnrelatedApprovalNoticeRemainsVisible(t *testing.T) {
	got := codexNoticeCountBaseline(t, "unrelated")
	want := "Codex requested unsupported interaction: fixture/unsupportedInteraction. No permission was granted."
	if len(got.notices) != 1 || got.notices[0] != want {
		t.Fatalf("UNRELATED_NOTICE_DROPPED: got=%q", got.notices)
	}
}
