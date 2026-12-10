package agents

import (
	"bytes"
	"context"
	"encoding/json"
	"image/color"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/interactionevents"
	"github.com/CommandemAI/commandem/internal/policy"
)

// The test executable is a Gemini ACP server. It exercises the actual
// bidirectional JSON-RPC transport without network access or credentials.
func TestGeminiACPFixture(t *testing.T) {
	if os.Getenv("COMMANDEM_GEMINI_ACP_FIXTURE") != "1" {
		return
	}
	args := os.Getenv("COMMANDEM_GEMINI_ACP_ARGS")
	approval := os.Getenv("COMMANDEM_GEMINI_ACP_APPROVAL")
	if approval == "" {
		approval = "default"
	}
	title := os.Getenv("COMMANDEM_GEMINI_ACP_TITLE")
	if title == "" {
		title = "go test ./..."
	}
	if !strings.Contains(args, "--acp") || !strings.Contains(args, "--approval-mode "+approval) ||
		strings.Contains(" "+args+" ", " -s ") || os.Getenv("COMMANDEM_GEMINI_ACP_SANDBOX") != "confined" {
		os.Exit(3)
	}
	enc := json.NewEncoder(os.Stdout)
	dec := json.NewDecoder(os.Stdin)
	var promptID json.RawMessage
	for {
		var msg acpRPC
		if dec.Decode(&msg) != nil {
			os.Exit(0)
		}
		if receipt := os.Getenv("COMMANDEM_GEMINI_ACP_IMAGE_RECEIPT"); receipt != "" {
			f, err := os.OpenFile(receipt, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
			if err != nil {
				os.Exit(6)
			}
			err = json.NewEncoder(f).Encode(msg)
			closeErr := f.Close()
			if err != nil || closeErr != nil {
				os.Exit(6)
			}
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
			capabilities := map[string]any{"loadSession": true}
			switch os.Getenv("COMMANDEM_GEMINI_ACP_IMAGE_CAPABILITY") {
			case "true":
				capabilities["promptCapabilities"] = map[string]bool{"image": true}
			case "false":
				capabilities["promptCapabilities"] = map[string]bool{"image": false}
				_, _ = os.Stderr.WriteString("synthetic-raw-gemini-diagnostic")
			}
			response(msg.ID, map[string]any{"protocolVersion": 1, "agentInfo": map[string]string{"name": "fixture", "version": "1"}, "agentCapabilities": capabilities})
		case "session/new":
			response(msg.ID, map[string]any{"sessionId": "gemini-owned"})
			if os.Getenv("COMMANDEM_GEMINI_ACP_MODE") != "" {
				// Real gemini 0.66 sends this right after session/new, before
				// any model call (sendAvailableCommands in its ACP bundle).
				update("gemini-owned", map[string]any{"sessionUpdate": "available_commands_update", "availableCommands": []any{}})
			}
		case "session/load":
			var p struct{ SessionID string }
			_ = json.Unmarshal(msg.Params, &p)
			// Real Gemini streams history before answering load. The bridge must
			// discard this because ChatViaAgent already replayed the archive.
			update(p.SessionID, map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]string{"type": "text", "text": "DUPLICATE_HISTORY"}})
			response(msg.ID, map[string]any{})
		case "session/prompt":
			switch os.Getenv("COMMANDEM_GEMINI_ACP_MODE") {
			case "chatter":
				// Model call failing in a silent retry loop; only stderr shows it.
				os.Stderr.WriteString("Warning: 256-color support not detected. Using a terminal with at least 256-color support is recommended for a better visual experience.\nYOLO mode is enabled. All tool calls will be automatically approved.\nAttempt 1 failed. Retrying with backoff... Error: exception TypeError: fetch failed sending request\n    at file:///opt/homebrew/lib/node_modules/@google/gemini-cli/bundle/chunk.js:267760:13\n")
				time.Sleep(60 * time.Second)
				os.Exit(0)
			case "quota":
				send(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "error": map[string]any{"code": -32603, "message": geminiQuotaFixtureText}})
				continue
			case "retired":
				send(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "error": map[string]any{"code": 404, "message": "[API Error: This model models/gemini-2.5-flash is no longer available to new users. Please update your code to use models/gemini-3.8-flash for the latest features and improvements.]"}})
				continue
			case "slow":
				// Slow but working: first token after a delay, stderr stays quiet.
				d, _ := time.ParseDuration(os.Getenv("COMMANDEM_GEMINI_ACP_DELAY"))
				time.Sleep(d)
				var sp struct{ SessionID string }
				_ = json.Unmarshal(msg.Params, &sp)
				update(sp.SessionID, map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]string{"type": "text", "text": "PONG"}})
				response(msg.ID, map[string]any{"stopReason": "end_turn"})
				continue
			}
			if os.Getenv("COMMANDEM_GEMINI_ACP_SILENT") == "1" {
				// A CLI retrying a failed model call silently: no update, no reply.
				os.Stderr.WriteString("fixture retrying quota\n")
				time.Sleep(60 * time.Second)
				os.Exit(0)
			}
			promptID = append(json.RawMessage(nil), msg.ID...)
			var p struct{ SessionID string }
			_ = json.Unmarshal(msg.Params, &p)
			update(p.SessionID, map[string]any{"sessionUpdate": "agent_thought_chunk", "content": map[string]string{"type": "text", "text": "fixture thought"}})
			update(p.SessionID, map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]string{"type": "text", "text": "before tool "}})
			send(map[string]any{
				"jsonrpc": "2.0", "id": 17, "method": "session/request_permission",
				"params": map[string]any{
					"sessionId": p.SessionID,
					"toolCall":  map[string]any{"toolCallId": "call-1", "title": title, "kind": "execute", "status": "pending", "content": []any{map[string]any{"type": "content", "content": map[string]string{"type": "text", "text": "[current working directory]"}}}},
					"options": []any{
						map[string]string{"optionId": "proceed_once", "name": "Allow", "kind": "allow_once"},
						map[string]string{"optionId": "proceed_always", "name": "Allow for this session", "kind": "allow_always"},
						map[string]string{"optionId": "cancel", "name": "Reject", "kind": "reject_once"},
					},
				},
			})
		case "":
			if string(msg.ID) != "17" || len(promptID) == 0 {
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
			if decision == "proceed_once" || decision == "proceed_always" {
				update("gemini-owned", map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "call-1", "title": title, "kind": "execute", "status": "completed", "content": []any{map[string]any{"type": "content", "content": map[string]string{"type": "text", "text": "decision=" + decision}}}})
			}
			update("gemini-owned", map[string]any{"sessionUpdate": "usage_update", "used": 123, "size": 1000})
			update("gemini-owned", map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]string{"type": "text", "text": "after tool"}})
			response(promptID, map[string]any{"stopReason": "end_turn", "usage": map[string]int{"inputTokens": 31, "outputTokens": 7, "totalTokens": 38}})
			promptID = nil
		case "session/cancel":
		default:
			os.Exit(5)
		}
	}
}

