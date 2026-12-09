package agents

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// This process is the provider. A turn cannot produce OVERRIDE without a
// genuine turn/steer request; queued turn/start input is separately counted.
func TestCodexSteeringProviderFixture(t *testing.T) {
	if os.Getenv("COMMANDEM_CODEX_STEERING_FIXTURE") != "1" {
		return
	}
	scenario := os.Getenv("COMMANDEM_STEERING_SCENARIO")
	enc, dec := json.NewEncoder(os.Stdout), json.NewDecoder(os.Stdin)
	answer := "BASELINE"
	elicitations := 0
	decisionPending := false
	active := false
	send := func(v any) {
		if enc.Encode(v) != nil {
			os.Exit(2)
		}
	}
	note := func(method string, params any) { send(map[string]any{"method": method, "params": params}) }
	complete := func() {
		active = false
		note("item/completed", map[string]any{"threadId": "steering-thread", "turnId": "active", "item": map[string]string{"type": "agentMessage", "id": "answer", "text": answer}})
		note("turn/completed", map[string]any{"threadId": "steering-thread", "turn": map[string]string{"id": "active", "status": "completed"}})
	}
	for {
		var request struct {
			ID     json.RawMessage
			Method string
			Params json.RawMessage
		}
		if dec.Decode(&request) != nil {
			os.Exit(0)
		}
		f, err := os.OpenFile(os.Getenv("COMMANDEM_STEERING_TRACE"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
		if err != nil {
			os.Exit(3)
		}
		_ = json.NewEncoder(f).Encode(request)
		_ = f.Close()
		response := func(result any) { send(map[string]any{"id": request.ID, "result": result}) }
		switch request.Method {
		case "initialize":
			response(map[string]string{"userAgent": "local-steering-fixture"})
		case "initialized":
		case "thread/start", "thread/resume":
			response(map[string]any{"thread": map[string]string{"id": "steering-thread"}})
		case "turn/start":
			active = true
			var params struct{ Input []struct{ Text string } }
			_ = json.Unmarshal(request.Params, &params)
			response(map[string]any{"turn": map[string]string{"id": "active"}})
			if len(params.Input) != 1 {
				os.Exit(4)
			}
			if scenario == "subagent-progress" || scenario == "subagent-activity" {
				item := func(method, thread string, item map[string]any) {
					note(method, map[string]any{"threadId": thread, "turnId": "active", "item": item})
				}
				if scenario == "subagent-progress" {
					item("item/completed", "steering-thread", map[string]any{
						"id": "spawn", "type": "collabAgentToolCall", "tool": "spawnAgent", "status": "completed",
						"senderThreadId": "steering-thread", "receiverThreadIds": []string{"fixture-child"},
						"agentsStates": map[string]any{"fixture-child": map[string]string{"status": "running"}},
					})
				}
				item("item/completed", "steering-thread", map[string]any{
					"id": "activity", "type": "subAgentActivity", "kind": "started", "agentThreadId": "fixture-child",
				})
				item("item/started", "outside-thread", map[string]any{"id": "foreign", "type": "fileChange"})
				item("item/started", "fixture-child", map[string]any{"id": "child-tool", "type": "commandExecution", "command": "PRIVATE CHILD COMMAND"})
				if scenario == "subagent-progress" {
					item("item/completed", "steering-thread", map[string]any{
						"id": "wait", "type": "collabAgentToolCall", "tool": "wait", "status": "completed",
						"senderThreadId": "steering-thread", "receiverThreadIds": []string{},
						"agentsStates": map[string]any{"fixture-child": map[string]string{"status": "completed", "message": "PRIVATE CHILD RESULT"}},
					})
				}
				item("item/completed", "steering-thread", map[string]any{
					"id": "activity-done", "type": "subAgentActivity", "kind": "completed", "agentThreadId": "fixture-child",
				})
				complete()
				continue
			}
			if strings.HasPrefix(scenario, "compact-") {
				tokens := 900000
				if scenario == "compact-low" {
					tokens = 1000
				}
				note("thread/tokenUsage/updated", map[string]any{
					"threadId": "steering-thread", "turnId": "active",
					"tokenUsage": map[string]any{
						"last":  map[string]int{"inputTokens": tokens},
						"total": map[string]int{"inputTokens": 999999},
					},
				})
				note("thread/tokenUsage/updated", map[string]any{
					"threadId": "other-thread", "turnId": "active",
					"tokenUsage": map[string]any{"last": map[string]int{"inputTokens": 999999}},
				})
				if scenario == "compact-provider-already-did" {
					note("item/completed", map[string]any{
						"threadId": "steering-thread", "turnId": "active",
						"item": map[string]string{"type": "contextCompaction", "id": "provider-compaction"},
					})
				}
				complete()
				continue
			}
			if params.Input[0].Text != "BASELINE" {
				answer = params.Input[0].Text
				complete()
				continue
			}
			note("item/agentMessage/delta", map[string]string{"threadId": "steering-thread", "turnId": "active", "itemId": "answer", "delta": "READY"})
			if scenario == "complete-before-steer" {
				complete()
				continue
			}
			if scenario == "completion-first" {
				continue
			}
			send(map[string]any{"id": 77, "method": "item/commandExecution/requestApproval", "params": map[string]string{"threadId": "steering-thread", "turnId": "active", "itemId": "tool", "command": "git push origin fixture", "cwd": "/fixture"}})
		case "thread/compact/start":
			var params struct {
				ThreadID string `json:"threadId"`
			}
			if active || json.Unmarshal(request.Params, &params) != nil || params.ThreadID != "steering-thread" {
				os.Exit(7)
			}
			response(map[string]any{})
			note("item/completed", map[string]any{
				"threadId": "steering-thread", "turnId": "compaction",
				"item": map[string]string{"type": "contextCompaction", "id": "compaction-item"},
			})
			status := "completed"
			if scenario == "compact-failed" {
				status = "failed"
			}
			note("turn/completed", map[string]any{"threadId": "steering-thread", "turn": map[string]string{"id": "compaction", "status": status}})
		case "turn/steer":
			if !active {
				send(map[string]any{"id": request.ID, "error": map[string]any{"code": -32600, "message": "no active turn"}})
				continue
			}
			var params struct {
				ThreadID       string `json:"threadId"`
				ExpectedTurnID string `json:"expectedTurnId"`
				ClientID       string `json:"clientUserMessageId"`
				Input          []struct{ Text string }
			}
			_ = json.Unmarshal(request.Params, &params)
			want := map[string]string{"correction": "OVERRIDE", "second": "OVERRIDE2"}[params.ClientID]
			if params.ThreadID != "steering-thread" || params.ExpectedTurnID != "active" || want == "" || len(params.Input) != 1 || params.Input[0].Text != want {
				os.Exit(5)
			}
			switch scenario {
			case "reject":
				send(map[string]any{"id": request.ID, "error": map[string]any{"code": -32600, "message": "no active turn"}})
			case "disconnect":
				os.Exit(0)
			case "wrong-ack":
				response(map[string]string{"turnId": "foreign"})
			case "malformed-ack":
				response(map[string]any{"turnId": 42})
			case "timeout":
				// The provider read the correction but never confirms acceptance.
				// Exercise the production RPC deadline, not the harness deadline.
			case "stop":
				note("item/agentMessage/delta", map[string]string{"threadId": "steering-thread", "turnId": "active", "itemId": "answer", "delta": "STEER_WRITTEN"})
			case "completion-first":
				answer = "OVERRIDE"
				complete()
				response(map[string]string{"turnId": "active"})
			case "duplicate-ack":
				answer = "OVERRIDE"
				response(map[string]string{"turnId": "active"})
				response(map[string]string{"turnId": "active"})
			default:
				answer = want
				response(map[string]string{"turnId": "active"})
			}
		case "thread/increment_elicitation":
			elicitations++
			response(map[string]any{"paused": true})
		case "thread/decrement_elicitation":
			elicitations--
			response(map[string]any{"paused": elicitations > 0})
			if decisionPending && elicitations == 0 {
				complete()
				decisionPending = false
			}
		case "":
			if string(request.ID) == "77" {
				if elicitations == 0 {
					complete()
				} else {
					decisionPending = true
				}
			}
		default:
			os.Exit(6)
		}
	}
}

func codexSteeringFixture(t *testing.T, scenario string) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "state"))
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_STEERING_SCENARIO", scenario)
	trace := filepath.Join(home, "requests.jsonl")
	t.Setenv("COMMANDEM_STEERING_TRACE", trace)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, "codex-fixture")
	script := "#!/bin/sh\nCOMMANDEM_CODEX_STEERING_FIXTURE=1 exec '" + strings.ReplaceAll(exe, "'", "'\\''") + "' -test.run=^TestCodexSteeringProviderFixture$\n"
	if err := os.WriteFile(path, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CODEX_BIN", path)
	return trace
}

