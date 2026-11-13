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

type privacyChatRun struct {
	Events    []map[string]any
	Delivered string // what the fake claude received on stdin
	Stderr    string
}

// runPrivacyChat drives the real `commandem chat` with a fake claude that logs
// every stdin line it receives. It writes one turn line, waits for a terminal
// event (result, or an error/privacy refusal), then closes stdin.
func runPrivacyChat(t *testing.T, extraEnv []string, turn string) privacyChatRun {
	t.Helper()
	return runPrivacyChatWithPrefs(t, extraEnv, turn)
}

// runPrivacyChatWithPrefs first sets owner preferences (key, value pairs)
// through the real `prefs` verb, as the owner would.
func runPrivacyChatWithPrefs(t *testing.T, extraEnv []string, turn string, prefs ...string) privacyChatRun {
	t.Helper()
	c := newCLI(t)
	c.gitRepo("privacy-demo")
	for i := 0; i+1 < len(prefs); i += 2 {
		if _, errb, code := c.run("prefs", prefs[i], prefs[i+1]); code != 0 {
			t.Fatalf("prefs %s %s: %s", prefs[i], prefs[i+1], errb)
		}
	}
	log := filepath.Join(c.home, "fake-claude.log")
	bin := filepath.Join(c.home, "fake-claude-chat")
	script := "#!/bin/sh\nwhile IFS= read -r line; do\n  printf '%s\\n' \"$line\" >> \"" + log + "\"\n" +
		"  printf '%s\\n' '{\"type\":\"system\",\"subtype\":\"init\",\"session_id\":\"sess-priv\"}'\n" +
		"  printf '%s\\n' '{\"type\":\"assistant\",\"message\":{\"role\":\"assistant\",\"content\":[{\"type\":\"text\",\"text\":\"ok\"}]},\"session_id\":\"sess-priv\"}'\n" +
		"  printf '%s\\n' '{\"type\":\"result\",\"subtype\":\"success\",\"result\":\"ok\",\"session_id\":\"sess-priv\",\"total_cost_usd\":0}'\n" +
		"done\n"
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binPath, "chat", "privacy-demo", "--mode", "default")
	cmd.Env = append([]string{"HOME=" + c.home, "PATH=" + os.Getenv("PATH"), "COMMANDEM_CLAUDE_BIN=" + bin,
		"COMMANDEM_AGENT_MEM_MB=0", "COMMANDEM_NO_DOTENV=1", "COMMANDEM_CHAT_RECONNECT_PROBE=0"}, extraEnv...)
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
	var run privacyChatRun
	scanner := bufio.NewScanner(output)
	scanner.Buffer(make([]byte, 1<<20), 1<<20)
	sent := false
	for scanner.Scan() {
		var e map[string]any
		if json.Unmarshal(scanner.Bytes(), &e) != nil {
			continue
		}
		run.Events = append(run.Events, e)
		switch e["event"] {
		case "ready":
			if !sent {
				sent = true
				_, _ = io.WriteString(input, turn+"\n")
			}
		case "result", "error":
			_ = input.Close()
		}
	}
	_ = cmd.Wait()
	run.Stderr = stderr.String()
	if b, err := os.ReadFile(log); err == nil {
		run.Delivered = string(b)
	}
	return run
}

func (r privacyChatRun) find(event string) map[string]any {
	for _, e := range r.Events {
		if e["event"] == event && (event != "notice" || e["privacy_label"] != nil) {
			return e
		}
	}
	return nil
}

const e2eOwnerTurn = `{"text":"please email jane.doe@gmail.com about the invoice","authorship":"owner_composed","privacy_message_id":"m-1"}`

// The owner's own message with an email is delivered and labelled; the same
// message from an unattended context is refused and never reaches the provider.
func TestChatOwnerMessageWithEmailIsLabelledNotBlocked(t *testing.T) {
	t.Parallel()
	run := runPrivacyChat(t, nil, e2eOwnerTurn)
	if !strings.Contains(run.Delivered, "jane.doe@gmail.com") {
		t.Fatalf("owner message was not delivered to the provider: events=%v stderr=%s", run.Events, run.Stderr)
	}
	label := run.find("notice")
	if label == nil {
		t.Fatalf("no label notice emitted: %v", run.Events)
	}
	pl := label["privacy_label"].(map[string]any)
	cats, _ := pl["categories"].([]any)
	if len(cats) != 1 || cats[0] != "email_address" || pl["rule_id"] != "owner_label" || pl["authorship"] != "owner_composed" || pl["rule_source"] != "default" {
		t.Fatalf("label payload = %v", pl)
	}
	b, _ := json.Marshal(label)
	if strings.Contains(string(b), "jane") || strings.Contains(string(b), "gmail") {
		t.Fatalf("label leaked content: %s", b)
	}
	if label["user_message_id"] != "m-1" {
		t.Fatalf("label is not tied to the turn: %v", label)
	}
}

