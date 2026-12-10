package agents

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
)

const runtimeAuthPrompt = "RUNTIME_AUTH_DELIVERY_CANARY"
const runtimeAuthDiagnostic = "authentication_error: fixture credential expired"

// This executable IS the provider, behind the normal binary override. It
// records request receipt before emitting provider protocol, not a callback.
// No real CLI, account, key, or network request is available in its environment.
func TestRuntimeAuthProviderFixture(t *testing.T) {
	if os.Getenv("COMMANDEM_G7_FIXTURE") != "1" {
		return
	}
	protocol, scenario := os.Getenv("COMMANDEM_G7_PROTOCOL"), os.Getenv("COMMANDEM_G7_SCENARIO")
	f, err := os.OpenFile(os.Getenv("COMMANDEM_G7_WITNESS"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		fmt.Fprintln(os.Stderr, "runtime-auth fixture witness:", err)
		os.Exit(11)
	}
	defer f.Close()
	executable, _ := os.Executable()
	witness := func(kind, prompt string) {
		if json.NewEncoder(f).Encode(map[string]any{"kind": kind, "protocol": protocol, "scenario": scenario,
			"executable": executable, "argv": os.Args, "prompt": prompt, "pid": os.Getpid(),
			"codex_home": os.Getenv("CODEX_HOME"), "claude_home": os.Getenv("CLAUDE_CONFIG_DIR"), "gemini_home": os.Getenv("GEMINI_CLI_HOME")}) != nil {
			os.Exit(12)
		}
	}
	witness("started", "")
	if protocol == "claude-live" && scenario == "startup-auth" {
		fmt.Fprintln(os.Stderr, runtimeAuthDiagnostic)
		os.Exit(1)
	}
	enc, dec := json.NewEncoder(os.Stdout), json.NewDecoder(os.Stdin)
	send := func(v any) {
		if enc.Encode(v) != nil {
			os.Exit(13)
		}
	}
	if protocol == "codex-rpc" || protocol == "gemini-acp" {
		for {
			var req struct {
				ID     json.RawMessage
				Method string
				Params json.RawMessage
			}
			if dec.Decode(&req) != nil {
				os.Exit(0)
			}
			reply := func(v any) { send(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": v}) }
			switch req.Method {
			case "initialize":
				if protocol == "codex-rpc" {
					reply(map[string]string{"userAgent": "runtime-auth-fixture"})
				} else {
					reply(map[string]any{"protocolVersion": 1, "agentCapabilities": map[string]any{}, "agentInfo": map[string]string{"name": "runtime-auth-fixture"}})
				}
			case "initialized":
			case "thread/start", "thread/resume":
				reply(map[string]any{"thread": map[string]string{"id": "auth-owned-thread"}})
			case "session/new":
				reply(map[string]string{"sessionId": "auth-owned-session"})
			case "turn/start", "session/prompt":
				var p struct {
					Input  []struct{ Text string }
					Prompt []struct{ Text string }
				}
				if json.Unmarshal(req.Params, &p) != nil {
					os.Exit(14)
				}
				prompt := ""
				if len(p.Input) == 1 {
					prompt = p.Input[0].Text
				}
				if len(p.Prompt) == 1 {
					prompt = p.Prompt[0].Text
				}
				if prompt != runtimeAuthPrompt {
					os.Exit(15)
				}
				witness("request_received", prompt)
				if scenario == "recovered-retry" && protocol == "codex-rpc" {
					data, _ := os.ReadFile(os.Getenv("COMMANDEM_G7_WITNESS"))
					if bytes.Count(data, []byte(`"kind":"request_received"`)) == 1 {
						send(map[string]any{"jsonrpc": "2.0", "id": req.ID, "error": map[string]any{"code": -32000, "message": "model overloaded; authentication_error diagnostic from rejected attempt"}})
						continue
					}
				}
				if scenario == "auth" || scenario == "unsupported" {
					message := runtimeAuthDiagnostic
					if protocol == "gemini-acp" {
						message = "Authentication required."
					}
					if scenario == "unsupported" {
						message = "unauthorized_client: provider rejected this OAuth client"
					}
					send(map[string]any{"jsonrpc": "2.0", "id": req.ID, "error": map[string]any{"code": -32000, "message": message}})
					continue
				}
				if protocol == "codex-rpc" {
					reply(map[string]any{"turn": map[string]string{"id": "auth-owned-turn"}})
					send(map[string]any{"method": "item/completed", "params": map[string]any{"threadId": "auth-owned-thread", "turnId": "auth-owned-turn", "item": map[string]string{"type": "agentMessage", "id": "answer", "text": runtimeAuthDiagnostic}}})
					send(map[string]any{"method": "turn/completed", "params": map[string]any{"threadId": "auth-owned-thread", "turn": map[string]string{"id": "auth-owned-turn", "status": "completed"}}})
				} else {
					send(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{"sessionId": "auth-owned-session", "update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]string{"type": "text", "text": runtimeAuthDiagnostic}}}})
					reply(map[string]string{"stopReason": "end_turn"})
				}
			case "session/cancel":
			default:
				os.Exit(16)
			}
		}
	}
	prompt := ""
	if protocol == "claude-live" {
		var turn struct {
			Message struct{ Content []struct{ Type, Text string } }
		}
		if dec.Decode(&turn) != nil {
			os.Exit(17)
		}
		if len(turn.Message.Content) == 1 && turn.Message.Content[0].Type == "text" {
			prompt = turn.Message.Content[0].Text
		}
	} else {
		for _, arg := range os.Args {
			if arg == runtimeAuthPrompt {
				prompt = arg
			}
		}
	}
	if prompt != runtimeAuthPrompt {
		os.Exit(18)
	}
	witness("request_received", prompt)
	if protocol == "claude-live" {
		if scenario == "api-retry-notice" {
			for _, attempt := range []int{1, 2} {
				send(map[string]any{"type": "system", "subtype": "api_retry", "attempt": attempt, "max_retries": 3, "retry_delay_ms": 500, "error_status": 529, "error": runtimeAuthDiagnostic})
			}
			send(map[string]any{"type": "result", "subtype": "success", "is_error": false, "result": "Recovered."})
			os.Exit(0)
		}
		if scenario == "duplicate-auth" {
			for range 2 {
				send(map[string]any{"type": "result", "is_error": true, "result": runtimeAuthDiagnostic})
			}
			os.Exit(0)
		}
		if scenario == "held-auth" || scenario == "held-lookalikes" || scenario == "held-double-auth" {
			if scenario == "held-auth" || scenario == "held-double-auth" {
				send(map[string]any{"type": "result", "is_error": true, "result": runtimeAuthDiagnostic})
			} else {
				send(map[string]any{"type": "assistant", "message": map[string]any{"role": "assistant", "content": []map[string]string{{"type": "text", "text": runtimeAuthDiagnostic}}}})
				send(map[string]any{"type": "system", "subtype": "api_retry", "error": runtimeAuthDiagnostic})
				send(map[string]any{"type": "result", "is_error": false, "result": runtimeAuthDiagnostic})
			}
			var second struct {
				Message struct{ Content []struct{ Type, Text string } }
			}
			if dec.Decode(&second) != nil || len(second.Message.Content) != 1 || second.Message.Content[0].Text != runtimeAuthPrompt {
				os.Exit(21)
			}
			witness("request_received", runtimeAuthPrompt)
			if scenario == "held-double-auth" {
				send(map[string]any{"type": "result", "is_error": true, "result": runtimeAuthDiagnostic})
			} else {
				send(map[string]any{"type": "result", "is_error": false, "result": "healthy second turn"})
			}
			os.Exit(0)
		}
		if scenario == "auth-zero" {
			send(map[string]any{"type": "result", "subtype": "error_during_execution", "result": runtimeAuthDiagnostic, "is_error": true})
			os.Exit(0)
		}
		if scenario == "auth" {
			fmt.Fprintln(os.Stderr, runtimeAuthDiagnostic)
			os.Exit(1)
		}
		send(map[string]any{"type": "result", "subtype": "success", "result": runtimeAuthDiagnostic, "is_error": false})
		os.Exit(0)
	}
	if protocol == "claude-headless" {
		send(map[string]any{"type": "result", "subtype": "success", "result": runtimeAuthDiagnostic, "is_error": scenario == "auth"})
		os.Exit(0)
	}
	if protocol == "codex-exec" {
		if scenario == "stderr-network-final" || scenario == "stderr-auth-final" {
			first, last := runtimeAuthDiagnostic, "connection reset"
			if scenario == "stderr-auth-final" {
				first, last = last, first
			}
			fmt.Fprintln(os.Stderr, first)
			fmt.Fprintln(os.Stderr, last)
			os.Exit(1)
		}
		if scenario == "missing" {
			os.Exit(0)
		}
		if scenario == "cancel" || scenario == "timeout" {
			send(map[string]any{"type": "turn.failed", "error": map[string]string{"message": runtimeAuthDiagnostic}})
			send(map[string]any{"type": "item.completed", "item": map[string]string{"type": "agent_message", "text": "fixture waiting"}})
			time.Sleep(time.Minute)
			os.Exit(20)
		}
		if scenario == "network" || scenario == "quota" || scenario == "capacity" {
			diagnostic := map[string]string{"network": "connection reset", "quota": "quota exceeded: authentication_error", "capacity": "model overloaded"}[scenario]
			send(map[string]any{"type": "turn.failed", "error": map[string]string{"message": diagnostic}})
			os.Exit(1)
		}
		if scenario == "tool-text" {
			send(map[string]any{"type": "item.completed", "item": map[string]string{"type": "command_execution", "command": "echo authentication_error", "aggregated_output": runtimeAuthDiagnostic, "status": "completed"}})
		}
		if scenario == "auth" || scenario == "recovered-error" {
			send(map[string]any{"type": "turn.failed", "error": map[string]string{"message": runtimeAuthDiagnostic}})
			if scenario == "auth" {
				os.Exit(1)
			}
		}
		send(map[string]any{"type": "item.completed", "item": map[string]string{"type": "agent_message", "text": runtimeAuthDiagnostic}})
		send(map[string]any{"type": "turn.completed", "usage": map[string]int{"input_tokens": 1, "output_tokens": 1}})
	} else if protocol == "gemini-exec" {
		send(map[string]any{"type": "message", "role": "assistant", "content": runtimeAuthDiagnostic})
		if scenario == "auth" {
			send(map[string]any{"type": "result", "status": "error", "error": map[string]string{"message": runtimeAuthDiagnostic}})
		} else {
			send(map[string]any{"type": "result", "status": "success"})
		}
	} else {
		os.Exit(19)
	}
	os.Exit(0)
}

func runtimeAuthFake(t *testing.T, protocol, scenario string) (string, string) {
	if protocol == "gemini-acp" && runtime.GOOS != "darwin" {
		t.Skip("Gemini ACP approvals require the macOS sandbox")
	}
	t.Helper()
	root := t.TempDir()
	home, state := filepath.Join(root, "home"), filepath.Join(root, "provider")
	for _, dir := range []string{home, state} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(root, "commandem"))
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_NODE_RUNNER", "")
	t.Setenv("COMMANDEM_EGRESS_SANDBOX", "")
	t.Setenv("COMMANDEM_SANDBOX_WRITABLE", "")
	t.Setenv("GEMINI_API_KEY", "")
	t.Setenv("GOOGLE_AI_STUDIO_API_KEY", "")
	t.Setenv("COMMANDEM_G7_PROTOCOL", protocol)
	t.Setenv("COMMANDEM_G7_SCENARIO", scenario)
	if protocol == "claude-headless" {
		// A raw Account label is not identity proof. The headless contract
		// receives this actual registry-selected home, independently witnessed
		// in the executable child, before a profile remedy assertion is valid.
		profile, err := agentaccount.Add("claude", "work")
		if err != nil {
			t.Fatal(err)
		}
		state = profile.Home
	}
	witness := filepath.Join(root, "delivery.jsonl")
	if protocol == "gemini-acp" {
		// The production ACP sandbox permits only the workspace and Gemini's
		// own state tree to be written. Evidence belongs inside that tree;
		// changing the confinement itself would invalidate this instrument.
		witness = filepath.Join(state, ".gemini", "delivery.jsonl")
		if err := os.MkdirAll(filepath.Dir(witness), 0700); err != nil {
			t.Fatal(err)
		}
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	wrapper := filepath.Join(root, "provider-fake")
	q := singleQuote
	body := "#!/bin/sh\nexec /usr/bin/env -i PATH=/usr/bin:/bin HOME=\"$HOME\" COMMANDEM_HOME=\"$COMMANDEM_HOME\" CODEX_HOME=\"${CODEX_HOME-}\" CLAUDE_CONFIG_DIR=\"${CLAUDE_CONFIG_DIR-}\" GEMINI_CLI_HOME=\"${GEMINI_CLI_HOME-}\" COMMANDEM_G7_FIXTURE=1 COMMANDEM_G7_PROTOCOL=" + q(protocol) + " COMMANDEM_G7_SCENARIO=" + q(scenario) + " COMMANDEM_G7_WITNESS=" + q(witness) + " " + q(exe) + " -test.run=^TestRuntimeAuthProviderFixture$ -- \"$@\"\n"
	if err := os.WriteFile(wrapper, []byte(body), 0700); err != nil {
		t.Fatal(err)
	}
	provider := strings.Split(protocol, "-")[0]
	switch provider {
	case "codex":
		t.Setenv("COMMANDEM_CODEX_BIN", wrapper)
		t.Setenv("CODEX_HOME", state)
	case "gemini":
		t.Setenv("COMMANDEM_GEMINI_BIN", wrapper)
		t.Setenv("GEMINI_CLI_HOME", state)
	case "claude":
		t.Setenv("COMMANDEM_CLAUDE_BIN", wrapper)
		t.Setenv("CLAUDE_CONFIG_DIR", state)
	default:
		t.Fatal("unsupported fixture")
	}
	return state, witness
}

func assertRuntimeAuthDelivery(t *testing.T, path, protocol, expectedHome string) {
	assertRuntimeAuthDeliveryN(t, path, protocol, expectedHome, 1)
}
func assertRuntimeAuthDeliveryN(t *testing.T, path, protocol, expectedHome string, want int) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("INVALID: provider witness missing: %v", err)
	}
	t.Logf("fixture delivery evidence: %s", b)
	received := 0
	for _, line := range bytes.Split(bytes.TrimSpace(b), []byte("\n")) {
		var v struct{ Kind, Protocol, Prompt, Executable, CodexHome, ClaudeHome, GeminiHome string }
		// Homes use explicit wire names rather than Go's untagged matching.
		var homes map[string]json.RawMessage
		if json.Unmarshal(line, &v) != nil || json.Unmarshal(line, &homes) != nil {
			t.Fatal("INVALID witness")
		}
		if v.Kind != "request_received" {
			continue
		}
		received++
		exe, _ := os.Executable()
		if v.Protocol != protocol || v.Prompt != runtimeAuthPrompt || v.Executable != exe {
			t.Fatalf("INVALID delivery: %s", line)
		}
		key := strings.Split(protocol, "-")[0] + "_home"
		var actualHome string
		_ = json.Unmarshal(homes[key], &actualHome)
		if actualHome != expectedHome {
			t.Fatalf("INVALID profile home %q, want %q", actualHome, expectedHome)
		}
	}
	if received != want {
		t.Fatalf("INVALID request count %d, want %d", received, want)
	}
}

// A watched desktop turn keeps its input open. EOF is Stop, not a request to
// wait for the current provider. Close only when the real owner emits a final
// result/error; the deadline remains the failure backstop, not the oracle.
type runtimeAuthOutput struct {
	bytes.Buffer
	input     *io.PipeWriter
	onWaiting func()
}

func (w *runtimeAuthOutput) Write(p []byte) (int, error) {
	n, err := w.Buffer.Write(p)
	if w.onWaiting != nil && bytes.Contains(p, []byte("fixture waiting")) {
		w.onWaiting()
	}
	var e ChatEvent
	if json.Unmarshal(p, &e) == nil && (e.Event == "result" || e.Event == "error") {
		_ = w.input.Close()
	}
	return n, err
}

func runRuntimeAuthWatched(ctx context.Context, agent TurnAgent, opts ChatOpts, out *bytes.Buffer) error {
	input, writer := io.Pipe()
	defer input.Close()
	defer writer.Close()
	sent := make(chan struct{})
	go func() {
		defer close(sent)
		_, _ = io.WriteString(writer, "{\"text\":\""+runtimeAuthPrompt+"\"}\n")
	}()
	output := &runtimeAuthOutput{input: writer}
	err := ChatViaAgent(ctx, agent, opts, input, output)
	_ = input.Close()
	<-sent
	_, _ = out.Write(output.Bytes())
	return err
}

// Baseline tests compile against existing public owner APIs. Missing callbacks
// or profile remedies count as RED only after real fake-delivery is established.
func TestRuntimeAuthFinalProviderFailures(t *testing.T) {
	for _, protocol := range []string{"codex-exec", "gemini-exec", "codex-rpc", "gemini-acp", "claude-headless", "claude-live"} {
		t.Run(protocol, func(t *testing.T) {
			state, witness := runtimeAuthFake(t, protocol, "auth")
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			var mu sync.Mutex
			var alerts []string
			old := OnAuthFailure
			OnAuthFailure = func(agent, _ string) { mu.Lock(); alerts = append(alerts, agent); mu.Unlock() }
			t.Cleanup(func() { OnAuthFailure = old })
			provider := strings.Split(protocol, "-")[0]
			opts := ChatOpts{Project: "auth-fixture", WorkingDir: t.TempDir(), AgentHome: state, Account: "work", PrivacyAcknowledged: true}
			var out bytes.Buffer
			var runErr error
			if protocol == "claude-headless" {
				_, _, _, runErr = runClaudeTurnAt(ctx, opts.WorkingDir, runtimeAuthPrompt, "plan", "", "", "", 0, false, nil, "work", state)
			} else if protocol == "claude-live" {
				runErr = Chat(ctx, opts, strings.NewReader("{\"text\":\""+runtimeAuthPrompt+"\"}\n"), &out)
			} else {
				opts.InteractiveApproval = strings.HasSuffix(protocol, "rpc") || strings.HasSuffix(protocol, "acp")
				a, _ := LookupTurnAgent(provider)
				runErr = runRuntimeAuthWatched(ctx, a, opts, &out)
			}
			t.Logf("owned runtime returned err=%v stream=%s", runErr, out.String())
			assertRuntimeAuthDelivery(t, witness, protocol, state)
			if ctx.Err() != nil {
				t.Fatalf("INVALID: fixture deadline: %v", ctx.Err())
			}
			if runErr == nil && !strings.Contains(out.String(), `"event":"error"`) {
				t.Fatal("INVALID: missing authoritative final failure")
			}
			mu.Lock()
			defer mu.Unlock()
			if len(alerts) != 1 || alerts[0] != provider {
				t.Errorf("final %s failure alerts=%v, want exactly [%s]", protocol, alerts, provider)
			}
			if protocol == "claude-headless" && (runErr == nil || !strings.Contains(runErr.Error(), "--account work")) {
				t.Errorf("known work profile remedy missing: %v", runErr)
			}
		})
	}
}

func TestRuntimeAuthSuccessfulLookalikesDoNotAlert(t *testing.T) {
	for _, protocol := range []string{"codex-exec", "gemini-exec", "codex-rpc", "gemini-acp", "claude-headless", "claude-live"} {
		t.Run(protocol, func(t *testing.T) {
			state, witness := runtimeAuthFake(t, protocol, "healthy")
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			var mu sync.Mutex
			calls := 0
			old := OnAuthFailure
			OnAuthFailure = func(_, _ string) { mu.Lock(); calls++; mu.Unlock() }
			t.Cleanup(func() { OnAuthFailure = old })
			opts := ChatOpts{Project: "auth-fixture", WorkingDir: t.TempDir(), AgentHome: state, Account: "work", PrivacyAcknowledged: true}
			var out bytes.Buffer
			var err error
			if protocol == "claude-headless" {
				_, _, _, err = runClaudeTurnAt(ctx, opts.WorkingDir, runtimeAuthPrompt, "plan", "", "", "", 0, false, nil, "work", state)
			} else if protocol == "claude-live" {
				err = Chat(ctx, opts, strings.NewReader("{\"text\":\""+runtimeAuthPrompt+"\"}\n"), &out)
			} else {
				opts.InteractiveApproval = strings.HasSuffix(protocol, "rpc") || strings.HasSuffix(protocol, "acp")
				a, _ := LookupTurnAgent(strings.Split(protocol, "-")[0])
				err = runRuntimeAuthWatched(ctx, a, opts, &out)
			}
			t.Logf("owned runtime returned err=%v stream=%s", err, out.String())
			assertRuntimeAuthDelivery(t, witness, protocol, state)
			if err != nil || ctx.Err() != nil || (protocol != "claude-headless" && !strings.Contains(out.String(), `"event":"result"`)) {
				t.Fatalf("INVALID healthy outcome: %v %s", err, out.String())
			}
			mu.Lock()
			defer mu.Unlock()
			if calls != 0 {
				t.Fatalf("successful model text produced %d false auth alerts", calls)
			}
		})
	}
}

func TestRuntimeAuthFinalOwnerOpposites(t *testing.T) {
	for _, scenario := range []string{"recovered-error", "network", "quota", "capacity", "tool-text", "cancel", "timeout", "missing"} {
		t.Run(scenario, func(t *testing.T) {
			state, witness := runtimeAuthFake(t, "codex-exec", scenario)
			bound := 20 * time.Second
			if scenario == "timeout" {
				bound = 4 * time.Second
			}
			ctx, cancel := context.WithTimeout(t.Context(), bound)
			defer cancel()
			input, writer := io.Pipe()
			defer input.Close()
			defer writer.Close()
			sent := make(chan struct{})
			go func() { defer close(sent); _, _ = io.WriteString(writer, "{\"text\":\""+runtimeAuthPrompt+"\"}\n") }()
			calls := 0
			old, typed := OnAuthFailure, OnAuthFailureNotice
			OnAuthFailure = nil
			OnAuthFailureNotice = func(AuthFailureNotice) { calls++ }
			defer func() { OnAuthFailure, OnAuthFailureNotice = old, typed }()
			output := &runtimeAuthOutput{input: writer}
			if scenario == "cancel" {
				output.onWaiting = cancel
			}

			a, _ := LookupTurnAgent("codex")
			err := ChatViaAgent(ctx, a, ChatOpts{Project: "auth-fixture", WorkingDir: t.TempDir(), AgentHome: state, PrivacyAcknowledged: true}, input, output)
			_ = input.Close()
			<-sent
			t.Logf("scenario %s err %v output %s", scenario, err, output.String())
			assertRuntimeAuthDelivery(t, witness, "codex-exec", state)
			if calls != 0 {
				t.Fatalf("nonfinal/non-auth failure emitted %d notices", calls)
			}
		})
	}
}

func TestRuntimeAuthRecoveredRetryDoesNotAlert(t *testing.T) {
	state, witness := runtimeAuthFake(t, "codex-rpc", "recovered-retry")
	t.Setenv("COMMANDEM_CHAT_RECONNECT_BASE_MS", "1")
	t.Setenv("COMMANDEM_CHAT_RECONNECT_MAX_MS", "1")
	t.Setenv("COMMANDEM_CHAT_RECONNECT_MAX_ATTEMPTS", "1")
	t.Setenv("COMMANDEM_CHAT_RECONNECT_PROBE", "0")
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	old, typed := OnAuthFailure, OnAuthFailureNotice
	defer func() { OnAuthFailure, OnAuthFailureNotice = old, typed }()
	calls := 0
	OnAuthFailure = nil
	OnAuthFailureNotice = func(AuthFailureNotice) { calls++ }
	a, _ := LookupTurnAgent("codex")
	var out bytes.Buffer
	err := runRuntimeAuthWatched(ctx, a, ChatOpts{Project: "auth-fixture", WorkingDir: t.TempDir(), AgentHome: state, InteractiveApproval: true, PrivacyAcknowledged: true}, &out)
	assertRuntimeAuthDeliveryN(t, witness, "codex-rpc", state, 2)
	if err != nil || ctx.Err() != nil || !strings.Contains(out.String(), `"event":"result"`) || !strings.Contains(out.String(), `"event":"reconnecting"`) {
		t.Fatalf("INVALID retry outcome: %v %s", err, out.String())
	}
	if calls != 0 {
		t.Fatalf("recovered attempt produced %d notices", calls)
	}
}

func TestRuntimeAuthTypedNamedAndUnknownProof(t *testing.T) {
	for _, scenario := range []string{"named", "unbound"} {
		t.Run(scenario, func(t *testing.T) {
			_, witness := runtimeAuthFake(t, "codex-exec", "auth")
			p, err := agentaccount.Add("codex", "work.B")
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			old, typed := OnAuthFailure, OnAuthFailureNotice
			defer func() { OnAuthFailure, OnAuthFailureNotice = old, typed }()
			var notices []AuthFailureNotice
			legacy := 0
			OnAuthFailure = func(string, string) { legacy++ }
			OnAuthFailureNotice = func(n AuthFailureNotice) { notices = append(notices, n) }
			opts := ChatOpts{Project: "auth-fixture", WorkingDir: t.TempDir(), AgentHome: p.Home, Account: "work.B", PrivacyAcknowledged: true}
			if scenario == "named" {
				opts.AccountSource = "flag"
			}
			a, _ := LookupTurnAgent("codex")
			var out bytes.Buffer
			_ = runRuntimeAuthWatched(ctx, a, opts, &out)
			assertRuntimeAuthDelivery(t, witness, "codex-exec", p.Home)
			if ctx.Err() != nil || len(notices) != 1 || legacy != 0 {
				t.Fatalf("outcome notices=%+v legacy=%d err=%v", notices, legacy, ctx.Err())
			}
			want := ""
			if scenario == "named" {
				want = "work.B"
			}
			if notices[0].Profile != want {
				t.Fatalf("%+v want %q", notices[0], want)
			}
		})
	}
}

func TestRuntimeAuthHeadlessAdapterBoundary(t *testing.T) {
	for _, protocol := range []string{"codex-exec", "gemini-exec"} {
		scenarios := []string{"auth", "healthy"}
		if protocol == "codex-exec" {
			scenarios = append(scenarios, "recovered-error")
		}
		for _, scenario := range scenarios {
			t.Run(protocol+scenario, func(t *testing.T) {
				state, witness := runtimeAuthFake(t, protocol, scenario)
				ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
				defer cancel()
				old, typed := OnAuthFailure, OnAuthFailureNotice
				defer func() { OnAuthFailure, OnAuthFailureNotice = old, typed }()
				calls := 0
				OnAuthFailure = nil
				OnAuthFailureNotice = func(AuthFailureNotice) { calls++ }
				a, _ := LookupTurnAgent(strings.Split(protocol, "-")[0])
				_, _, _, err := UnattendedTurnWithAccount(ctx, a, "auth-fixture", t.TempDir(), "", "", runtimeAuthPrompt, "", "work", state)
				assertRuntimeAuthDelivery(t, witness, protocol, state)
				if ctx.Err() != nil {
					t.Fatalf("INVALID deadline: %v", ctx.Err())
				}
				want := 0
				if scenario == "auth" {
					want = 1
				}
				if calls != want {
					t.Fatalf("calls %d want %d err=%v", calls, want, err)
				}
			})
		}
	}
}

func TestRuntimeAuthTypedProviderEdgeFailures(t *testing.T) {
	for _, tc := range []struct{ protocol, scenario, reason string }{{"gemini-acp", "unsupported", "oauth_client_unsupported"}, {"claude-live", "auth-zero", "authentication_failed"}} {
		t.Run(tc.protocol, func(t *testing.T) {
			state, witness := runtimeAuthFake(t, tc.protocol, tc.scenario)
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			old, typed := OnAuthFailure, OnAuthFailureNotice
			defer func() { OnAuthFailure, OnAuthFailureNotice = old, typed }()
			var notices []AuthFailureNotice
			OnAuthFailure = nil
			OnAuthFailureNotice = func(n AuthFailureNotice) { notices = append(notices, n) }
			opts := ChatOpts{Project: "auth-fixture", WorkingDir: t.TempDir(), AgentHome: state, PrivacyAcknowledged: true, InteractiveApproval: true}
			var out bytes.Buffer
			if tc.protocol == "claude-live" {
				_ = Chat(ctx, opts, strings.NewReader("{\"text\":\""+runtimeAuthPrompt+"\"}\n"), &out)
			} else {
				a, _ := LookupTurnAgent("gemini")
				_ = runRuntimeAuthWatched(ctx, a, opts, &out)
			}
			assertRuntimeAuthDelivery(t, witness, tc.protocol, state)
			if ctx.Err() != nil || !strings.Contains(out.String(), `"event":"error"`) {
				t.Fatalf("INVALID final failure %v %s", ctx.Err(), out.String())
			}
			if len(notices) != 1 || notices[0].Reason != tc.reason {
				t.Fatalf("notices %+v", notices)
			}
			if tc.scenario == "unsupported" && strings.Contains(notices[0].Remedy(), "--sign-in") {
				t.Fatal(notices[0].Remedy())
			}
		})
	}
}

func TestRuntimeAuthLocalRefusalsNeverAlert(t *testing.T) {
	for _, mode := range []string{"watched", "headless"} {
		for _, cause := range []string{"privacy", "busy", "start"} {
			t.Run(mode+cause, func(t *testing.T) {
				_, witness := runtimeAuthFake(t, "codex-exec", "healthy")
				if err := os.MkdirAll(os.Getenv("COMMANDEM_HOME"), 0700); err != nil {
					t.Fatal(err)
				}
				dir := t.TempDir()
				opts := ChatOpts{Project: "local-refusal", WorkingDir: dir, Account: "authentication_error", PrivacyAcknowledged: cause != "privacy"}
				if cause == "privacy" {
					if err := os.WriteFile(filepath.Join(dir, "commandem.toml"), []byte("name = \"local-refusal\"\n[privacy]\nclassification = \"restricted\"\n"), 0600); err != nil {
						t.Fatal(err)
					}
				} else if cause == "busy" {
					t.Setenv("COMMANDEM_MAX_AGENTS", "1")
					release, err := Acquire(t.TempDir(), "authentication_error", "held-local-slot")
					if err != nil {
						t.Fatal(err)
					}
					defer release()
				} else {
					bin := filepath.Join(t.TempDir(), "authentication_error")
					if err := os.WriteFile(bin, []byte("#!/definitely-missing-g7-interpreter\n"), 0700); err != nil {
						t.Fatal(err)
					}
					t.Setenv("COMMANDEM_CODEX_BIN", bin)
				}
				old, typed := OnAuthFailure, OnAuthFailureNotice
				defer func() { OnAuthFailure, OnAuthFailureNotice = old, typed }()
				calls := 0
				OnAuthFailure = nil
				OnAuthFailureNotice = func(AuthFailureNotice) { calls++ }
				ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
				defer cancel()
				a, _ := LookupTurnAgent("codex")
				var out bytes.Buffer
				var err error
				if mode == "watched" {
					err = runRuntimeAuthWatched(ctx, a, opts, &out)
				} else {
					_, _, _, err = UnattendedTurnWithAccount(ctx, a, opts.Project, opts.WorkingDir, "", "", runtimeAuthPrompt, "", opts.Account, "")
				}
				detail := out.String()
				if err != nil {
					detail += err.Error()
				}
				if ctx.Err() != nil || !strings.Contains(detail, "authentication_error") || !(strings.Contains(detail, "privacy gate") || strings.Contains(detail, "busy") || strings.Contains(detail, "fork/exec")) {
					t.Fatalf("INVALID local refusal: %v %s", ctx.Err(), detail)
				}
				if _, err := os.Stat(witness); !os.IsNotExist(err) {
					t.Fatalf("INVALID: provider fixture started despite local refusal: %v", err)
				}
				if calls != 0 {
					t.Errorf("OWN REGRESSION: %s %s local refusal emitted %d provider auth notices with ZERO provider start", mode, cause, calls)
				}
			})
		}
	}
}

type runtimeAuthLiveOutput struct {
	bytes.Buffer
	terminals chan ChatEvent
}

func (w *runtimeAuthLiveOutput) Write(p []byte) (int, error) {
	n, err := w.Buffer.Write(p)
	var e ChatEvent
	if json.Unmarshal(p, &e) == nil && (e.Event == "result" || e.Event == "error") {
		w.terminals <- e
	}
	return n, err
}

func TestRuntimeAuthPersistentOwnedTerminalBeforeEOF(t *testing.T) {
	for _, scenario := range []string{"held-auth", "held-lookalikes", "held-double-auth"} {
		t.Run(scenario, func(t *testing.T) {
			state, witness := runtimeAuthFake(t, "claude-live", scenario)
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			input, writer := io.Pipe()
			defer input.Close()
			defer writer.Close()
			var mu sync.Mutex
			calls := 0
			old, typed := OnAuthFailure, OnAuthFailureNotice
			defer func() { OnAuthFailure, OnAuthFailureNotice = old, typed }()
			OnAuthFailure = nil
			OnAuthFailureNotice = func(AuthFailureNotice) { mu.Lock(); calls++; mu.Unlock() }
			output := &runtimeAuthLiveOutput{terminals: make(chan ChatEvent, 4)}
			observed := make(chan []string, 1)
			go func() {
				var failures []string
				wire := "{\"text\":\"" + runtimeAuthPrompt + "\"}\n"
				if _, err := io.WriteString(writer, wire); err != nil {
					failures = append(failures, "INVALID first input: "+err.Error())
					observed <- failures
					return
				}
				select {
				case first := <-output.terminals:
					want := 0
					if scenario == "held-auth" || scenario == "held-double-auth" {
						want = 1
						if first.Event != "error" {
							failures = append(failures, "INVALID first terminal not failed")
						}
					}
					mu.Lock()
					got := calls
					mu.Unlock()
					if got != want {
						failures = append(failures, fmt.Sprintf("OWN GAP at processed native terminal / waiting-input owner boundary BEFORE second input and EOF: notices=%d want=%d", got, want))
					}
				case <-ctx.Done():
					failures = append(failures, "INVALID first terminal deadline")
					_ = writer.Close()
					observed <- failures
					return
				}
				if _, err := io.WriteString(writer, wire); err != nil {
					failures = append(failures, "INVALID second input: "+err.Error())
					observed <- failures
					return
				}
				select {
				case second := <-output.terminals:
					if (scenario != "held-double-auth" && second.Event != "result") || (scenario == "held-double-auth" && second.Event != "error") {
						failures = append(failures, "INVALID second terminal not healthy")
					}
				case <-ctx.Done():
					failures = append(failures, "INVALID second terminal deadline")
				}
				_ = writer.Close()
				observed <- failures
			}()
			err := Chat(ctx, ChatOpts{Project: "auth-fixture", WorkingDir: t.TempDir(), AgentHome: state, PrivacyAcknowledged: true}, input, output)
			for _, failure := range <-observed {
				t.Error(failure)
			}
			assertRuntimeAuthDeliveryN(t, witness, "claude-live", state, 2)
			if err != nil || ctx.Err() != nil {
				t.Fatalf("INVALID held-open controller closure: %v %v", err, ctx.Err())
			}
			mu.Lock()
			got := calls
			mu.Unlock()
			want := 0
			if scenario == "held-auth" || scenario == "held-double-auth" {
				want = 1
			}
			if scenario == "held-double-auth" {
				want = 2
			}
			if got != want {
				t.Errorf("healthy turn erased/repeated prior auth result: notices=%d want%d", got, want)
			}
		})
	}
}

func TestRuntimeAuthDuplicateAndStartupFinalBoundaries(t *testing.T) {
	for _, scenario := range []string{"duplicate-auth", "startup-auth"} {
		t.Run(scenario, func(t *testing.T) {
			state, witness := runtimeAuthFake(t, "claude-live", scenario)
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			old, typed := OnAuthFailure, OnAuthFailureNotice
			defer func() { OnAuthFailure, OnAuthFailureNotice = old, typed }()
			calls := 0
			OnAuthFailure = nil
			OnAuthFailureNotice = func(AuthFailureNotice) { calls++ }
			input := "{\"text\":\"" + runtimeAuthPrompt + "\"}\n"
			if scenario == "startup-auth" {
				input = ""
			}
			var out bytes.Buffer
			err := Chat(ctx, ChatOpts{Project: "auth-fixture", WorkingDir: t.TempDir(), AgentHome: state, PrivacyAcknowledged: true}, strings.NewReader(input), &out)
			if ctx.Err() != nil {
				t.Fatalf("INVALID deadline: %v", ctx.Err())
			}
			if scenario == "duplicate-auth" {
				assertRuntimeAuthDelivery(t, witness, "claude-live", state)
			} else {
				data, e := os.ReadFile(witness)
				if e != nil || bytes.Count(data, []byte(`"kind":"started"`)) != 1 || bytes.Contains(data, []byte("request_received")) {
					t.Fatalf("INVALID startup witness: %v %s", e, data)
				}
				if err == nil || !strings.Contains(out.String(), `"event":"error"`) {
					t.Fatalf("INVALID startup final error: %v %s", err, out.String())
				}
			}
			if calls != 1 {
				t.Errorf("final owner boundary notices=%d want exactly1 (defensive duplicate instrument; no real duplicate observed)", calls)
			}
		})
	}
}

func TestRuntimeAuthExecFinalStderrOnly(t *testing.T) {
	for _, scenario := range []string{"stderr-network-final", "stderr-auth-final"} {
		t.Run(scenario, func(t *testing.T) {
			state, witness := runtimeAuthFake(t, "codex-exec", scenario)
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			old, typed := OnAuthFailure, OnAuthFailureNotice
			defer func() { OnAuthFailure, OnAuthFailureNotice = old, typed }()
			calls := 0
			OnAuthFailure = nil
			OnAuthFailureNotice = func(AuthFailureNotice) { calls++ }
			a, _ := LookupTurnAgent("codex")
			var out bytes.Buffer
			_ = runRuntimeAuthWatched(ctx, a, ChatOpts{Project: "auth-fixture", WorkingDir: t.TempDir(), AgentHome: state, PrivacyAcknowledged: true}, &out)
			assertRuntimeAuthDelivery(t, witness, "codex-exec", state)
			if ctx.Err() != nil || !strings.Contains(out.String(), `"event":"error"`) {
				t.Fatalf("INVALID final exec failure %v %s", ctx.Err(), out.String())
			}
			want := 0
			if scenario == "stderr-auth-final" {
				want = 1
			}
			if calls != want {
				t.Errorf("earlier stderr diagnostic overrode final native cause: calls=%d want%d", calls, want)
			}
		})
	}
}

func TestClaudeAPIRetryNoticeThroughChat(t *testing.T) {
	state, witness := runtimeAuthFake(t, "claude-live", "api-retry-notice")
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	input, writer := io.Pipe()
	defer input.Close()
	defer writer.Close()
	go func() { _, _ = io.WriteString(writer, "{\"text\":\""+runtimeAuthPrompt+"\"}\n") }()
	out := &runtimeAuthOutput{input: writer}
	err := Chat(ctx, ChatOpts{Project: "auth-fixture", WorkingDir: t.TempDir(), AgentHome: state, PrivacyAcknowledged: true}, input, out)
	assertRuntimeAuthDelivery(t, witness, "claude-live", state)
	if err != nil || ctx.Err() != nil {
		t.Fatalf("chat failed: %v, context: %v, output: %s", err, ctx.Err(), out.String())
	}
	step := 0
	for _, line := range strings.Split(out.String(), "\n") {
		var event ChatEvent
		if json.Unmarshal([]byte(line), &event) != nil {
			continue
		}
		switch {
		case event.Event == "notice" && event.NoticeCategory == claudeAPIRetryNoticeCategory:
			step++
			want := fmt.Sprintf("Retrying the Claude API (attempt %d of 3, waiting 1s, HTTP 529)", step)
			if step > 2 || event.Text != want {
				t.Fatalf("retry notice = %q, want %q", event.Text, want)
			}
		case event.Event == "result":
			if step != 2 {
				t.Fatalf("successful result arrived after %d retry notices, want 2", step)
			}
			return
		}
	}
	t.Fatalf("missing successful result: %s", out.String())
}