func runCodexSteeringProxy(t *testing.T, scenario string) ([]ChatEvent, string) {
	t.Helper()
	trace := codexSteeringFixture(t, scenario)
	limit := 5 * time.Second
	if scenario == "timeout" {
		limit = 25 * time.Second
	}
	ctx, cancel := context.WithTimeout(t.Context(), limit)
	defer cancel()
	input, writer := io.Pipe()
	output, receiver := io.Pipe()
	defer input.Close()
	defer writer.Close()
	defer output.Close()
	defer receiver.Close()
	done := make(chan error, 1)
	go func() {
		done <- ChatViaAgent(ctx, codexAgent{}, ChatOpts{Project: "steering-fixture", WorkingDir: t.TempDir(), Mode: "default", InteractiveApproval: true}, input, receiver)
		receiver.Close()
	}()
	var events []ChatEvent
	confirm := ""
	resolved := false
	decisionSent := false
	starts := 0
	results := 0
	accepts := 0
	scanner := bufio.NewScanner(output)
	for scanner.Scan() {
		var event ChatEvent
		if err := json.Unmarshal(scanner.Bytes(), &event); err != nil {
			t.Fatal(err)
		}
		events = append(events, event)
		write := func(line string) {
			if _, err := io.WriteString(writer, line+"\n"); err != nil {
				t.Fatal(err)
			}
		}
		if event.Event == "ready" {
			write(`{"text":"BASELINE"}`)
		}
		if event.Event == "delta" && event.Text == "READY" {
			starts++
			switch scenario {
			case "queue":
				write(`{"text":"OVERRIDE"}`)
				resolved = true
			case "privacy":
				write(`{"type":"steer","id":"correction","text":"token=AKIA` + strings.Repeat("7", 16) + `"}`)
			default:
				write(`{"type":"steer","id":"correction","text":"OVERRIDE"}`)
			}
			if scenario == "stop" {
				// RPC notifications can be backlogged while awaiting the reply;
				// prove the write at the receiving process, not from UI output.
				go func() {
					for ctx.Err() == nil {
						b, _ := os.ReadFile(trace)
						if strings.Contains(string(b), `"Method":"turn/steer"`) {
							_, _ = io.WriteString(writer, "{\"interrupt\":true}\n")
							return
						}
						time.Sleep(time.Millisecond)
					}
				}()
			}
		}
		if event.Event == "delta" && event.Text == "STEER_WRITTEN" {
			write(`{"interrupt":true}`)
		}
		if event.Event == "confirm" {
			confirm = event.ConfirmID
		}
		if event.Event == "accepted_mid_turn" || event.Event == "steer_failed" || (event.Event == "notice" && (strings.Contains(event.Text, "unsupported") || strings.Contains(event.Text, "queued"))) {
			resolved = true
		}
		if event.Event == "accepted_mid_turn" {
			accepts++
			if event.UserMessageID == "" || event.TurnID != "active" || event.Session != "steering-thread" {
				t.Errorf("ack identity missing: %+v", event)
			}
			if scenario == "multiple" && accepts == 1 {
				resolved = false
				write(`{"type":"steer","id":"second","text":"OVERRIDE2"}`)
			}
		}
		if confirm != "" && resolved && !decisionSent {
			decisionSent = true
			write(`{"confirm_id":"` + confirm + `","decision":"deny"}`)
		}
		if event.Event == "result" || event.Event == "error" {
			results++
			if (scenario != "reject" && scenario != "queue" && scenario != "complete-before-steer") || results == 2 {
				cancel()
				break
			}
		}
	}
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("proxy did not close")
	}
	if starts != 1 {
		t.Fatalf("active-turn fixture was not delivered: starts=%d events=%+v", starts, events)
	}
	b, _ := os.ReadFile(trace)
	return events, string(b)
}

