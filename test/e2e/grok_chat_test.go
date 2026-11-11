package e2e

// EXPERIMENTAL Grok Build adapter (Mission m-0dbd288f). This is the
// blackbox counterpart to internal/agents/grokacp_test.go's package-level
// fixture: it drives the REAL BUILT commandem binary (chat.go's flag
// parsing, agentaccount resolution, agentcli/agentspec wiring -- none of
// which the package-level test exercises) through one full turn against a
// fake ACP peer, mirroring TestCodexSteeringRealCLI's self-reexec pattern.
// No real `grok` binary, network call, or credential is involved.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestGrokACPE2EFixture is the fake ACP peer, re-exec'd as a subprocess (see
// TestGrokChatRealCLIApprovalRoundTrip below). It never runs under `go test`
// directly.
func TestGrokACPE2EFixture(t *testing.T) {
	if os.Getenv("COMMANDEM_E2E_GROK_FIXTURE") != "1" {
		return
	}
	effectPath := os.Getenv("COMMANDEM_E2E_GROK_EFFECT_PATH")
	enc := json.NewEncoder(os.Stdout)
	dec := json.NewDecoder(os.Stdin)
	for {
		var msg struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Result json.RawMessage `json:"result"`
		}
		if dec.Decode(&msg) != nil {
			os.Exit(0)
		}
		switch msg.Method {
		case "initialize":
			_ = enc.Encode(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": map[string]any{
				"protocolVersion": 1,
				"authMethods":     []any{map[string]string{"id": "grok.com"}},
				"agentCapabilities": map[string]any{
					"promptCapabilities": map[string]bool{"image": false},
				},
			}})
		case "session/new":
			_ = enc.Encode(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": map[string]string{"sessionId": "grok-e2e-session"}})
		case "session/prompt":
			// Request permission for one synthetic edit, then finish the turn
			// once the client replies (any reply -- both branches below are
			// driven by the test, which sends exactly one, matching the
			// scenario it is running).
			toolCall := map[string]any{
				"toolCallId": "e2e-tool-1", "title": "write effect.txt", "kind": "edit",
				"locations": []any{map[string]string{"path": effectPath}},
			}
			if os.Getenv("COMMANDEM_E2E_GROK_REAL_SHAPE") == "1" {
				// Real Grok Build 1.0.77: an earlier tool_call carries rawInput;
				// the permission request has kind+title only (no locations or
				// diff content), the path living in the backticked title.
				_ = enc.Encode(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{
					"sessionId": "grok-e2e-session",
					"update": map[string]any{"sessionUpdate": "tool_call", "toolCallId": "e2e-tool-1", "title": "write",
						"rawInput": map[string]any{"file_path": effectPath, "content": "x"}},
				}})
				toolCall = map[string]any{"toolCallId": "e2e-tool-1", "kind": "edit", "title": "Write `" + effectPath + "`"}
			}
			_ = enc.Encode(map[string]any{"jsonrpc": "2.0", "id": "e2e-permission-1", "method": "session/request_permission", "params": map[string]any{
				"sessionId": "grok-e2e-session",
				"toolCall":  toolCall,
				"options": []any{
					map[string]string{"optionId": "allow", "kind": "allow_once"},
					map[string]string{"optionId": "deny", "kind": "reject_once"},
				},
			}})
			promptID := append(json.RawMessage(nil), msg.ID...)
			var reply struct {
				ID     json.RawMessage `json:"id"`
				Result struct {
					Outcome struct {
						Outcome  string `json:"outcome"`
						OptionID string `json:"optionId"`
					} `json:"outcome"`
				} `json:"result"`
			}
			if dec.Decode(&reply) != nil {
				os.Exit(0)
			}
			if reply.Result.Outcome.OptionID == "allow" {
				_ = os.WriteFile(effectPath, []byte("grok-e2e\n"), 0600)
			}
			_ = enc.Encode(map[string]any{"jsonrpc": "2.0", "id": promptID, "result": map[string]string{"stopReason": "end_turn"}})
		default:
			os.Exit(9)
		}
	}
}

