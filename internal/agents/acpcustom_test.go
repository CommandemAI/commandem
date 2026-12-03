package agents

import (
	"context"
	"encoding/json"
	"errors"
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/acpagent"
	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/interactionevents"
	"github.com/CommandemAI/commandem/internal/policy"
	"github.com/CommandemAI/commandem/internal/sandbox"
)

const copilotCredentialCanary = "fixture-copilot-credential-canary"

// TestCustomACPFixture is a generic, hypothetical ACP CLI -- proof the engine
// in acpengine.go is not secretly Gemini-shaped. It is re-exec'd as a
// subprocess by customACPFixture below (the same "spawn the test binary
// itself" trick geminiacp_test.go's TestGeminiACPFixture uses), so it never
// runs under `go test` directly.
func TestCustomACPFixture(t *testing.T) {
	if os.Getenv("COMMANDEM_CUSTOM_ACP_FIXTURE") != "1" {
		return
	}
	expectResume := os.Getenv("COMMANDEM_CUSTOM_ACP_EXPECT_RESUME")
	enc := json.NewEncoder(os.Stdout)
	dec := json.NewDecoder(os.Stdin)
	var imageTrace *json.Encoder
	if path := os.Getenv("COMMANDEM_CUSTOM_ACP_IMAGE_TRACE"); path != "" {
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0600)
		if err != nil {
			os.Exit(20)
		}
		imageTrace = json.NewEncoder(f)
	}
	var promptID json.RawMessage
	prompts := 0
	for {
		var msg acpRPC
		if dec.Decode(&msg) != nil {
			os.Exit(0)
		}
		if imageTrace != nil && imageTrace.Encode(msg) != nil {
			os.Exit(21)
		}
		send := func(v any) {
			if enc.Encode(v) != nil {
				os.Exit(2)
			}
		}
		response := func(id json.RawMessage, result any) {
			send(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
		}
		update := func(session string, u any) {
			send(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{"sessionId": session, "update": u}})
		}
		switch msg.Method {
		case "initialize":
			caps := map[string]any{"loadSession": os.Getenv("COMMANDEM_CUSTOM_ACP_NO_LOAD") == ""}
			if image := os.Getenv("COMMANDEM_CUSTOM_ACP_IMAGE_CAPABILITY"); image != "" {
				caps["promptCapabilities"] = map[string]bool{"image": image == "true"}
			}
			response(msg.ID, map[string]any{"protocolVersion": 1, "agentCapabilities": caps, "agentInfo": map[string]string{"name": "fixture", "version": "1"}})
		case "session/new":
			if expectedHome := os.Getenv("COMMANDEM_CUSTOM_ACP_COPILOT_CATALOG_HOME"); expectedHome != "" &&
				(os.Getenv("COPILOT_HOME") != expectedHome || os.Getenv(agentaccount.CopilotTokenEnv) != copilotCredentialCanary ||
					os.Getenv("GH_TOKEN") != "" || os.Getenv("GITHUB_TOKEN") != "") {
				os.Exit(13)
			}
			result := map[string]any{"sessionId": "custom-owned"}
			if catalog := os.Getenv("COMMANDEM_CUSTOM_ACP_CATALOG"); catalog != "" {
				cwd, err := os.Getwd()
				var params struct{ Cwd string }
				if err != nil || json.Unmarshal(msg.Params, &params) != nil {
					os.Exit(10)
				}
				real, err := filepath.EvalSymlinks(params.Cwd)
				if err != nil || real != cwd || !strings.HasPrefix(filepath.Base(cwd), "commandem-acp-models-") {
					os.Exit(11)
				}
				result["models"] = json.RawMessage(catalog)
			}
			response(msg.ID, result)
		case "session/load":
			if os.Getenv("COMMANDEM_CUSTOM_ACP_NO_LOAD") == "1" {
				os.Exit(7)
			}
			var p struct{ SessionID string }
			_ = json.Unmarshal(msg.Params, &p)
			if expectResume != "" && p.SessionID != expectResume {
				os.Exit(6)
			}
			if os.Getenv("COMMANDEM_CUSTOM_ACP_REPLAY") == "1" {
				update("different-session", map[string]any{"sessionUpdate": "user_message_chunk", "content": map[string]string{"type": "text", "text": "foreign"}})
				update(p.SessionID, map[string]any{"sessionUpdate": "user_message_chunk", "timestamp": "2026-11-17T12:00:00Z", "content": map[string]string{"type": "text", "text": "saved question"}})
				update(p.SessionID, map[string]any{"sessionUpdate": "agent_message_chunk", "messageId": "answer", "content": map[string]string{"type": "text", "text": "saved "}})
				update(p.SessionID, map[string]any{"sessionUpdate": "agent_message_chunk", "messageId": "answer", "content": map[string]string{"type": "text", "text": "answer"}})
			}
			response(msg.ID, map[string]any{})
		case "session/prompt":
			if imageTrace != nil {
				response(msg.ID, map[string]any{"stopReason": "end_turn"})
				continue
			}
			prompts++
			if os.Getenv("COMMANDEM_CUSTOM_ACP_ONE_PEER") == "1" && strings.Contains(string(msg.Params), "second turn") && prompts != 2 {
				os.Exit(8)
			}
			promptID = append(json.RawMessage(nil), msg.ID...)
			var p struct{ SessionID string }
			_ = json.Unmarshal(msg.Params, &p)
			update(p.SessionID, map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]string{"type": "text", "text": "hello from fixture"}})
			if result := os.Getenv("COMMANDEM_CUSTOM_ACP_USAGE_RESULT"); result != "" {
				update(p.SessionID, map[string]any{"sessionUpdate": "usage_update", "used": 77, "size": 100})
				response(promptID, json.RawMessage(result))
				continue
			}
			if expectedHome := os.Getenv("COMMANDEM_CUSTOM_ACP_COPILOT_HOME"); expectedHome != "" {
				if os.Getenv("COPILOT_HOME") != expectedHome || os.Getenv(agentaccount.CopilotTokenEnv) != copilotCredentialCanary ||
					os.Getenv("GH_TOKEN") != "" || os.Getenv("GITHUB_TOKEN") != "" {
					os.Exit(12)
				}
				update(p.SessionID, map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]string{
					"type": "text", "text": "named account environment delivered: " + os.Getenv(agentaccount.CopilotTokenEnv),
				}})
				_, _ = os.Stderr.WriteString("fixture stderr: " + os.Getenv(agentaccount.CopilotTokenEnv) + "\n")
				detail := "fixture RPC error: "
				if os.Getenv("COMMANDEM_CUSTOM_ACP_COPILOT_REJECT_TOKEN") == "1" {
					detail = "HTTP 401 Unauthorized: Bad credentials "
				}
				send(map[string]any{"jsonrpc": "2.0", "id": promptID, "error": map[string]any{
					"code": -32000, "message": detail + os.Getenv(agentaccount.CopilotTokenEnv),
				}})
				continue
			}
			if os.Getenv("COMMANDEM_CUSTOM_ACP_STOP") != "" && prompts == 1 {
				continue
			}
			title := os.Getenv("COMMANDEM_CUSTOM_ACP_TOOL_TITLE")
			if title == "" {
				title = "rm -rf /tmp/fixture-target"
			}
			kind := os.Getenv("COMMANDEM_CUSTOM_ACP_TOOL_KIND")
			if kind == "" {
				kind = "execute"
			}
			send(map[string]any{
				"jsonrpc": "2.0", "id": 9, "method": "session/request_permission",
				"params": map[string]any{
					"sessionId": p.SessionID,
					"toolCall":  map[string]any{"toolCallId": "call-1", "title": title, "kind": kind, "status": "pending"},
					"options": []any{
						map[string]string{"optionId": "go", "name": "Allow", "kind": "allow_once"},
						map[string]string{"optionId": "no", "name": "Reject", "kind": "reject_once"},
					},
				},
			})
		case "session/cancel":
			if os.Getenv("COMMANDEM_CUSTOM_ACP_STOP") == "ack" {
				response(promptID, map[string]string{"stopReason": "cancelled"})
			}
		case "":
			if string(msg.ID) != "9" || len(promptID) == 0 {
				os.Exit(4)
			}
			var permission struct {
				Outcome struct {
					Outcome  string `json:"outcome"`
					OptionID string `json:"optionId"`
				} `json:"outcome"`
			}
			_ = json.Unmarshal(msg.Result, &permission)
			decision := permission.Outcome.OptionID
			if permission.Outcome.Outcome == "cancelled" {
				decision = "cancelled"
			}
			update("custom-owned", map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "call-1", "title": "rm -rf /tmp/fixture-target", "kind": "execute", "status": "completed", "content": []any{map[string]any{"type": "content", "content": map[string]string{"type": "text", "text": "decision=" + decision}}}})
			update("custom-owned", map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]string{"type": "text", "text": "turn complete"}})
			response(promptID, map[string]any{"stopReason": "end_turn", "usage": map[string]int{"inputTokens": 11, "outputTokens": 3}})
			promptID = nil
		default:
			os.Exit(5)
		}
	}
}

