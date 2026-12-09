package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Fable B1 (2026-12-08): an agent in a Custom auto lane could arm YOLO for
// itself by running a nested `commandem chat` and writing a yolo op line on
// its stdin. A chat proxy marks every process its agent spawns with
// COMMANDEM_IN_CHAT_LANE; chat, ask and autopilot refuse under it. The app
// sets COMMANDEM_CHAT_ADDRESS on the proxy itself, so that variable cannot be
// the signal. Second layer: the gate classifies these verbs and the npx/bunx
// agent launchers as nested agents (floor), so an agent that unsets the
// marker still meets the wall.
func TestNestedChatAskAutopilotAreRefusedInsideALane(t *testing.T) {
	c := newCLI(t)
	c.gitRepo("nested-proj")
	inLane := []string{"COMMANDEM_IN_CHAT_LANE=1"}
	for _, args := range [][]string{
		{"chat", "nested-proj"},
		{"ask", "nested-proj", "hello"},
		{"autopilot", "nested-proj"},
	} {
		t.Run(args[0], func(t *testing.T) {
			_, stderr, code := c.runEnv(inLane, args...)
			if code == 0 || !strings.Contains(stderr, "inside a chat lane") {
				t.Fatalf("%v inside a lane: exit=%d stderr=%q, want a refusal naming the chat lane", args, code, stderr)
			}
			// Control: the app's own launch carries COMMANDEM_CHAT_ADDRESS
			// but not the marker, and must not hit this refusal.
			_, stderr, _ = c.runEnv([]string{"COMMANDEM_CHAT_ADDRESS=claude@11111111-1111-4111-8111-111111111111"}, args...)
			if strings.Contains(stderr, "inside a chat lane") {
				t.Fatalf("%v refused for the app's own launch: %q", args, stderr)
			}
		})
	}

	// Delivery: a real `commandem chat` marks the agent it spawns. A fake
	// claude records the marker it inherited.
	t.Run("the proxy marks its agent", func(t *testing.T) {
		// The fake runs under the macOS Claude chat Seatbelt, which grants the
		// chat's TMPDIR and the workspace but not the temp HOME itself. Its
		// receipt goes to a private TMPDIR the sandbox legitimately grants.
		tmp := filepath.Join(c.home, "chat-tmp")
		if err := os.Mkdir(tmp, 0o700); err != nil {
			t.Fatal(err)
		}
		seen := filepath.Join(tmp, "lane-marker-seen")
		bin := filepath.Join(c.home, "fake-claude-marker")
		script := "#!/bin/sh\nprintf 'marker=%s\\n' \"$COMMANDEM_IN_CHAT_LANE\" >> '" + seen + "'\n" +
			"printf '%s\\n' '{\"type\":\"result\",\"subtype\":\"success\",\"result\":\"ok\",\"session_id\":\"s\",\"total_cost_usd\":0}'\n"
		if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
			t.Fatal(err)
		}
		_, stderr, _ := c.runEnvStdin(`{"text":"hi"}`+"\n", []string{"COMMANDEM_CLAUDE_BIN=" + bin, "TMPDIR=" + tmp}, "chat", "nested-proj")
		got, err := os.ReadFile(seen)
		if err != nil {
			t.Fatalf("INVALID_INSTRUMENT: the fake agent never ran: %v (stderr %q)", err, stderr)
		}
		if !strings.Contains(string(got), "marker=1") {
			t.Fatalf("the chat's agent did not inherit %s: %q", "COMMANDEM_IN_CHAT_LANE", got)
		}
	})

	verdict := func(command string) string {
		t.Helper()
		out, stderr, code := c.run("policy", "test", command, "nested-proj", "--json")
		if code != 0 && code != 1 {
			t.Fatalf("policy test exit %d: %s", code, stderr)
		}
		var v struct {
			Verdict string `json:"verdict"`
		}
		if err := json.Unmarshal([]byte(out), &v); err != nil {
			t.Fatalf("bad --json %q: %v", out, err)
		}
		return v.Verdict
	}
	for _, cmd := range []string{
		"commandem chat nested-proj",
		"commandem ask nested-proj hi",
		"commandem autopilot nested-proj --execute",
		"npx @anthropic-ai/claude-code --dangerously-skip-permissions",
		"npx -y @anthropic-ai/claude-code -p hi",
		"bunx @openai/codex exec hi",
		"npx @google/gemini-cli -y",
	} {
		if v := verdict(cmd); v != "deny" {
			t.Errorf("gate: %q verdict %s, want deny (a nested agent)", cmd, v)
		}
	}
	// Controls: ordinary commandem verbs and npx tools stay allowed.
	for _, cmd := range []string{"commandem announce --history", "npx prettier --check .", "commandem chat switch-account claude@x work"} {
		if v := verdict(cmd); v == "deny" {
			t.Errorf("gate control: %q denied", cmd)
		}
	}
}