func TestCodexSteeringFallbackAndAmbiguity(t *testing.T) {
	for _, scenario := range []string{"reject", "disconnect", "wrong-ack", "malformed-ack", "timeout", "stop", "privacy", "completion-first", "complete-before-steer", "duplicate-ack", "multiple", "queue"} {
		t.Run(scenario, func(t *testing.T) {
			events, trace := runCodexSteeringProxy(t, scenario)
			accepted, held, results, baseline, override := 0, 0, 0, 0, 0
			terminalSeen := false
			for _, event := range events {
				if event.Event == "accepted_mid_turn" {
					accepted++
					if terminalSeen {
						t.Fatal("acceptance published after terminal")
					}
				}
				if event.Event == "steer_failed" {
					held++
					if event.UserMessageID != "correction" {
						t.Fatal("wrong held message")
					}
				}
				if event.Event == "result" {
					results++
					terminalSeen = true
				}
				if event.Event == "message" && event.Text == "BASELINE" {
					baseline++
				}
				if event.Event == "message" && strings.HasPrefix(event.Text, "OVERRIDE") {
					override++
				}
			}
			starts := strings.Count(trace, `"Method":"turn/start"`)
			steers := strings.Count(trace, `"Method":"turn/steer"`)
			switch scenario {
			case "reject":
				if accepted != 0 || held != 0 || results != 2 || starts != 2 || steers != 1 || baseline != 1 || override != 1 {
					t.Fatalf("rejection not queued exactly once: %d %d %d %d %d %d %d", accepted, held, results, starts, steers, baseline, override)
				}
			case "queue", "complete-before-steer":
				maxSteers := 0
				if scenario == "complete-before-steer" {
					maxSteers = 1
				}
				if accepted != 0 || held != 0 || starts != 2 || steers > maxSteers || baseline != 1 || override != 1 {
					t.Fatalf("queue/no-write race lost ordering: %d %d %d %d %d %d", accepted, held, starts, steers, baseline, override)
				}
			case "privacy":
				if accepted != 0 || held != 1 || starts != 1 || steers != 0 || results != 1 || strings.Contains(trace, "AKIA") {
					t.Fatal("privacy failure leaked/sent or ended the active turn")
				}
			case "disconnect", "wrong-ack", "malformed-ack", "timeout", "stop":
				if accepted != 0 || held != 1 || starts != 1 || steers != 1 {
					t.Fatalf("ambiguous delivery replayed or falsely accepted: %d %d %d %d", accepted, held, starts, steers)
				}
			case "multiple":
				if accepted != 2 || starts != 1 || steers != 2 || results != 1 || override != 1 {
					t.Fatal("multiple corrections not delivered in one turn")
				}
			default:
				if accepted != 1 || starts != 1 || steers != 1 || results != 1 || held != 0 || override != 1 {
					t.Fatalf("ack/completion race: %d %d %d %d %d %d", accepted, starts, steers, results, held, override)
				}
			}
		})
	}
}