// customACPFixture registers a "fixture" acpagent.Profile whose command is a
// shell wrapper that re-execs TestCustomACPFixture, and isolates HOME/
// COMMANDEM_HOME exactly like geminiacp_test.go's geminiACPFixture.
func customACPFixture(t *testing.T, sandboxMode string) acpagent.Profile {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "commandem"))
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Cleanup(interactionevents.FlushApprovalJournal)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	wrapper := filepath.Join(home, "fixture-acp-cli")
	body := "#!/bin/sh\nCOMMANDEM_CUSTOM_ACP_FIXTURE=1 exec '" + strings.ReplaceAll(exe, "'", "'\\''") + "' -test.run=^TestCustomACPFixture$\n"
	if err := os.WriteFile(wrapper, []byte(body), 0700); err != nil {
		t.Fatal(err)
	}
	profile := acpagent.Profile{Name: "fixture", Label: "Fixture CLI", Command: wrapper, Sandbox: sandboxMode}
	if err := acpagent.Save(profile); err != nil {
		t.Fatal(err)
	}
	return profile
}

func TestCustomACPMessageStreamingAndApproval(t *testing.T) {
	profile := customACPFixture(t, acpagent.SandboxNone)
	root := t.TempDir()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	decisions := make(chan decisionLine, 2)
	opts := ChatOpts{Project: "fixture-project", WorkingDir: root, Mode: "default", InteractiveApproval: true,
		approvalConversation: "conversation-123456", approvalDecisions: decisions}
	var events []ChatEvent
	sid, err := runCustomACPTurn(ctx, profile, opts, "", "go", func(e ChatEvent) {
		events = append(events, e)
		if e.Event == "confirm" {
			decisions <- decisionLine{ConfirmID: e.ConfirmID, Decision: "allow", Scope: "session", Pattern: "rm -rf"}
		}
	})
	if err != nil || sid != "custom-owned" {
		t.Fatalf("sid=%q err=%v events=%+v", sid, err, events)
	}
	joined := ""
	var result ChatEvent
	for _, e := range events {
		joined += e.Event + ":" + e.Text + "\n"
		if e.Event == "result" {
			result = e
		}
	}
	for _, want := range []string{"delta:hello from fixture", "confirm:", "tool_result:decision=go", "delta:turn complete", "confirm_resolved:"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing %q in\n%s", want, joined)
		}
	}
	if result.Session != "custom-owned" || result.PromptTokens != 11 || result.OutputTokens != 3 {
		t.Fatalf("bad result: %+v", result)
	}
	doc, err := policy.ReadGrants()
	if err != nil || len(doc.Grants) != 1 || doc.Grants[0].Provider != "acp:fixture" {
		t.Fatalf("shared grant not saved under the acp:fixture provider: %+v %v", doc, err)
	}
	interactionevents.FlushApprovalJournal()
	evidence, stats := interactionevents.Read(filepath.Join(os.Getenv("COMMANDEM_HOME"), "interaction_go.jsonl"))
	// approvalProvider normalizes any "acp:<name>" value to the bucket "acp"
	// (approvalevidence.go), the same closed-vocabulary treatment "api:<name>"
	// already gets -- the journal names the KIND of provider, not which
	// declared CLI, while the shared grant above (not run through that
	// normalization) keeps the precise "acp:fixture" attribution.
	if stats.Unique != 3 || evidence[2].Provider != "acp" || evidence[2].Outcome != "allow" {
		t.Fatalf("approval evidence: %+v stats=%+v", evidence, stats)
	}
}