func geminiACPFixture(t *testing.T) string {
	t.Helper()
	if runtime.GOOS != "darwin" {
		t.Skip("Gemini ACP approvals require the macOS sandbox")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "commandem"))
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Cleanup(interactionevents.FlushApprovalJournal)
	t.Setenv("GEMINI_API_KEY", "")
	t.Setenv("GOOGLE_AI_STUDIO_API_KEY", "")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	wrapper := filepath.Join(home, "gemini")
	body := "#!/bin/sh\nCOMMANDEM_GEMINI_ACP_FIXTURE=1 COMMANDEM_GEMINI_ACP_ARGS=\"$*\" exec '" + strings.ReplaceAll(exe, "'", "'\\''") + "' -test.run=^TestGeminiACPFixture$\n"
	if err := os.WriteFile(wrapper, []byte(body), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_GEMINI_BIN", wrapper)
	return home
}

func TestGeminiACPApprovalAndResume(t *testing.T) {
	geminiACPFixture(t)
	root := t.TempDir()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	decisions := make(chan decisionLine, 2)
	opts := ChatOpts{Project: "fixture", WorkingDir: root, Mode: "default", InteractiveApproval: true, approvalConversation: "conversation-123456", approvalDecisions: decisions}
	var events []ChatEvent
	sid, err := runGeminiApprovalTurn(ctx, opts, "gemini-owned", "continue", func(e ChatEvent) {
		events = append(events, e)
		if e.Event == "confirm" {
			decisions <- decisionLine{ConfirmID: e.ConfirmID, Decision: "allow", Scope: "session", Pattern: "go test"}
		}
	})
	if err != nil || sid != "gemini-owned" {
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
	if strings.Contains(joined, "DUPLICATE_HISTORY") {
		t.Fatal("session/load history was replayed twice")
	}
	for _, want := range []string{"thinking:fixture thought", "delta:before tool ", "tool_result:decision=proceed_once", "delta:after tool", "confirm_resolved:"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing %q in\n%s", want, joined)
		}
	}
	if result.Session != "gemini-owned" || result.PromptTokens != 31 || result.OutputTokens != 7 || result.UsageReported == nil || !*result.UsageReported {
		t.Fatalf("bad result: %+v", result)
	}
	doc, err := policy.ReadGrants()
	if err != nil || len(doc.Grants) != 1 || doc.Grants[0].Provider != "gemini" || doc.Grants[0].Actions[0].Resource != "go test" {
		t.Fatalf("shared grant not saved: %+v %v", doc, err)
	}
	interactionevents.FlushApprovalJournal()
	evidence, stats := interactionevents.Read(filepath.Join(os.Getenv("COMMANDEM_HOME"), "interaction_go.jsonl"))
	if stats.Unique != 3 || evidence[0].Stage != "requested" || evidence[1].Stage != "presented" ||
		evidence[2].Stage != "resolved" || evidence[2].Outcome != "allow" || evidence[2].Source != "desktop_chat" ||
		evidence[2].Scope != "session" || evidence[2].Provider != "gemini" || evidence[2].SessionID != "gemini-owned" {
		t.Fatalf("Gemini approval evidence=%+v stats=%+v", evidence, stats)
	}
}

