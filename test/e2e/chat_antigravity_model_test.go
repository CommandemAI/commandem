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

// Beta bug (owner, 2026-12-06): a restarted tab resumed with no --account and
// agy ran under the default HOME ("conversation not found") although the
// conversation lived in a named profile. The resume must run in the profile
// that holds brain/<id>, and say so.
func TestChatAntigravityResumeFindsOwningAccount(t *testing.T) {
	c := newCLI(t)
	c.gitRepo("agy-owner")
	if _, stderr, code := c.run("account", "--agent", "antigravity", "add", "profile-a"); code != 0 {
		t.Fatalf("account add: %s", stderr)
	}
	const id = "5b83430b-0000-4000-8000-0000000000aa"
	profileA := supportPath(c.home, "agent-accounts", "antigravity", "profile-a")
	if err := os.MkdirAll(filepath.Join(profileA, ".gemini", "antigravity-cli", "brain", id), 0o700); err != nil {
		t.Fatal(err)
	}
	fake := filepath.Join(c.home, "agy-owner-fake")
	record := filepath.Join(c.home, "agy-owner-home")
	writeF(t, fake, `#!/bin/sh
printf '%s' "$HOME" > "$AGY_FIXTURE_HOME"
printf '%s\n' '{"event":"result","result":{"conversation_id":"`+id+`","status":"SUCCESS","response":"ok"}}'
`)
	if err := os.Chmod(fake, 0700); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), binPath, "chat", "agy-owner", "--agent", "antigravity", "--resume", id, "--no-seed")
	cmd.Env = append(baseEnv(c.home), "COMMANDEM_ANTIGRAVITY_BIN="+fake, "AGY_FIXTURE_HOME="+record)
	cmd.Stdin = strings.NewReader(`{"text":"continue"}` + "\n")
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if out, err := cmd.Output(); err != nil {
		t.Fatalf("chat: %v\n%s\n%s", err, out, stderr.String())
	}
	got, err := os.ReadFile(record)
	if err != nil {
		t.Fatalf("fake agy never ran: %v\n%s", err, stderr.String())
	}
	if string(got) != profileA {
		t.Fatalf("resume ran with HOME %q, want profile-a's %q\n%s", got, profileA, stderr.String())
	}
	if !strings.Contains(stderr.String(), "account profile-a, which holds it") {
		t.Fatalf("missing disclosure: %s", stderr.String())
	}
}