func TestCustomACPSeparatesContextAndTurnUsage(t *testing.T) {
	for _, tc := range []struct {
		name, result string
		reported     bool
		input        int
		output       int
	}{
		{name: "omitted terminal usage", result: `{"stopReason":"end_turn"}`},
		{name: "empty terminal usage", result: `{"stopReason":"end_turn","usage":{}}`},
		{name: "legacy usage behind empty native object", result: `{"stopReason":"end_turn","usage":{},"_meta":{"quota":{"token_count":{"input_tokens":31,"output_tokens":7}}}}`, reported: true, input: 31, output: 7},
		{name: "explicit zero usage", result: `{"stopReason":"end_turn","usage":{"inputTokens":0,"outputTokens":0}}`, reported: true},
		{name: "native terminal usage", result: `{"stopReason":"end_turn","usage":{"inputTokens":11,"outputTokens":3}}`, reported: true, input: 11, output: 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			profile := customACPFixture(t, acpagent.SandboxNone)
			t.Setenv("COMMANDEM_CUSTOM_ACP_USAGE_RESULT", tc.result)
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			opts := ChatOpts{Project: "fixture-project", WorkingDir: t.TempDir(), Mode: "default", InteractiveApproval: true}
			var contextUsage, turnUsage ChatEvent
			_, err := runCustomACPTurn(ctx, profile, opts, "", "go", func(e ChatEvent) {
				switch e.Event {
				case "usage":
					contextUsage = e
				case "result":
					turnUsage = e
				}
			})
			if err != nil {
				t.Fatal(err)
			}
			if contextUsage.UsageReported == nil || !*contextUsage.UsageReported ||
				contextUsage.PromptTokens != 77 || contextUsage.ContextWindow != 100 {
				t.Errorf("reported context usage lost after the result: %+v", contextUsage)
			}
			if turnUsage.UsageReported == nil || *turnUsage.UsageReported != tc.reported ||
				turnUsage.PromptTokens != tc.input || turnUsage.OutputTokens != tc.output {
				t.Errorf("terminal usage = %+v, want reported=%v input=%d output=%d", turnUsage, tc.reported, tc.input, tc.output)
			}
		})
	}
}

