package e2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestChatAntigravitySelectsModelOnEachTurn(t *testing.T) {
	c := newCLI(t)
	c.gitRepo("agy-model")
	fake := filepath.Join(c.home, "agy-model-fake")
	record := filepath.Join(c.home, "agy-argv")
	writeF(t, fake, `#!/bin/sh
printf '%s\n' '---' "$@" >> "$AGY_FIXTURE_ARGV"
printf '%s\n' '{"event":"init","conversation_id":"agy-model-fixture"}'
printf '%s\n' '{"event":"result","result":{"conversation_id":"agy-model-fixture","status":"SUCCESS","response":"ok"}}'
`)
	if err := os.Chmod(fake, 0700); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), binPath, "chat", "agy-model", "--agent", "antigravity", "--no-seed")
	cmd.Env = append(baseEnv(c.home), "COMMANDEM_ANTIGRAVITY_BIN="+fake, "AGY_FIXTURE_ARGV="+record)
	cmd.Stdin = strings.NewReader(`{"text":"first","antigravity_model":{"selector":"claude-opus-5-5-high"}}` + "\n" +
		`{"text":"second","antigravity_model":{"selector":"claude-opus-5-5-medium","requested_effort":"high","applied_effort":"medium"}}` + "\n")
	stdout, err := cmd.Output()
	if err != nil {
		t.Fatalf("chat: %v\n%s", err, stdout)
	}
	witness, err := os.ReadFile(record)
	if err != nil {
		t.Fatal(err)
	}
	calls := strings.Split(strings.TrimPrefix(string(witness), "---\n"), "---\n")
	if len(calls) != 2 || !strings.Contains(calls[0], "--model\nclaude-opus-5-5-high\n") ||
		!strings.Contains(calls[1], "--model\nclaude-opus-5-5-medium\n") ||
		!strings.Contains(calls[1], "--conversation\nagy-model-fixture\n") || strings.Contains(calls[1], "--effort\n") {
		t.Fatalf("model selection or exact resume missing from agy argv: %s", witness)
	}
	var applied []string
	var fallbackDisclosed bool
	for _, line := range strings.Split(string(stdout), "\n") {
		var event struct {
			Event string `json:"event"`
			Model string `json:"model"`
			Text  string `json:"text"`
		}
		if json.Unmarshal([]byte(line), &event) == nil && event.Event == "notice" && event.Model != "" {
			applied = append(applied, event.Model)
			fallbackDisclosed = fallbackDisclosed || strings.Contains(event.Text, "high not offered") && strings.Contains(event.Text, "using medium")
		}
	}
	if strings.Join(applied, ",") != "claude-opus-5-5-high,claude-opus-5-5-medium" || !fallbackDisclosed {
		t.Fatalf("missing exact model / fallback disclosure: %s", stdout)
	}
}
