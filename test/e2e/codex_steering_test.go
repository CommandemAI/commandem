package e2e

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCodexSteeringCLIProviderFixture(t *testing.T) {
	t.Parallel()
	if os.Getenv("COMMANDEM_E2E_STEERING_PROVIDER") != "1" {
		return
	}
	enc, dec := json.NewEncoder(os.Stdout), json.NewDecoder(os.Stdin)
	for {
		var request struct {
			ID     json.RawMessage
			Method string
			Params json.RawMessage
		}
		if dec.Decode(&request) != nil {
			os.Exit(0)
		}
		response := func(result any) { _ = enc.Encode(map[string]any{"id": request.ID, "result": result}) }
		note := func(method string, params any) { _ = enc.Encode(map[string]any{"method": method, "params": params}) }
		switch request.Method {
		case "initialize":
			response(map[string]string{"userAgent": "e2e-fixture"})
		case "initialized":
		case "thread/start":
			response(map[string]any{"thread": map[string]string{"id": "cli-thread"}})
		case "turn/start":
			response(map[string]any{"turn": map[string]string{"id": "cli-turn"}})
			note("item/agentMessage/delta", map[string]string{"threadId": "cli-thread", "turnId": "cli-turn", "itemId": "answer", "delta": "READY"})
		case "turn/steer":
			var p struct {
				ThreadID  string `json:"threadId"`
				TurnID    string `json:"expectedTurnId"`
				MessageID string `json:"clientUserMessageId"`
				Input     []struct{ Text string }
			}
			if json.Unmarshal(request.Params, &p) != nil || p.ThreadID != "cli-thread" || p.TurnID != "cli-turn" || p.MessageID != "cli-correction" || len(p.Input) != 1 || p.Input[0].Text != "OVERRIDE" {
				os.Exit(7)
			}
			response(map[string]string{"turnId": "cli-turn"})
			note("item/completed", map[string]any{"threadId": "cli-thread", "turnId": "cli-turn", "item": map[string]string{"type": "agentMessage", "id": "answer", "text": "OVERRIDE"}})
			note("turn/completed", map[string]any{"threadId": "cli-thread", "turn": map[string]string{"id": "cli-turn", "status": "completed"}})
		default:
			os.Exit(8)
		}
	}
}

func TestCodexSteeringRealCLI(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("steering-demo")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	provider := filepath.Join(c.home, "codex-steering-fixture")
	writeF(t, provider, "#!/bin/sh\nCOMMANDEM_E2E_STEERING_PROVIDER=1 exec '"+strings.ReplaceAll(exe, "'", "'\\''")+"' -test.run=^TestCodexSteeringCLIProviderFixture$\n")
	if err := os.Chmod(provider, 0700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binPath, "chat", "steering-demo", "--agent", "codex", "--mode", "default", "--approve")
	cmd.Env = []string{"HOME=" + c.home, "PATH=" + os.Getenv("PATH"), "COMMANDEM_CODEX_BIN=" + provider}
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
	accepted, overrides, results := 0, 0, 0
	capability := false
	scanner := bufio.NewScanner(output)
	for scanner.Scan() {
		var e struct {
			Event, Text  string
			Capabilities []string
			MessageID    string `json:"user_message_id"`
			TurnID       string `json:"turn_id"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &e); err != nil {
			t.Fatal(err)
		}
		switch e.Event {
		case "hello":
			capability = strings.Contains(strings.Join(e.Capabilities, ","), "steer")
		case "ready":
			_, _ = io.WriteString(input, "{\"text\":\"BASELINE\"}\n")
		case "delta":
			if e.Text == "READY" {
				_, _ = io.WriteString(input, "{\"type\":\"steer\",\"id\":\"cli-correction\",\"text\":\"OVERRIDE\"}\n")
			}
		case "accepted_mid_turn":
			accepted++
			if e.MessageID != "cli-correction" || e.TurnID != "cli-turn" {
				t.Errorf("wrong acknowledgement: %+v", e)
			}
		case "message":
			if e.Text == "OVERRIDE" {
				overrides++
			}
		case "result":
			results++
			input.Close()
		}
	}
	if err := cmd.Wait(); err != nil {
		t.Fatalf("actual CLI exit: %v stderr=%s", err, stderr.String())
	}
	if !capability || accepted != 1 || overrides != 1 || results != 1 {
		t.Fatalf("CLI steering not delivered: capability=%v accepted=%d overrides=%d results=%d", capability, accepted, overrides, results)
	}
}