func TestCustomACPDenyFailsClosed(t *testing.T) {
	profile := customACPFixture(t, acpagent.SandboxNone)
	root := t.TempDir()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	decisions := make(chan decisionLine, 1)
	var events []ChatEvent
	opts := ChatOpts{Project: "fixture-project", WorkingDir: root, Mode: "default", InteractiveApproval: true,
		approvalConversation: "conversation-123456", approvalDecisions: decisions}
	_, err := runCustomACPTurn(ctx, profile, opts, "", "go", func(e ChatEvent) {
		events = append(events, e)
		if e.Event == "confirm" {
			decisions <- decisionLine{ConfirmID: e.ConfirmID, Decision: "deny"}
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	denied := false
	for _, e := range events {
		if e.Event == "tool_result" && e.ToolID == "call-1" && e.ToolError && strings.Contains(e.Text, "denied") {
			denied = true
		}
	}
	if !denied {
		t.Fatalf("denial was not surfaced: %+v", events)
	}
}

// TestCustomACPUnattendedFoldsToDeny is the acceptance case for "unattended
// runs refuse or fold ask into deny": with no approval channel watching
// (InteractiveApproval false, exactly as agentautopilot.go's
// headlessAgentTurn sets it), the engine must resolve the permission
// request to deny WITHOUT ever presenting a card or blocking on a channel
// nothing will ever write to.
func TestCustomACPUnattendedFoldsToDeny(t *testing.T) {
	profile := customACPFixture(t, acpagent.SandboxNone)
	root := t.TempDir()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	opts := ChatOpts{Project: "fixture-project", WorkingDir: root, Mode: "acceptEdits", Unattended: true}
	var events []ChatEvent
	sid, err := runCustomACPTurn(ctx, profile, opts, "", "go", func(e ChatEvent) { events = append(events, e) })
	if err != nil || sid != "custom-owned" {
		t.Fatalf("sid=%q err=%v events=%+v", sid, err, events)
	}
	var sawConfirm, sawDenial bool
	for _, e := range events {
		if e.Event == "confirm" {
			sawConfirm = true
		}
		if e.Event == "tool_result" && e.ToolID == "call-1" && e.ToolError {
			sawDenial = true
		}
	}
	if sawConfirm {
		t.Fatal("unattended run presented an approval card; nothing was watching to answer it")
	}
	if !sawDenial {
		t.Fatalf("unattended run did not fold the request to deny: %+v", events)
	}
	interactionevents.FlushApprovalJournal()
	evidence, _ := interactionevents.Read(filepath.Join(os.Getenv("COMMANDEM_HOME"), "interaction_go.jsonl"))
	var sawRequested bool
	for _, e := range evidence {
		if e.Stage == "requested" {
			sawRequested = true
		}
		if e.Stage == "presented" {
			t.Fatal("unattended request reached the presented stage; it must resolve before a card is ever shown")
		}
	}
	if !sawRequested {
		t.Fatal("the unattended denial left no requested-stage evidence")
	}
}

// TestCustomACPResumeByID drives two turns: the first creates a session, the
// second explicitly resumes it by id. The fixture itself refuses (exits
// nonzero, surfacing as a process error) a session/load for any id other
// than the exact one requested, so a passing test proves resume-by-id, not
// just two independent fresh sessions that happen to share a name.
func TestCustomACPResumeByID(t *testing.T) {
	profile := customACPFixture(t, acpagent.SandboxNone)
	root := t.TempDir()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	opts := ChatOpts{Project: "fixture-project", WorkingDir: root, Mode: "acceptEdits", Unattended: true}
	first, err := runCustomACPTurn(ctx, profile, opts, "", "start", func(ChatEvent) {})
	if err != nil || first != "custom-owned" {
		t.Fatalf("first turn: sid=%q err=%v", first, err)
	}
	t.Setenv("COMMANDEM_CUSTOM_ACP_EXPECT_RESUME", first)
	second, err := runCustomACPTurn(ctx, profile, opts, first, "continue", func(ChatEvent) {})
	if err != nil || second != first {
		t.Fatalf("resumed turn: sid=%q err=%v (want %q)", second, err, first)
	}
}

func TestCustomACPDisclosesFreshSessionWithoutLoadCapability(t *testing.T) {
	t.Setenv("COMMANDEM_CUSTOM_ACP_NO_LOAD", "1")
	profile := customACPFixture(t, acpagent.SandboxNone)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	opts := ChatOpts{Project: "fixture-project", WorkingDir: t.TempDir(), Unattended: true}
	var notice bool
	sid, err := runCustomACPTurn(ctx, profile, opts, "saved-old", "continue", func(event ChatEvent) {
		if event.Event == "notice" && strings.Contains(event.Text, "cannot resume the saved session") {
			notice = true
		}
	})
	if sid != "custom-owned" || err != nil || !notice {
		t.Fatalf("resume fallback = %q, %v, notice=%t; want a disclosed fresh session", sid, err, notice)
	}
}

func TestCustomACPSecondTurnKeepsPeerWithoutLoadCapability(t *testing.T) {
	t.Setenv("COMMANDEM_CUSTOM_ACP_NO_LOAD", "1")
	t.Setenv("COMMANDEM_CUSTOM_ACP_ONE_PEER", "1")
	profile := customACPFixture(t, acpagent.SandboxNone)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	opts := ChatOpts{Project: "fixture-project", WorkingDir: t.TempDir()}
	var output strings.Builder
	if err := ChatViaAgent(ctx, &acpCustomAgent{profile: profile.Name}, opts,
		strings.NewReader("{\"text\":\"first turn\"}\n{\"text\":\"second turn\"}\n"), &output); err != nil {
		t.Fatal(err)
	}
	results := 0
	for _, line := range strings.Split(output.String(), "\n") {
		var event ChatEvent
		if json.Unmarshal([]byte(line), &event) == nil && event.Event == "result" && event.Session == "custom-owned" {
			results++
		}
	}
	if results != 2 {
		t.Fatalf("got %d completed turns on the same ACP peer, want 2", results)
	}
}

func TestCustomACPImageCapabilityGatesWholeTurn(t *testing.T) {
	type block struct {
		Type     string `json:"type"`
		Text     string `json:"text"`
		MIMEType string `json:"mimeType"`
		Data     string `json:"data"`
	}
	for _, tc := range []struct {
		name       string
		capability string
		firstTurn  bool
	}{
		{"advertised", "true", false},
		{"false", "false", false},
		{"omitted", "", false},
		{"first-advertised", "true", true},
		{"first-false", "false", true},
		{"first-omitted", "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("COMMANDEM_SUPPORT_DIR", "")
			profile := customACPFixture(t, acpagent.SandboxNone)
			stateDir := os.Getenv("COMMANDEM_HOME")
			tracePath := filepath.Join(t.TempDir(), "requests.jsonl")
			t.Setenv("COMMANDEM_CUSTOM_ACP_IMAGE_TRACE", tracePath)
			t.Setenv("COMMANDEM_CUSTOM_ACP_IMAGE_CAPABILITY", tc.capability)
			image := codexImageFixture(t, color.NRGBA{R: 255, A: 255})
			const caption = "must not travel without its image"
			var input, output strings.Builder
			enc := json.NewEncoder(&input)
			turns := []userTurn{
				{Text: "before the attachment"},
				{Text: caption, Images: []string{image}},
				{Text: "after the attachment"},
			}
			if tc.firstTurn {
				turns = turns[1:]
			}
			for _, turn := range turns {
				if err := enc.Encode(turn); err != nil {
					t.Fatal(err)
				}
			}
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			opts := ChatOpts{Project: "fixture-project", WorkingDir: t.TempDir()}
			if err := ChatViaAgent(ctx, &acpCustomAgent{profile: profile.Name}, opts, strings.NewReader(input.String()), &output); err != nil {
				t.Fatal(err)
			}
			trace, err := os.ReadFile(tracePath)
			if err != nil {
				t.Fatal(err)
			}
			var prompts [][]block
			initializes, sessions := 0, 0
			for line := range strings.Lines(string(trace)) {
				var msg acpRPC
				if err := json.Unmarshal([]byte(line), &msg); err != nil {
					t.Fatal(err)
				}
				switch msg.Method {
				case "initialize":
					initializes++
				case "session/new", "session/load":
					sessions++
				case "session/prompt":
					var request struct {
						SessionID string  `json:"sessionId"`
						Prompt    []block `json:"prompt"`
					}
					if err := json.Unmarshal(msg.Params, &request); err != nil || request.SessionID != "custom-owned" {
						t.Fatalf("invalid captured ACP prompt session: %q, %v", request.SessionID, err)
					}
					prompts = append(prompts, request.Prompt)
				}
			}
			var want [][]block
			if !tc.firstTurn {
				want = append(want, []block{{Type: "text", Text: "before the attachment"}})
			}
			wantBlocked, wantFallback := 1, 0
			if tc.capability == "true" {
				want = append(want, []block{
					{Type: "text", Text: caption},
					{Type: "image", MIMEType: "image/png", Data: image},
				})
				wantBlocked = 0
			} else if tc.firstTurn {
				want = append(want, []block{{Type: "text", Text: caption}})
				wantBlocked, wantFallback = 0, 1
			}
			want = append(want, []block{{Type: "text", Text: "after the attachment"}})
			if len(prompts) != len(want) {
				t.Fatalf("ACP peer received %d prompts, want %d for image capability %s", len(prompts), len(want), tc.name)
			}
			for i, blocks := range want {
				if !slices.Equal(prompts[i], blocks) {
					t.Errorf("ACP prompt %d did not preserve its exact text, MIME type and image data", i+1)
				}
			}
			if initializes != 1 || sessions != 1 {
				t.Errorf("text continuation restarted the peer: initialize=%d, new/load=%d", initializes, sessions)
			}
			results, blocked, fallback := 0, 0, 0
			gotSession, sawImages, sawRevoke := false, false, false
			for line := range strings.Lines(output.String()) {
				var e ChatEvent
				if err := json.Unmarshal([]byte(line), &e); err != nil {
					t.Fatal(err)
				}
				if e.Event == "result" && e.Session == "custom-owned" {
					results++
				}
				if e.Event == "session" && e.Session == "custom-owned" {
					gotSession = true
				}
				if e.Event == "capabilities" {
					var wire struct {
						ImagesAvailable *bool `json:"images_available"`
					}
					if err := json.Unmarshal([]byte(line), &wire); err != nil || wire.ImagesAvailable == nil {
						t.Fatalf("capabilities missing an explicit image state: %v", err)
					}
					if !gotSession || e.Session != "custom-owned" || e.Provider != "acp:fixture" || e.Account != "default" {
						t.Fatal("image metadata lacks confirmed session/account scope")
					}
					if *wire.ImagesAvailable {
						sawImages = true
					} else if sawImages {
						sawRevoke = true
					}
				}
				if e.Event == "notice" && e.Text == "This agent does not accept images. Sent the text only." {
					fallback++
				}
				if e.Event == "error" && e.ErrorClass == chatErrorBlockedSend {
					blocked++
				}
			}
			if fallback != wantFallback {
				t.Errorf("text-only notices = %d, want %d", fallback, wantFallback)
			}
			if results != len(want) || blocked != wantBlocked {
				t.Errorf("chat wire results=%d blocked_send=%d, want %d and %d", results, blocked, len(want), wantBlocked)
			}
			if tc.capability == "true" && (!sawImages || !sawRevoke) {
				t.Fatalf("owned peer did not publish and clear negotiated images: enabled=%v cleared=%v", sawImages, sawRevoke)
			}
			if tc.capability != "true" && sawImages {
				t.Fatal("peer without image support published a positive capability")
			}
			if wantBlocked != 0 {
				if strings.Contains(output.String(), caption) || strings.Contains(output.String(), image) {
					t.Fatal("blocked ACP payload appeared on the chat event stream")
				}
				if err := filepath.WalkDir(stateDir, func(path string, entry os.DirEntry, err error) error {
					if err != nil {
						return err
					}
					if !entry.Type().IsRegular() {
						return nil
					}
					data, err := os.ReadFile(path)
					if err != nil {
						return err
					}
					if strings.Contains(string(data), caption) || strings.Contains(string(data), image) {
						t.Errorf("blocked ACP payload persisted in %s", filepath.Base(path))
					}
					return nil
				}); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

type acpImageEventWriter func([]byte)

func (f acpImageEventWriter) Write(data []byte) (int, error) {
	f(data)
	return len(data), nil
}

func TestCustomACPRefusesFirstImageBeforeCreatingSession(t *testing.T) {
	t.Setenv("COMMANDEM_SUPPORT_DIR", "")
	profile := customACPFixture(t, acpagent.SandboxNone)
	tracePath := filepath.Join(t.TempDir(), "requests.jsonl")
	t.Setenv("COMMANDEM_CUSTOM_ACP_IMAGE_TRACE", tracePath)
	t.Setenv("COMMANDEM_CUSTOM_ACP_IMAGE_CAPABILITY", "false")
	image := codexImageFixture(t, color.NRGBA{R: 255, A: 255})
	const caption = "refused first image caption"
	const continuation = "text continuation"
	var input strings.Builder
	enc := json.NewEncoder(&input)
	for _, turn := range []userTurn{{Text: caption, Images: []string{image}}, {Text: continuation}} {
		if err := enc.Encode(turn); err != nil {
			t.Fatal(err)
		}
	}

	var blockedTrace []byte
	var blockedTraceErr error
	blocked, results := 0, 0
	output := acpImageEventWriter(func(data []byte) {
		var event ChatEvent
		if err := json.Unmarshal(data, &event); err != nil {
			return
		}
		switch {
		case event.Event == "error" && event.ErrorClass == chatErrorBlockedSend:
			blocked++
			// ChatViaAgent writes this terminal frame synchronously before
			// it dispatches the next queued turn.
			blockedTrace, blockedTraceErr = os.ReadFile(tracePath)
		case event.Event == "result" && event.Session == "custom-owned":
			results++
		}
	})
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	opts := ChatOpts{Project: "fixture-project", WorkingDir: t.TempDir(), NoSeed: true}
	if err := ChatViaAgent(ctx, &acpCustomAgent{profile: profile.Name}, opts, strings.NewReader(input.String()), output); err != nil {
		t.Fatal(err)
	}
	methods := func(trace []byte) []string {
		t.Helper()
		var out []string
		for line := range strings.Lines(string(trace)) {
			var request acpRPC
			if err := json.Unmarshal([]byte(line), &request); err != nil {
				t.Fatal(err)
			}
			out = append(out, request.Method)
		}
		return out
	}
	if got := methods(blockedTrace); blocked != 1 || blockedTraceErr != nil || !slices.Equal(got, []string{"initialize"}) {
		t.Fatalf("first image refusal must follow initialize alone: methods=%v blocked_send=%d trace error=%v", got, blocked, blockedTraceErr)
	}
	fullTrace, err := os.ReadFile(tracePath)
	if err != nil {
		t.Fatal(err)
	}
	if got := methods(fullTrace); results != 1 || !slices.Equal(got, []string{"initialize", "session/new", "session/prompt"}) {
		t.Fatalf("text continuation must create one session on the original peer: methods=%v results=%d", got, results)
	}
	trace := string(fullTrace)
	if strings.Contains(trace, caption) || strings.Contains(trace, image) || !strings.Contains(trace, continuation) {
		t.Fatal("peer must receive only the text continuation, never the refused payload")
	}
}

func TestCustomACPReplaysSavedMessagesBeforeReady(t *testing.T) {
	t.Setenv("COMMANDEM_CUSTOM_ACP_REPLAY", "1")
	t.Setenv("COMMANDEM_CUSTOM_ACP_EXPECT_RESUME", "custom-owned")
	profile := customACPFixture(t, acpagent.SandboxNone)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	opts := ChatOpts{Project: "fixture-project", WorkingDir: t.TempDir(), ResumeID: "custom-owned"}
	var output strings.Builder
	if err := ChatViaAgent(ctx, &acpCustomAgent{profile: profile.Name}, opts, strings.NewReader(""), &output); err != nil {
		t.Fatal(err)
	}
	var history []ChatEvent
	for _, line := range strings.Split(output.String(), "\n") {
		var event ChatEvent
		if json.Unmarshal([]byte(line), &event) != nil {
			continue
		}
		if event.Event == "ready" {
			break
		}
		if event.Event == "message" && event.Historical {
			history = append(history, event)
		}
	}
	if len(history) != 2 || history[0].Role != "user" || history[0].Text != "saved question" ||
		history[0].Ts != "2026-11-17T12:00:00Z" || history[1].Role != "assistant" ||
		history[1].Text != "saved answer" || history[1].Ts != "" {
		t.Fatalf("unexpected pre-ready history: %+v", history)
	}
}

func TestCustomACPStopKeepsOnlyAcknowledgedPeer(t *testing.T) {
	for _, mode := range []string{"ack", "no-ack"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("COMMANDEM_CUSTOM_ACP_NO_LOAD", "1")
			t.Setenv("COMMANDEM_CUSTOM_ACP_ONE_PEER", "1")
			t.Setenv("COMMANDEM_CUSTOM_ACP_STOP", mode)
			profile := customACPFixture(t, acpagent.SandboxNone)
			ctx, end := context.WithTimeout(t.Context(), 5*time.Second)
			defer end()
			owner := &acpPeerOwner{ctx: ctx}
			defer owner.close()
			opts := ChatOpts{Project: "fixture-project", WorkingDir: t.TempDir(), acpPeerOwner: owner}
			turn, stop := context.WithCancel(ctx)
			defer stop()
			sid, err := runCustomACPTurn(turn, profile, opts, "", "first turn", func(event ChatEvent) {
				if event.Event == "delta" {
					stop()
				}
			})
			if !errors.Is(err, context.Canceled) || sid != "custom-owned" {
				t.Fatalf("Stop = %q, %v", sid, err)
			}
			if (owner.peer != nil) != (mode == "ack") {
				t.Fatalf("peer still owned = %t, acknowledgement mode = %s", owner.peer != nil, mode)
			}
			if mode == "ack" {
				if got, err := runCustomACPTurn(ctx, profile, opts, sid, "second turn", func(ChatEvent) {}); err != nil || got != sid {
					t.Fatalf("next turn = %q, %v; want %q in the same peer", got, err, sid)
				}
			}
		})
	}
}

func TestCustomACPFullGateRespectsRealRestrictions(t *testing.T) {
	for _, tc := range []struct {
		name, command, manifest, answer string
		cards                           int
	}{
		{"ordinary", "git status", "", "go", 0},
		{"quoted-grep", `grep "a|b" notes.txt`, "", "go", 0},
		{"inline-python", `python3 -c 'print(1)'`, "", "go", 0},
		{"workbench-list", "commandem workbench ls Example", "", "go", 0},
		{"heredoc", "git commit -q -F - <<'EOF'\nclaude -p x is prose\nEOF", "", "go", 0},
		{"explicit-deny", "git status", "[policy]\ndeny = ['git status']\n", "no", 0},
		{"floor", "claude -p fixture", "", "no", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("COMMANDEM_CUSTOM_ACP_TOOL_TITLE", tc.command)
			profile := customACPFixture(t, acpagent.SandboxNone)
			root := t.TempDir()
			if tc.manifest != "" {
				if err := os.WriteFile(filepath.Join(root, "commandem.toml"), []byte(tc.manifest), 0600); err != nil {
					t.Fatal(err)
				}
			}
			ctx, end := context.WithTimeout(t.Context(), 5*time.Second)
			defer end()
			decisions := make(chan decisionLine, 1)
			opts := ChatOpts{Project: "fixture-project", WorkingDir: root, Mode: "bypassPermissions",
				Autonomy: AutonomyFull, InteractiveApproval: true, approvalDecisions: decisions}
			var cards int
			var outcome string
			_, err := runCustomACPTurn(ctx, profile, opts, "", "fixture prompt", func(event ChatEvent) {
				if event.Event == "confirm" {
					cards++
					decisions <- decisionLine{ConfirmID: event.ConfirmID, Decision: "deny"}
				}
				if strings.HasPrefix(event.Text, "decision=") {
					outcome = strings.TrimPrefix(event.Text, "decision=")
				}
			})
			if err != nil || cards != tc.cards || outcome != tc.answer {
				t.Fatalf("got cards=%d outcome=%q err=%v, want cards=%d outcome=%q", cards, outcome, err, tc.cards, tc.answer)
			}
		})
	}
}

func TestCopilotPresetFullWatchedPermissions(t *testing.T) {
	for _, tc := range []struct {
		name, kind, title, manifest, choice string
		card, ask, floor                    bool
	}{
		{"read", "read", "Read notes.txt", "", "go", false, false, false},
		{"search", "search", "Search titles", "", "go", false, false, false},
		{"list", "list", "List project files", "", "go", false, false, false},
		{"ordinary", "execute", "git status", "", "go", false, false, false},
		{"ask", "execute", "git status", "[policy]\nask = ['git status']\n", "no", true, true, false},
		{"deny", "execute", "git status", "[policy]\ndeny = ['git status']\n", "no", false, false, false},
		{"broken-source", "read", "Read notes.txt", "[policy\n", "no", true, true, false},
		{"floor", "execute", "claude -p fixture", "", "no", true, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("COMMANDEM_CUSTOM_ACP_TOOL_TITLE", tc.title)
			t.Setenv("COMMANDEM_CUSTOM_ACP_TOOL_KIND", tc.kind)
			profile := customACPFixture(t, acpagent.SandboxNone)
			profile.Name = "copilot"
			root := t.TempDir()
			if tc.manifest != "" {
				if err := os.WriteFile(filepath.Join(root, "commandem.toml"), []byte(tc.manifest), 0600); err != nil {
					t.Fatal(err)
				}
			}
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			decisions := make(chan decisionLine, 1)
			opts := ChatOpts{Project: "fixture-project", WorkingDir: root, Mode: "bypassPermissions",
				Autonomy: AutonomyFull, InteractiveApproval: true, approvalDecisions: decisions}
			var card *ChatEvent
			var choice string
			_, err := runCustomACPTurn(ctx, profile, opts, "", "fixture prompt", func(event ChatEvent) {
				switch {
				case event.Event == "confirm":
					card = &event
					decisions <- decisionLine{ConfirmID: event.ConfirmID, Decision: "deny"}
				case strings.HasPrefix(event.Text, "decision="):
					choice = strings.TrimPrefix(event.Text, "decision=")
				}
			})
			if err != nil || choice != tc.choice || (card != nil) != tc.card {
				t.Fatalf("choice=%q card=%t err=%v; want choice=%q card=%t", choice, card != nil, err, tc.choice, tc.card)
			}
			if card != nil && (card.PolicyAsk != tc.ask || card.Floor != tc.floor) {
				t.Fatalf("card Ask=%t Floor=%t; want Ask=%t Floor=%t", card.PolicyAsk, card.Floor, tc.ask, tc.floor)
			}
		})
	}
}

func TestCustomACPPlanModeRefused(t *testing.T) {
	profile := customACPFixture(t, acpagent.SandboxNone)
	root := t.TempDir()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	opts := ChatOpts{Project: "fixture-project", WorkingDir: root, Mode: "plan", InteractiveApproval: true}
	_, err := runCustomACPTurn(ctx, profile, opts, "", "plan this", func(ChatEvent) {})
	if err == nil || !strings.Contains(err.Error(), "plan mode is not supported") {
		t.Fatalf("expected a plan-mode refusal, got %v", err)
	}
}

func TestCustomACPLookupTurnAgentRegistration(t *testing.T) {
	customACPFixture(t, acpagent.SandboxNone)
	ta, ok := LookupTurnAgent("acp:fixture")
	if !ok || ta.Name() != "acp:fixture" {
		t.Fatalf("acp:fixture did not resolve: %v %v", ta, ok)
	}
	if _, ok := LookupTurnAgent("acp:never-registered"); ok {
		t.Fatal("an unregistered acp profile resolved as if it existed")
	}
	if _, ok := LookupTurnAgent("acp:"); ok {
		t.Fatal("a bare \"acp:\" with no name resolved")
	}
}

// TestCustomACPCommandUnsupportedTransport proves the TurnAgent interface
// methods (reachable only by a wiring bug, see acpcustom.go's doc comment)
// fail loudly instead of doing nothing.
func TestCustomACPCommandUnsupportedTransport(t *testing.T) {
	a := newACPCustomAgent("fixture")
	cmd := a.Command(t.Context(), t.TempDir(), "", "hi", "", "default", "")
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatal("expected the stub transport to exit nonzero")
	}
	if !strings.Contains(string(out), "internal error") {
		t.Fatalf("stub transport output: %q", out)
	}
	if events, sid := a.MapEvent([]byte(`{"event":"result"}`), time.Now()); events != nil || sid != "" {
		t.Fatalf("stub MapEvent should be inert: %v %q", events, sid)
	}
}

// TestCustomACPSandboxConfinedWrapsAndProxies is construction-only (mirrors
// geminiacp_test.go's TestGeminiACPAPIKeyOverrideDoesNotChangeUserAuth): it
// never speaks the ACP protocol, only asserts the launched command is
// actually wrapped under sandbox-exec with an egress proxy pointed at the
// declared allow-list. Skipped where the macOS sandbox is unavailable,
// matching sandbox.Available()'s own fail-closed contract.
func TestCustomACPSandboxConfinedWrapsAndProxies(t *testing.T) {
	if !sandbox.Available() {
		t.Skip("macOS seatbelt sandbox unavailable in this environment")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "commandem"))
	exe := filepath.Join(home, "fake-cli")
	if err := os.WriteFile(exe, []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
		t.Fatal(err)
	}
	profile := acpagent.Profile{Name: "confined", Command: exe, Args: []string{"--acp"}, Sandbox: acpagent.SandboxConfined, EgressHosts: []string{".example.com"}}
	cmd, cleanup, err := acpCustomCommand(profile)(t.Context(), ChatOpts{WorkingDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	if !strings.HasSuffix(cmd.Path, "sandbox-exec") {
		t.Fatalf("command was not wrapped under sandbox-exec: %q", cmd.Path)
	}
	var sawProxy bool
	for _, e := range cmd.Env {
		if strings.HasPrefix(e, "HTTPS_PROXY=http://127.0.0.1:") || strings.HasPrefix(e, "HTTPS_PROXY=http://[::1]:") {
			sawProxy = true
		}
	}
	if !sawProxy {
		t.Fatalf("confined launch did not route egress through the proxy: %v", cmd.Env)
	}
}

func TestCustomACPLaunchFindsNodeBesideExecutableWithGUIPath(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", "/usr/bin:/bin")
	bin := filepath.Join(dir, "fixture-acp")
	for path, script := range map[string]string{
		bin:                        "#!/usr/bin/env node\n",
		filepath.Join(dir, "node"): "#!/bin/sh\nprintf 'fixture runtime'\n",
	} {
		if err := os.WriteFile(path, []byte(script), 0700); err != nil {
			t.Fatal(err)
		}
	}
	profile := acpagent.Profile{Name: "fixture", Command: bin, Sandbox: acpagent.SandboxNone}
	cmd, cleanup, err := acpCustomCommand(profile)(t.Context(), ChatOpts{WorkingDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	if out, err := cmd.CombinedOutput(); err != nil || string(out) != "fixture runtime" {
		t.Fatalf("launch via Node: %q, %v", out, err)
	}
}

func TestCustomACPSandboxNoneRunsUnconfined(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	exe := filepath.Join(home, "fake-cli")
	if err := os.WriteFile(exe, []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
		t.Fatal(err)
	}
	profile := acpagent.Profile{Name: "unconfined", Command: exe, Sandbox: acpagent.SandboxNone}
	cmd, cleanup, err := acpCustomCommand(profile)(t.Context(), ChatOpts{WorkingDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	if cmd.Path != exe {
		t.Fatalf("sandbox=none should run the binary directly, got %q", cmd.Path)
	}
}

func TestNamedCopilotDoesNotFallBackToAmbientCredential(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "fixture-copilot")
	if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GITHUB_TOKEN", "synthetic-ambient-token")
	previous := copilotTokenForAccount
	copilotTokenForAccount = func(string) (string, error) { return "", errors.New("missing fixture token") }
	t.Cleanup(func() { copilotTokenForAccount = previous })
	profile := acpagent.Profile{Name: "copilot", Command: path, Sandbox: acpagent.SandboxNone}
	cmd, cleanup, err := acpCustomCommand(profile)(t.Context(), ChatOpts{
		WorkingDir: dir, AgentHome: dir, Account: "missing-token",
	})
	defer cleanup()
	if err == nil || cmd != nil {
		t.Fatal("named Copilot launch must refuse before spawn when its own credential is missing")
	}
}

func TestNamedCopilotRedactsCredentialFromACPOutput(t *testing.T) {
	profile := customACPFixture(t, acpagent.SandboxNone)
	profile.Name = "copilot"
	accountHome := t.TempDir()
	t.Setenv("COMMANDEM_CUSTOM_ACP_COPILOT_HOME", accountHome)
	t.Setenv("COPILOT_HOME", t.TempDir())
	t.Setenv(agentaccount.CopilotTokenEnv, "ambient-copilot")
	t.Setenv("GH_TOKEN", "ambient-gh")
	t.Setenv("GITHUB_TOKEN", "ambient-github")
	previous := copilotTokenForAccount
	copilotTokenForAccount = func(account string) (string, error) {
		if account != "fixture-account" {
			return "", errors.New("unexpected account")
		}
		return copilotCredentialCanary, nil
	}
	t.Cleanup(func() { copilotTokenForAccount = previous })

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var wire strings.Builder
	enc := json.NewEncoder(&wire)
	_, err := runCustomACPTurn(ctx, profile, ChatOpts{
		Project: "fixture", WorkingDir: t.TempDir(), Mode: "default",
		Account: "fixture-account", AgentHome: accountHome,
	}, "", "fixture prompt", func(event ChatEvent) {
		if err := enc.Encode(event); err != nil {
			t.Error(err)
		}
	})
	if err == nil || !strings.Contains(wire.String(), "named account environment delivered") {
		t.Fatal("fake must witness the named home and credential, then deliver an RPC error")
	}
	for _, witness := range []string{"fixture RPC error:", "fixture stderr:"} {
		if !strings.Contains(err.Error(), witness) {
			t.Errorf("missing diagnostic witness %q", witness)
		}
	}
	if strings.Contains(wire.String()+err.Error(), copilotCredentialCanary) {
		t.Fatal("synthetic Copilot credential reached the chat wire or failure diagnostics")
	}

	t.Setenv("COMMANDEM_CUSTOM_ACP_COPILOT_REJECT_TOKEN", "1")
	_, err = runCustomACPTurn(ctx, profile, ChatOpts{
		Project: "fixture", WorkingDir: t.TempDir(), Mode: "default",
		Account: "fixture-account", AgentHome: accountHome,
	}, "", "fixture auth failure", func(ChatEvent) {})
	if err == nil || !strings.Contains(err.Error(), "token expired or was revoked") {
		t.Fatal("a named Copilot authentication failure must explain how to replace the token")
	}
	if strings.Contains(err.Error(), copilotCredentialCanary) {
		t.Fatal("synthetic Copilot credential reached the authentication error")
	}
}

func TestCustomACPCommandBindsDeclaredAccountHome(t *testing.T) {
	profile := customACPFixture(t, acpagent.SandboxNone)
	profile.AccountHomeEnv = "FIXTURE_ACP_HOME"
	profile.Env = map[string]string{"FIXTURE_ACP_HOME": "profile-value"}
	t.Setenv("FIXTURE_ACP_HOME", "ambient-value")
	home := t.TempDir()
	cmd, closePeer, err := acpCustomCommand(profile)(t.Context(), ChatOpts{
		WorkingDir: t.TempDir(), Account: "work", AgentHome: home,
	})
	defer closePeer()
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, env := range cmd.Environ() {
		if strings.HasPrefix(env, "FIXTURE_ACP_HOME=") {
			count++
			if env != "FIXTURE_ACP_HOME="+home {
				t.Fatal("declared variable does not point to the selected home")
			}
		}
	}
	if count != 1 {
		t.Fatalf("wanted one selected account home variable, got %d", count)
	}
}
