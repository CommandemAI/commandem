//go:build darwin || linux

package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/privacygate"
)

// A finite test-binary peer. Its only filesystem changes are the private
// manifest treatment, owned trace and per-attempt counter. No vendor runs.
func TestPrivacyOverrideRuntimeRPCPeer(t *testing.T) {
	if os.Getenv("COMMANDEM_TEST_OVERRIDE_RPC") != "1" {
		return
	}
	dir := os.Getenv("COMMANDEM_TEST_OVERRIDE_RPC_DIR")
	scenario := os.Getenv("COMMANDEM_TEST_OVERRIDE_RPC_SCENARIO")
	data, _ := os.ReadFile(filepath.Join(dir, "attempt"))
	prior, _ := strconv.Atoi(string(data))
	attempt := prior + 1
	if os.WriteFile(filepath.Join(dir, "attempt"), []byte(strconv.Itoa(attempt)), 0600) != nil {
		os.Exit(3)
	}
	trace, err := os.OpenFile(filepath.Join(dir, "trace"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		os.Exit(4)
	}
	dec, enc := json.NewDecoder(os.Stdin), json.NewEncoder(os.Stdout)
	send := func(v any) {
		if enc.Encode(v) != nil {
			os.Exit(5)
		}
	}
	for {
		var req struct {
			ID     json.RawMessage
			Method string
			Params json.RawMessage
		}
		if dec.Decode(&req) != nil {
			trace.Close()
			os.Exit(0)
		}
		if json.NewEncoder(trace).Encode(map[string]any{"attempt": attempt, "method": req.Method, "params": req.Params}) != nil {
			os.Exit(6)
		}
		reply := func(v any) { send(map[string]any{"id": req.ID, "result": v}) }
		switch req.Method {
		case "initialize":
			reply(map[string]any{"protocolVersion": 1, "userAgent": "private-override-fixture"})
		case "initialized":
		case "thread/start", "thread/resume", "session/new", "session/load":
			if scenario == "late_policy" {
				body := []byte("name = \"privacy-chat-fixture\"\n[privacy]\nclassification = \"restricted\"\n")
				if os.WriteFile(os.Getenv("COMMANDEM_TEST_OVERRIDE_RPC_MANIFEST"), body, 0600) != nil {
					os.Exit(7)
				}
			}
			reply(map[string]any{"thread": map[string]string{"id": "override-thread"}, "sessionId": "override-session"})
		case "turn/start":
			if scenario == "rejected_retry" && attempt == 1 {
				send(map[string]any{"id": req.ID, "error": map[string]any{"code": -32000, "message": "server_overloaded: Selected model is at capacity."}})
				continue
			}
			reply(map[string]any{"turn": map[string]string{"id": "override-turn"}})
			turn := map[string]any{"id": "override-turn", "status": "completed"}
			if scenario == "admitted_retry" && attempt == 1 {
				turn["status"] = "failed"
				turn["error"] = map[string]string{"message": "server_overloaded: Selected model is at capacity."}
			}
			send(map[string]any{"method": "turn/completed", "params": map[string]any{"threadId": "override-thread", "turn": turn}})
		case "session/prompt":
			reply(map[string]string{"stopReason": "end_turn"})
		default:
			os.Exit(8)
		}
	}
}

func runtimeRPCFixture(t *testing.T, provider, scenario string) (ChatOpts, string) {
	t.Helper()
	opts, _ := runtimeOverrideFixture(t, "categories = [\"customer_data\"]\n", false)
	envName := "CODEX_HOME"
	if provider == "gemini" {
		envName = "GEMINI_CLI_HOME"
	}
	t.Setenv(envName, opts.AgentHome)
	a, err := privacygate.CaptureProjectOverride(privacygate.Request{Project: opts.Project, WorkingDir: opts.WorkingDir, Provider: provider, Account: opts.Account, PrivacyMode: "standard", OpaqueWorkspace: true, ProfileHome: opts.AgentHome, RuntimeHome: opts.AgentHome}, privacygate.OverrideCapture{ExplicitOwnerStart: true, Client: privacygate.OverrideClientV1})
	if err != nil || a == nil {
		t.Fatalf("INVALID %s capture: %v", provider, err)
	}
	opts.PrivacyAuthorization = a
	opts.PrivacyProfileHome = opts.AgentHome
	opts.Mode = "default"
	opts.InteractiveApproval = true
	opts, _ = preparePrivacyOverrideOutput(opts, io.Discard)
	opts.privacyOverrideStderr = io.Discard
	opts = privacyTurnOpts(opts, userTurn{PrivacyOrigin: "owner", PrivacyMessageID: "rpc-input"}, "turn")
	dir := t.TempDir()
	t.Setenv("COMMANDEM_TEST_OVERRIDE_RPC", "1")
	t.Setenv("COMMANDEM_TEST_OVERRIDE_RPC_DIR", dir)
	t.Setenv("COMMANDEM_TEST_OVERRIDE_RPC_SCENARIO", scenario)
	t.Setenv("COMMANDEM_TEST_OVERRIDE_RPC_MANIFEST", filepath.Join(opts.WorkingDir, "commandem.toml"))
	wrapper := filepath.Join(dir, "codex")
	body := "#!/bin/sh\nexec '" + strings.ReplaceAll(os.Args[0], "'", "'\\''") + "' -test.run=^TestPrivacyOverrideRuntimeRPCPeer$\n"
	if err := os.WriteFile(wrapper, []byte(body), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CODEX_BIN", wrapper)
	return opts, dir
}

func TestPrivacyOverrideRuntimeRPCRechecksAfterStartup(t *testing.T) {
	for _, provider := range []string{"codex", "gemini"} {
		for _, scenario := range []string{"healthy", "late_policy"} {
			t.Run(provider+"/"+scenario, func(t *testing.T) {
				opts, dir := runtimeRPCFixture(t, provider, scenario)
				ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
				defer cancel()
				var err error
				if provider == "codex" {
					_, err = runCodexApprovalTurn(ctx, opts, "", "synthetic prompt", func(ChatEvent) {})
				} else {
					cfg := acpConfig{provider: "gemini", display: "Gemini fixture", buildCommand: func(ctx context.Context, _ ChatOpts) (*exec.Cmd, func(), error) {
						return exec.CommandContext(ctx, os.Args[0], "-test.run=^TestPrivacyOverrideRuntimeRPCPeer$"), func() {}, nil
					}}
					_, err = runACPApprovalTurn(ctx, cfg, opts, "", "synthetic prompt", func(ChatEvent) {})
				}
				if ctx.Err() != nil {
					t.Fatal("INVALID RPC deadline")
				}
				trace, readErr := os.ReadFile(filepath.Join(dir, "trace"))
				if readErr != nil || !strings.Contains(string(trace), "initialize") {
					t.Fatal("INVALID startup delivery")
				}
				prompt := "turn/start"
				if provider == "gemini" {
					prompt = "session/prompt"
				}
				count := strings.Count(string(trace), fmt.Sprintf(`"method":%q`, prompt))
				if scenario == "healthy" {
					if err != nil || count != 1 {
						t.Errorf("healthy prompt not delivered: %v count%d", err, count)
					}
				} else if err == nil || count != 0 || !privacygate.IsRefusal(err) {
					t.Errorf("LATE_POLICY_NOT_REFUSED: %v prompt_count%d", err, count)
				}
			})
		}
	}
}

func TestPrivacyOverrideRuntimeRetryCannotBorrowOwnerForContinuation(t *testing.T) {
	for _, scenario := range []string{"rejected_retry", "admitted_retry"} {
		t.Run(scenario, func(t *testing.T) {
			opts, dir := runtimeRPCFixture(t, "codex", scenario)
			fastReconnectEnv(t, 1)
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			_, err := runAgentTurnWithRetry(ctx, codexAgent{}, opts, "", "exact owner input", func(ChatEvent) {})
			if ctx.Err() != nil {
				t.Fatal("INVALID retry deadline")
			}
			trace, readErr := os.ReadFile(filepath.Join(dir, "trace"))
			if readErr != nil {
				t.Fatal(readErr)
			}
			attempts, _ := os.ReadFile(filepath.Join(dir, "attempt"))
			starts := strings.Count(string(trace), `"method":"turn/start"`)
			if scenario == "rejected_retry" {
				if err != nil || string(attempts) != "2" || starts != 2 || strings.Count(string(trace), "exact owner input") != 2 {
					t.Errorf("rejected retry must retain exact owner attempt and fresh admission: %v attempts%s starts%d", err, attempts, starts)
				}
			} else if err == nil || !privacygate.IsRefusal(err) || string(attempts) != "1" || starts != 1 || strings.Contains(string(trace), turnRetryContinuationPrompt) {
				t.Errorf("automatic continuation borrowed owner: %v attempts%s starts%d", err, attempts, starts)
			}
			if scenario == "admitted_retry" {
				event := privacyChatEvent(ChatEvent{Event: "error"}, err, "turn")
				if privacyOriginalWasDenied(err) {
					t.Error("accepted original must not receive denied context metadata")
				}
				if event.Privacy == nil || event.Privacy.Phase != "continuation" || !strings.Contains(event.Message, "original request was already accepted") || strings.Contains(event.Message, "this request was not sent") {
					t.Errorf("CONTINUATION_PROVENANCE: event=%+v privacy=%+v", event, event.Privacy)
				}
			}
		})
	}
}

func TestPrivacyOverrideRuntimeOriginalDenialProvenance(t *testing.T) {
	original := &privacyPreflightFailure{cause: &privacygate.Refusal{}}
	if !privacyOriginalWasDenied(original) {
		t.Fatal("ordinary original refusal must retain denied metadata")
	}
	continuation := &privacyContinuationFailure{cause: original}
	if privacyOriginalWasDenied(continuation) || !privacygate.IsRefusal(continuation) {
		t.Fatal("continuation must retain typed refusal without denying original metadata")
	}
}