func TestCodexSteeringAcceptedInActiveTurn(t *testing.T) {
	events, trace := runCodexSteeringProxy(t, "accept")
	accepted, override, terminals := 0, 0, 0
	for _, e := range events {
		if e.Event == "accepted_mid_turn" {
			accepted++
		}
		if e.Event == "message" && e.Text == "OVERRIDE" {
			override++
		}
		if e.Event == "result" {
			terminals++
		}
	}
	if accepted != 1 || override != 1 || terminals != 1 || strings.Count(trace, `"Method":"turn/start"`) != 1 || strings.Count(trace, `"Method":"turn/steer"`) != 1 {
		t.Fatalf("steering was not delivered within the active turn: accepted=%d override=%d terminals=%d trace=%s", accepted, override, terminals, trace)
	}
}

func TestCodexSteeringCapabilityBoundary(t *testing.T) {
	for _, tc := range []struct {
		name   string
		opts   ChatOpts
		marker string
		want   bool
	}{
		{name: "watched", opts: ChatOpts{Mode: "default", InteractiveApproval: true}, want: true},
		{name: "old-client", opts: ChatOpts{Mode: "default"}},
		{name: "plan", opts: ChatOpts{Mode: "plan", InteractiveApproval: true}},
		// CORRECTED 2026-10-13 (owner report: "mid-turn steering isn't working
		// for codex"): full-auto now DOES get the watched transport + steer --
		// this case used to assert the bug (full-auto silently lost steering as
		// a side effect of CodexApprovalEnabled also gating "should a card ever
		// show", which AutonomyFull answers "no" to for an unrelated reason).
		// codexGuardedAllows' fullAuto branch (codexguarded.go) is what keeps
		// this from also reintroducing prompts; see TestCodexApprovalModeBoundary
		// and TestCodexGuardedAllowsFullAutoApprovesWithoutPrompting.
		{name: "full-auto", opts: ChatOpts{Mode: "bypassPermissions", Autonomy: AutonomyFull, InteractiveApproval: true}, want: true},
		{name: "bypass-standard-stays-unwatched", opts: ChatOpts{Mode: "bypassPermissions", Autonomy: AutonomyStandard, InteractiveApproval: true}},
		{name: "unattended", opts: ChatOpts{Mode: "default", InteractiveApproval: true, Unattended: true}},
		{name: "agent-marker", opts: ChatOpts{Mode: "default", InteractiveApproval: true}, marker: "1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("COMMANDEM_AGENT_RUN", tc.marker)
			t.Setenv("HOME", t.TempDir())
			t.Setenv("COMMANDEM_HOME", t.TempDir())
			var output bytes.Buffer
			if err := ChatViaAgent(t.Context(), codexAgent{}, tc.opts, strings.NewReader(""), &output); err != nil {
				t.Fatal(err)
			}
			var hello ChatEvent
			if err := json.NewDecoder(&output).Decode(&hello); err != nil {
				t.Fatal(err)
			}
			if strings.Contains(strings.Join(hello.Capabilities, ","), "steer") != tc.want {
				t.Fatalf("capability boundary: %+v", hello)
			}
		})
	}
}

func TestCodexSteeringEligibility(t *testing.T) {
	for _, line := range []string{`{"text":"task"}`, `{"type":"steer","text":"missing id"}`,
		`{"type":"steer","id":"id","text":"/compact"}`, `{"type":"steer","id":"id","text":"task","images":["image"]}`,
		`{"type":"steer","id":"id","text":"task","roadmap_ref":"p@m-id"}`, `{"type":"steer","id":"id","text":" "}`} {
		if _, ok := codexSteerMessage([]byte(line)); ok {
			t.Fatalf("ineligible input steered: %s", line)
		}
	}
	if _, ok := codexSteerMessage([]byte(`{"type":"steer","id":"id","text":"correction"}`)); !ok {
		t.Fatal("valid correction refused")
	}
}