func TestGeminiACPSharedGrantAutoAllows(t *testing.T) {
	geminiACPFixture(t)
	root := t.TempDir()
	conversation := "conversation-123456"
	actions, err := policy.GrantCommand(root, root, "go test")
	if err != nil {
		t.Fatal(err)
	}
	if err := policy.AddGrant("fixture", conversation, "claude", "project", actions); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var events []ChatEvent
	opts := ChatOpts{Project: "fixture", WorkingDir: root, Mode: "default", InteractiveApproval: true, approvalConversation: conversation, approvalDecisions: make(chan decisionLine)}
	_, err = runGeminiApprovalTurn(ctx, opts, "", "new", func(e ChatEvent) { events = append(events, e) })
	if err != nil {
		t.Fatal(err)
	}
	joined := ""
	for _, e := range events {
		joined += e.Event + ":" + e.Text + "\n"
	}
	if strings.Contains(joined, "confirm:") || !strings.Contains(joined, "Allowed by shared permission") || !strings.Contains(joined, "decision=proceed_once") {
		t.Fatal(joined)
	}
	interactionevents.FlushApprovalJournal()
	evidence, stats := interactionevents.Read(filepath.Join(os.Getenv("COMMANDEM_HOME"), "interaction_go.jsonl"))
	if stats.Unique != 2 || evidence[1].Stage != "grant_reused" || evidence[1].Provider != "gemini" {
		t.Fatalf("Gemini grant-reuse evidence=%+v stats=%+v", evidence, stats)
	}
}