// TestGrokChatRealCLIApprovalRoundTrip drives `commandem chat <project>
// --agent grok --approve` end to end: hello advertises "approvals", a real
// permission card is emitted, allowing it causes the fake peer's effect
// file to actually be written, and the turn completes with one result
// event -- the live-wire proof the internal/agents unit test cannot give
// (it never goes through chat.go's flag parsing or agentaccount wiring).
func TestGrokChatRealCLIApprovalRoundTrip(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("grok-e2e-project")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	wrapper := filepath.Join(c.home, "grok-e2e-fixture")
	// Inside the project: Commandem refuses Grok writes outside the project root.
	effectPath := filepath.Join(c.home, "Code", "grok-e2e-project", "effect.txt")
	body := "#!/bin/sh\nCOMMANDEM_E2E_GROK_FIXTURE=1 COMMANDEM_E2E_GROK_EFFECT_PATH=" +
		shellQuoteE2E(effectPath) + " exec " + shellQuoteE2E(exe) + " -test.run=^TestGrokACPE2EFixture$\n"
	writeF(t, wrapper, body)
	if err := os.Chmod(wrapper, 0700); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	// --mode default and --autonomy standard are both explicit on purpose:
	// cmdChat's own unrelated fallbacks (no --mode -> "bypassPermissions";
	// no --autonomy -> (owner request), owner decision 2026-08-22) are each a
	// permission override grokACPAdmission correctly refuses outright as
	// unqualified -- the same explicit "--mode default" every other agent's
	// own e2e/unit fixture already passes, extended to autonomy since
	// Grok's admission checks both.
	cmd := exec.CommandContext(ctx, binPath, "chat", "grok-e2e-project", "--agent", "grok",
		"--mode", "default", "--autonomy", "standard", "--approve")
	cmd.Env = append(baseEnv(c.home),
		"COMMANDEM_GROK_BIN="+wrapper,
		"GROK_HOME="+filepath.Join(c.home, "grok-state"), // no ambient default; see agentaccount.grokDefaultHome
	)
	input, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	output, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cancel(); input.Close() })

	var sawApprovalsCapability, sawExperimentalNotice bool
	var confirmID string
	results := 0
	scanner := bufio.NewScanner(output)
	for scanner.Scan() {
		var e struct {
			Event        string
			Text         string
			Message      string
			ConfirmID    string `json:"confirm_id"`
			Capabilities []string
		}
		if err := json.Unmarshal(scanner.Bytes(), &e); err != nil {
			t.Fatal(err)
		}
		switch e.Event {
		case "hello":
			sawApprovalsCapability = strings.Contains(strings.Join(e.Capabilities, ","), "approvals")
		case "notice":
			if strings.Contains(e.Text, "EXPERIMENTAL") {
				sawExperimentalNotice = true
			}
		case "ready":
			_, _ = input.Write([]byte("{\"text\":\"synthetic grok e2e turn\"}\n"))
		case "confirm":
			confirmID = e.ConfirmID
			_, _ = input.Write([]byte(`{"confirm_id":"` + confirmID + `","decision":"allow"}` + "\n"))
		case "result":
			results++
			input.Close()
		case "error":
			// Fail fast rather than hang to the context timeout: the CLI
			// stays alive reading stdin after a turn error (an ordinary
			// chat session can always send another message), so nothing
			// else is coming on this stream.
			input.Close()
			t.Fatalf("turn reported an error event: %s", e.Message)
		}
	}
	if err := cmd.Wait(); err != nil {
		t.Fatalf("actual CLI exit: %v stderr=%s", err, stderr.String())
	}
	if !sawApprovalsCapability {
		t.Error("hello did not advertise the approvals capability for grok")
	}
	if !sawExperimentalNotice {
		t.Error("the EXPERIMENTAL Grok Build notice was not emitted")
	}
	if confirmID == "" {
		t.Fatal("no confirm card was shown for the synthetic permission request")
	}
	if results != 1 {
		t.Fatalf("want exactly one result event, got %d", results)
	}
	if data, statErr := os.ReadFile(effectPath); statErr != nil || string(data) != "grok-e2e\n" {
		t.Fatalf("allowed permission did not reach the real effect: err=%v data=%q", statErr, data)
	}
}

// TestGrokChatRealCLIUnavailableBinary is the unavailable-binary case: no
// COMMANDEM_GROK_BIN override and a PATH/HOME that resolve no `grok`
// anywhere grokbin.Path() looks. The CLI must fail cleanly with a named,
// actionable error -- not hang, not crash, and not silently fall back to
// another agent.
func TestGrokChatRealCLIUnavailableBinary(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("grok-e2e-missing")
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binPath, "chat", "grok-e2e-missing", "--agent", "grok",
		"--mode", "default", "--autonomy", "standard", "--approve")
	// An EMPTY PATH dir and a fresh HOME (no real ~/.local/bin/grok to
	// fall back to) make grokbin.Path() resolve to "" deterministically,
	// the same real-machine-fallback hazard agentcli_test.go's
	// TestGrokRegistrationIsExperimentalAndDelegatesPath guards against.
	cmd.Env = []string{
		"HOME=" + c.home,
		"PATH=" + c.home, // holds no file named "grok"
		"GROK_HOME=" + filepath.Join(c.home, "grok-state"),
		// Exclude /opt/homebrew/bin and /usr/local/bin, where a real grok
		// may be installed (grokbin.fallbackDirs).
		"COMMANDEM_GROK_FALLBACK_DIRS=",
	}
	input, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	output, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cancel(); input.Close() })

	sawError := false
	scanner := bufio.NewScanner(output)
	for scanner.Scan() {
		var e struct{ Event, Message string }
		if err := json.Unmarshal(scanner.Bytes(), &e); err != nil {
			t.Fatal(err)
		}
		if e.Event == "ready" {
			_, _ = input.Write([]byte("{\"text\":\"synthetic\"}\n"))
		}
		if e.Event == "error" {
			sawError = true
			if !strings.Contains(e.Message, "not found") && !strings.Contains(e.Message, "COMMANDEM_GROK_BIN") {
				t.Errorf("error event did not name the fix: %q", e.Message)
			}
			input.Close()
		}
	}
	_ = cmd.Wait() // a clean refusal; exit code is not asserted either way here
	if !sawError {
		t.Fatalf("expected a clean error event for an unavailable grok binary, got none; stderr=%s", stderr.String())
	}
}

func shellQuoteE2E(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'" }
