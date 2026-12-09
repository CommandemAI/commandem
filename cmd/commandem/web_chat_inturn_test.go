package main

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/testleak"
)

func TestWebChatInTurnApprovalWithFakeClaude(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the Commandem chat permission socket runs on the Mac or Linux server")
	}
	fake := filepath.Join(t.TempDir(), "fakeclaude")
	buildCtx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	build := exec.CommandContext(buildCtx, "go", "build", "-o", fake, "../../internal/harnesstest/fakeclaude")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build fake Claude: %v\n%s", err, output)
	}
	for _, tc := range []struct {
		name, decision string
	}{
		{name: "allow-once", decision: "allow"},
		{name: "deny", decision: "deny"},
		{name: "hello-does-not-reach-approval"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			// Fake-Claude children may still be writing (handoff notes) when
			// the body returns; wait before TempDir removal (LIFO cleanup).
			testleak.WaitForGroupExit(t, fake)
			project := filepath.Join(t.TempDir(), "fixture-project")
			if err := os.Mkdir(project, 0o700); err != nil {
				t.Fatal(err)
			}
			if _, err := registry.Register(registry.ProjectConfig{Name: "fixture-project", WorkingDir: project}); err != nil {
				t.Fatal(err)
			}
			t.Setenv("COMMANDEM_CLAUDE_BIN", fake)
			t.Setenv("COMMANDEM_POWER_MODE", "0")
			t.Setenv("COMMANDEM_CHAT_ALLOW_OVERRIDE", "0")
			mode := "approve"
			if tc.decision == "" {
				mode = "hello"
			}
			t.Setenv("COMMANDEM_FAKE_CLAUDE_MODE", mode)
			server := httptest.NewServer(newTestWebServer(t))
			t.Cleanup(server.Close)
			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
			defer cancel()
			key := "fixture-turn-" + tc.name
			resp := postInTurnJSON(t, ctx, server.Client(), server.URL+"/api/chat", map[string]any{
				"project": "fixture-project", "message": "Run the sample turn.",
				"mode": "default", "approve": true, "idempotency_key": key,
			})
			defer resp.Body.Close()

			input := bufio.NewScanner(resp.Body)
			var confirmID string
			var toolID string
			var resolved, toolResult, terminal bool
			for input.Scan() {
				var e agents.ChatEvent
				if err := json.Unmarshal(input.Bytes(), &e); err != nil {
					t.Fatal(err)
				}
				switch e.Event {
				case "error":
					t.Fatalf("chat stream error: %s", e.Message)
				case "confirm":
					if tc.decision == "" || confirmID != "" || e.ConfirmID == "" || e.Tool != "Bash" {
						t.Fatalf("unexpected confirmation: %+v", e)
					}
					confirmID = e.ConfirmID
					reply := postInTurnJSON(t, ctx, server.Client(), server.URL+"/api/chat/decision", map[string]any{
						"key": key, "confirm_id": confirmID, "decision": tc.decision,
					})
					var status struct {
						OK bool `json:"ok"`
					}
					err := json.NewDecoder(reply.Body).Decode(&status)
					reply.Body.Close()
					if err != nil || !status.OK {
						t.Fatalf("decision was not acknowledged: %+v, %v", status, err)
					}
				case "confirm_resolved":
					if e.ConfirmID != confirmID || confirmID == "" {
						t.Fatalf("resolved the wrong confirmation: %+v", e)
					}
					resolved = true
				case "tool":
					if e.Tool == "Bash" {
						toolID = e.ToolID
					}
				case "tool_result":
					want := "fixture hook decision: " + tc.decision
					if !resolved || e.ToolID != toolID || toolID == "" || e.Text != want ||
						e.ToolError != (tc.decision == "deny") {
						t.Fatalf("tool result did not reflect %s: %+v", tc.decision, e)
					}
					toolResult = true
				case "result":
					terminal = true
				}
			}
			if err := input.Err(); err != nil {
				t.Fatalf("read chat stream: %v", err)
			}
			if !terminal {
				t.Fatal("turn did not report a terminal result")
			}
			if tc.decision != "" {
				if confirmID == "" {
					t.Fatal("approval step was not reached before the turn completed")
				}
				if !resolved || !toolResult {
					t.Fatalf("approval round trip ended without resolution or tool result (resolved=%t, tool result=%t)", resolved, toolResult)
				}
			} else if toolID != "" || toolResult || resolved {
				t.Fatal("hello fixture exercised the approval path")
			}
		})
	}
}

func postInTurnJSON(t *testing.T, ctx context.Context, client *http.Client, url string, payload map[string]any) *http.Response {
	t.Helper()
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, strings.NewReader(string(body)))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer test-web-token")
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		resp.Body.Close()
		t.Fatalf("POST %s: %d: %s", req.URL.Path, resp.StatusCode, body)
	}
	return resp
}