// Owner decision 2026-11-13 (log only): the same message from an agent run or
// plugin is delivered and logged as an agent's, never as the owner's. With the
// opt-in stricter rule for non-owner text it is refused and never reaches the
// provider.
func TestChatMessageFromAgentProcessIsLoggedAsAgentAndRefusedUnderAsk(t *testing.T) {
	t.Parallel()
	refusal := func(run privacyChatRun) map[string]any {
		for _, e := range run.Events {
			if p, ok := e["privacy"].(map[string]any); ok {
				return p
			}
		}
		return nil
	}
	for _, env := range []string{"COMMANDEM_AGENT_RUN=1", "COMMANDEM_PLUGIN=1"} {
		run := runPrivacyChat(t, []string{env}, e2eOwnerTurn)
		if env == "COMMANDEM_PLUGIN=1" && strings.Contains(run.Stderr, "a plugin may inspect it but cannot perform that effect") {
			continue // the chat verb itself refuses to start inside a plugin: stricter than the gate
		}
		label := run.find("notice")
		if !strings.Contains(run.Delivered, "jane.doe@gmail.com") || label == nil {
			t.Fatalf("%s: default is log only: delivered=%q events=%v stderr=%s", env, run.Delivered, run.Events, run.Stderr)
		}
		pl, _ := label["privacy_label"].(map[string]any)
		if pl["rule_id"] != "log_only_default" || pl["authorship"] != "agent" {
			t.Fatalf("%s: an agent process took the owner rule: %v", env, pl)
		}

		strict := runPrivacyChatWithPrefs(t, []string{env}, e2eOwnerTurn, "privacy_other_messages", "ask")
		if strings.Contains(strict.Delivered, "jane.doe@gmail.com") || strict.find("notice") != nil {
			t.Fatalf("%s under ask: the message reached the provider or was labelled", env)
		}
		issue := refusal(strict)
		if issue == nil {
			t.Fatalf("%s under ask: expected a privacy refusal event: %v stderr=%s", env, strict.Events, strict.Stderr)
		}
		if issue["ackable"] == true {
			t.Fatalf("%s under ask: an agent process must not be offered an acknowledgement: %v", env, issue)
		}
	}
}

// A claim that is not an owner value is logged under the non-owner rule, never
// the owner rule; and refused under the opt-in stricter rule for such text
// while the owner's own message still goes through.
func TestChatNonOwnerAuthorshipNeverTakesTheOwnerRule(t *testing.T) {
	t.Parallel()
	for _, claim := range []string{"relayed", "automatic", "", "something-else"} {
		turn := `{"text":"please email jane.doe@gmail.com","authorship":"` + claim + `","privacy_message_id":"m-2"}`
		run := runPrivacyChat(t, nil, turn)
		label := run.find("notice")
		if !strings.Contains(run.Delivered, "jane.doe@gmail.com") || label == nil {
			t.Fatalf("authorship %q: default is log only: delivered=%q events=%v", claim, run.Delivered, run.Events)
		}
		pl, _ := label["privacy_label"].(map[string]any)
		if pl["rule_id"] != "log_only_default" || pl["authorship"] == "owner_composed" || pl["authorship"] == "owner_relayed" {
			t.Fatalf("authorship %q took the owner rule: %v", claim, pl)
		}
		strict := runPrivacyChatWithPrefs(t, nil, turn, "privacy_other_messages", "block")
		if strings.Contains(strict.Delivered, "jane.doe@gmail.com") || strict.find("notice") != nil {
			t.Fatalf("authorship %q slipped past a block on non-owner text: delivered=%q", claim, strict.Delivered)
		}
	}
	owner := runPrivacyChatWithPrefs(t, nil, e2eOwnerTurn, "privacy_other_messages", "block")
	if !strings.Contains(owner.Delivered, "jane.doe@gmail.com") {
		t.Fatalf("the owner's own message must not be governed by the non-owner rule: %v", owner.Events)
	}
}