func TestGeminiACPDenyFailsClosed(t *testing.T) {
	geminiACPFixture(t)
	root := t.TempDir()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	decisions := make(chan decisionLine, 1)
	var events []ChatEvent
	opts := ChatOpts{Project: "fixture", WorkingDir: root, Mode: "default", InteractiveApproval: true, approvalConversation: "conversation-123456", approvalDecisions: decisions}
	_, err := runGeminiApprovalTurn(ctx, opts, "", "deny", func(e ChatEvent) {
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

func TestGeminiACPTimeoutEvidence(t *testing.T) {
	geminiACPFixture(t)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	opts := ChatOpts{Project: "fixture", WorkingDir: t.TempDir(), Mode: "default", InteractiveApproval: true,
		approvalConversation: "timeout-conversation", approvalDecisions: make(chan decisionLine), approvalTimeout: time.Millisecond}
	if _, err := runGeminiApprovalTurn(ctx, opts, "", "timeout", func(ChatEvent) {}); err != nil {
		t.Fatal(err)
	}
	interactionevents.FlushApprovalJournal()
	evidence, stats := interactionevents.Read(filepath.Join(os.Getenv("COMMANDEM_HOME"), "interaction_go.jsonl"))
	if stats.Unique != 3 || evidence[2].Stage != "expired" || evidence[2].Outcome != "timeout" || evidence[2].Source != "timeout" {
		t.Fatalf("Gemini timeout evidence=%+v stats=%+v", evidence, stats)
	}
}

func TestGeminiACPApprovalModeBoundary(t *testing.T) {
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	if !GeminiApprovalEnabled(ChatOpts{InteractiveApproval: true, Mode: "default"}) ||
		!GeminiApprovalEnabled(ChatOpts{InteractiveApproval: true, Mode: "acceptEdits"}) ||
		!GeminiApprovalEnabled(ChatOpts{InteractiveApproval: true, Mode: "bypassPermissions", Autonomy: AutonomyGuarded}) {
		t.Fatal("watched Gemini approval mode disabled")
	}
	if GeminiApprovalEnabled(ChatOpts{InteractiveApproval: true, Mode: "plan"}) ||
		GeminiApprovalEnabled(ChatOpts{InteractiveApproval: true, Mode: "bypassPermissions", Autonomy: AutonomyFull}) {
		t.Fatal("plan/full-auto Gemini gained an approval channel")
	}
	t.Setenv("COMMANDEM_AGENT_RUN", "1")
	if GeminiApprovalEnabled(ChatOpts{InteractiveApproval: true, Mode: "default"}) {
		t.Fatal("unattended Gemini gained an approval channel")
	}
}

func TestGeminiACPAuthAndQuotaErrorsExplainRecovery(t *testing.T) {
	for _, tc := range []struct {
		message string
		want    string
	}{
		{"UNSUPPORTED_CLIENT", "Use Antigravity"},
		{"Authentication required.", "GEMINI_API_KEY"},
		{"Rate limit exceeded", "provider limit resets"},
		// Live 2026-11-05 wording: a server-side rejection of the consumer
		// sign-in, not a protocol or client-info problem on our side.
		{"This client is no longer supported for Gemini Code Assist for individuals. To continue using Gemini, please migrate to the Antigravity suite of products", "not a Commandem or CLI-version problem"},
	} {
		t.Setenv("GEMINI_API_KEY", "")
		t.Setenv("GOOGLE_AI_STUDIO_API_KEY", "")
		if got := geminiACPRequestError("session/new", tc.message).Error(); !strings.Contains(got, tc.want) {
			t.Errorf("%q missing %q", got, tc.want)
		}
	}
}

func TestGeminiACPIneligibleErrorNamesTheFixForKeyAndNoKey(t *testing.T) {
	msg := "This client is no longer supported for Gemini Code Assist for individuals."
	t.Setenv("GEMINI_API_KEY", "")
	t.Setenv("GOOGLE_AI_STUDIO_API_KEY", "")
	if got := geminiACPRequestError("session/new", msg).Error(); !strings.Contains(got, "set GEMINI_API_KEY") || !strings.Contains(got, "Antigravity") {
		t.Errorf("no-key guidance: %s", got)
	}
	t.Setenv("GEMINI_API_KEY", "fixture-key")
	if got := geminiACPRequestError("session/new", msg).Error(); !strings.Contains(got, "key route") || strings.Contains(got, "fixture-key") {
		t.Errorf("key-configured guidance: %s", got)
	}
}

func TestGeminiACPAPIKeyOverrideDoesNotChangeUserAuth(t *testing.T) {
	home := geminiACPFixture(t)
	t.Setenv("GEMINI_API_KEY", "fixture-key")
	userSettings := filepath.Join(home, ".gemini", "settings.json")
	if err := os.MkdirAll(filepath.Dir(userSettings), 0700); err != nil {
		t.Fatal(err)
	}
	original := []byte(`{"security":{"auth":{"selectedType":"oauth-personal"}}}`)
	if err := os.WriteFile(userSettings, original, 0600); err != nil {
		t.Fatal(err)
	}
	cmd, cleanup, err := geminiACPCommand(t.Context(), ChatOpts{WorkingDir: t.TempDir(), Mode: "default"})
	if err != nil {
		t.Fatal(err)
	}
	var override string
	for _, item := range cmd.Env {
		// Gemini CLI 0.66 ignores a system settings file that is not
		// root-owned, so that channel must not be relied on.
		if strings.HasPrefix(item, "GEMINI_CLI_SYSTEM_SETTINGS_PATH=") {
			t.Fatalf("unsupported system-settings channel in use: %s", item)
		}
		if strings.HasPrefix(item, "GEMINI_CLI_HOME=") {
			override = strings.TrimPrefix(item, "GEMINI_CLI_HOME=")
		}
	}
	if override == "" || override == home {
		t.Fatalf("missing isolated auth home: %q", override)
	}
	overlaySettings := filepath.Join(override, ".gemini", "settings.json")
	b, err := os.ReadFile(overlaySettings)
	if err != nil || !strings.Contains(string(b), `"gemini-api-key"`) || strings.Contains(string(b), "fixture-key") {
		t.Fatalf("overlay settings: %q %v", b, err)
	}
	if info, err := os.Stat(overlaySettings); err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("override permissions: %v %v", info, err)
	}
	cleanup()
	if _, err := os.Stat(override); !os.IsNotExist(err) {
		t.Fatalf("ephemeral override survived cleanup: %v", err)
	}
	got, err := os.ReadFile(userSettings)
	if err != nil || string(got) != string(original) {
		t.Fatalf("user auth changed: %q %v", got, err)
	}
}

// On-demand live contract: isolated HOME prevents an API-key smoke from
// changing the user's Gemini authentication selection or session archive.
func TestLiveGeminiACP(t *testing.T) {
	if os.Getenv("COMMANDEM_LIVE_GEMINI_ACP") != "1" {
		t.Skip("set COMMANDEM_LIVE_GEMINI_ACP=1 for a live Gemini ACP smoke")
	}
	if os.Getenv("GEMINI_API_KEY") == "" && os.Getenv("GOOGLE_AI_STUDIO_API_KEY") == "" {
		t.Skip("no Gemini API key available")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "commandem"))
	t.Setenv("COMMANDEM_GEMINI_BIN", "/opt/homebrew/bin/gemini")
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	if err := os.MkdirAll(filepath.Join(home, ".gemini"), 0700); err != nil {
		t.Fatal(err)
	}
	settings := []byte(`{"security":{"auth":{"selectedType":"oauth-personal"}}}`)
	if err := os.WriteFile(filepath.Join(home, ".gemini", "settings.json"), settings, 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	var answer strings.Builder
	var result bool
	confirmed := false
	root := t.TempDir()
	decisions := make(chan decisionLine, 1)
	opts := ChatOpts{Project: "live-fixture", WorkingDir: root, Mode: "default", InteractiveApproval: true, approvalConversation: "live-conversation", approvalDecisions: decisions}
	_, err := runGeminiApprovalTurn(ctx, opts, "", "Use the write_file tool to create acp-smoke.txt in the current directory with exactly COMMANDEM_GEMINI_ACP_OK followed by a newline. Do not use a shell command.", func(e ChatEvent) {
		if e.Event == "delta" {
			answer.WriteString(e.Text)
		}
		if e.Event == "confirm" {
			confirmed = true
			decisions <- decisionLine{ConfirmID: e.ConfirmID, Decision: "allow"}
		}
		if e.Event == "result" {
			result = true
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	written, readErr := os.ReadFile(filepath.Join(root, "acp-smoke.txt"))
	if !confirmed || !result || readErr != nil || string(written) != "COMMANDEM_GEMINI_ACP_OK\n" {
		t.Fatalf("live ACP confirmed=%v result=%v read=%v content=%q response=%q", confirmed, result, readErr, string(written), answer.String())
	}
	unchanged, err := os.ReadFile(filepath.Join(home, ".gemini", "settings.json"))
	if err != nil || string(unchanged) != string(settings) {
		t.Fatalf("live API-key override changed user auth: %q %v", unchanged, err)
	}
}

// Live check 2026-11-11: both watched and unwatched turns printed session and
// then went silent for 120-150s with no error. A turn that gets no response
// from the CLI must end with a bounded, explicit error that carries stderr.
func TestGeminiACPSilentTurnEndsWithBoundedError(t *testing.T) {
	home := geminiACPFixture(t)
	t.Setenv("COMMANDEM_GEMINI_FIRST_RESPONSE_TIMEOUT", "2")
	exe, _ := os.Executable()
	wrapper := filepath.Join(home, "gemini-silent")
	body := "#!/bin/sh\nCOMMANDEM_GEMINI_ACP_SILENT=1 COMMANDEM_GEMINI_ACP_FIXTURE=1 COMMANDEM_GEMINI_ACP_ARGS=\"$*\" exec '" + strings.ReplaceAll(exe, "'", "'\\''") + "' -test.run=^TestGeminiACPFixture$\n"
	if err := os.WriteFile(wrapper, []byte(body), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_GEMINI_BIN", wrapper)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	start := time.Now()
	opts := ChatOpts{Project: "fixture", WorkingDir: t.TempDir(), Mode: "default", InteractiveApproval: true,
		approvalConversation: "silent", approvalDecisions: make(chan decisionLine)}
	_, err := runGeminiApprovalTurn(ctx, opts, "", "hi", func(ChatEvent) {})
	if err == nil {
		t.Fatal("a silent CLI must produce an error")
	}
	if time.Since(start) > 15*time.Second {
		t.Fatalf("not bounded: %v", time.Since(start))
	}
	if !strings.Contains(err.Error(), "no response") || !strings.Contains(err.Error(), "fixture retrying quota") {
		t.Fatalf("error lacks the explanation or stderr tail: %v", err)
	}
}

func TestGeminiWatchedImagesNegotiateAndKeepApprovals(t *testing.T) {
	for _, tc := range []struct {
		name, capability, decision, wantOption string
	}{
		{"allow", "true", "allow", "proceed_once"},
		{"deny", "true", "deny", "cancel"},
		{"false", "false", "deny", "cancel"},
		{"absent", "", "deny", "cancel"},
		{"image-only", "false", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			geminiACPFixture(t)
			root := t.TempDir()
			receipt := filepath.Join(root, "receipt.jsonl")
			t.Setenv("COMMANDEM_GEMINI_ACP_IMAGE_RECEIPT", receipt)
			t.Setenv("COMMANDEM_GEMINI_ACP_IMAGE_CAPABILITY", tc.capability)
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()

			input, supply := io.Pipe()
			output, emit := io.Pipe()
			defer input.Close()
			defer supply.Close()
			defer output.Close()
			done := make(chan error, 1)
			opts := ChatOpts{Project: "fixture", WorkingDir: root, Mode: "default", InteractiveApproval: true}
			go func() {
				err := ChatViaAgent(ctx, geminiAgent{}, opts, input, emit)
				_ = emit.Close()
				done <- err
			}()
			image := codexImageFixture(t, color.NRGBA{R: 255, A: 255})
			enc := json.NewEncoder(supply)
			started := make(chan error, 1)
			go func() {
				caption := "image caption"
				if tc.name == "image-only" {
					caption = ""
				}
				started <- enc.Encode(userTurn{Text: caption, Images: []string{image}})
			}()

			dec := json.NewDecoder(output)
			confirms, results, blocked, fallback := 0, 0, 0, 0
			sessionConfirmed := false
			var imageStates []bool
			for {
				var e ChatEvent
				if err := dec.Decode(&e); err == io.EOF {
					break
				} else if err != nil {
					t.Fatal(err)
				}
				if strings.Contains(e.Message+e.Text, "synthetic-raw-gemini-diagnostic") {
					t.Fatal("raw peer diagnostic appeared in chat")
				}
				switch e.Event {
				case "hello":
					for _, capability := range e.Capabilities {
						if capability == "images" {
							t.Fatal("watched hello advertised images before peer negotiation")
						}
					}
				case "session":
					sessionConfirmed = e.Session == "gemini-owned"
				case "capabilities":
					if !sessionConfirmed || e.Session != "gemini-owned" || e.Provider != "gemini" ||
						e.Account != "default" || e.ImagesAvailable == nil {
						t.Fatal("Gemini capability lacks confirmed session/account scope")
					}
					imageStates = append(imageStates, *e.ImagesAvailable)
				case "confirm":
					confirms++
					if tc.decision == "" {
						t.Fatal("unsupported image caused a permission request")
					}
					if err := enc.Encode(decisionLine{ConfirmID: e.ConfirmID, Decision: tc.decision}); err != nil {
						t.Fatal(err)
					}
				case "notice":
					if e.Text == "This agent does not accept images. Sent the text only." {
						fallback++
					}
				case "result":
					results++
					_ = supply.Close()
				case "error":
					if e.ErrorClass == chatErrorBlockedSend && strings.Contains(e.Message, "no part of this message was sent") {
						blocked++
					}
					_ = supply.Close()
				}
			}
			if err := <-started; err != nil {
				t.Fatal(err)
			}
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(receipt)
			if err != nil {
				t.Fatalf("watched Gemini did not initialize: %v (blocked=%d)", err, blocked)
			}
			requests := json.NewDecoder(bytes.NewReader(data))
			var methods []string
			var option string
			for {
				var msg acpRPC
				if err := requests.Decode(&msg); err == io.EOF {
					break
				} else if err != nil {
					t.Fatal(err)
				}
				if msg.Method != "" {
					methods = append(methods, msg.Method)
				}
				switch msg.Method {
				case "session/prompt":
					var params struct {
						SessionID string `json:"sessionId"`
						Prompt    []struct {
							Type, Text, MIMEType, Data string
						}
					}
					if err := json.Unmarshal(msg.Params, &params); err != nil ||
						params.SessionID != "gemini-owned" || len(params.Prompt) == 0 ||
						params.Prompt[0].Type != "text" || params.Prompt[0].Text != "image caption" ||
						params.Prompt[0].Data != "" {
						t.Fatal("watched Gemini did not receive the exact caption")
					}
					if tc.capability == "true" {
						if len(params.Prompt) != 2 || params.Prompt[1].Type != "image" ||
							params.Prompt[1].MIMEType != "image/png" || params.Prompt[1].Data != image {
							t.Fatal("watched Gemini did not receive the exact inline PNG")
						}
					} else if len(params.Prompt) != 1 {
						t.Fatal("Gemini fallback must send the caption alone once")
					}
				case "":
					if string(msg.ID) == "17" {
						var result struct {
							Outcome struct {
								OptionID string `json:"optionId"`
							}
						}
						if err := json.Unmarshal(msg.Result, &result); err != nil {
							t.Fatal(err)
						}
						option = result.Outcome.OptionID
					}
				}
			}
			if tc.wantOption == "" {
				if len(imageStates) != 0 {
					t.Fatalf("Gemini emitted capabilities before a session was confirmed: %v", imageStates)
				}
				if strings.Join(methods, ",") != "initialize" || option != "" || blocked != 1 || confirms != 0 || results != 0 {
					t.Fatalf("unsupported peer methods=%v option=%q confirms=%d results=%d blocked=%d", methods, option, confirms, results, blocked)
				}
			} else if strings.Join(methods, ",") != "initialize,session/new,session/prompt" ||
				option != tc.wantOption || confirms != 1 || results != 1 || blocked != 0 {
				t.Fatalf("supported peer methods=%v option=%q confirms=%d results=%d blocked=%d", methods, option, confirms, results, blocked)
			}
			switch {
			case tc.capability == "true":
				if fallback != 0 || len(imageStates) != 2 || !imageStates[0] || imageStates[1] {
					t.Fatalf("Gemini advertised capability states=%v notices=%d", imageStates, fallback)
				}
			case tc.wantOption != "":
				if fallback != 1 || len(imageStates) != 1 || imageStates[0] {
					t.Fatalf("Gemini declined capability states=%v notices=%d", imageStates, fallback)
				}
			case fallback != 0:
				t.Fatal("Gemini reported sending text for an image-only turn")
			}
		})
	}
}
