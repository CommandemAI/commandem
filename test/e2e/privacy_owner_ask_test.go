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

func TestPrefsPrivacyOwnerMessagesAndEffectiveRule(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("priv-eff")
	effective := func() (string, string) {
		out, errb, code := c.run("privacy", "show", "priv-eff", "--json")
		if code != 0 {
			t.Fatalf("privacy show: %d %s", code, errb)
		}
		var r struct {
			Effective struct {
				OwnerMessages struct{ Rule, Source string } `json:"owner_messages"`
				Credentials   struct{ Rule string }         `json:"credentials"`
				Unattended    struct{ Rule string }         `json:"unattended_runs"`
			} `json:"effective"`
		}
		if err := json.Unmarshal([]byte(out), &r); err != nil {
			t.Fatal(err, out)
		}
		if r.Effective.Credentials.Rule != "refuse" {
			t.Fatalf("credentials must always refuse: %+v", r.Effective)
		}
		return r.Effective.OwnerMessages.Rule, r.Effective.OwnerMessages.Source
	}
	if rule, src := effective(); rule != "label" || src != "default" {
		t.Fatalf("default = %s/%s", rule, src)
	}
	if _, errb, code := c.run("prefs", "privacy_owner_messages", "block"); code != 0 {
		t.Fatalf("set: %s", errb)
	}
	if rule, src := effective(); rule != "block" || src != "global_setting" {
		t.Fatalf("global = %s/%s", rule, src)
	}
	if _, errb, code := c.run("prefs", "privacy_owner_messages", "ask", "priv-eff"); code != 0 {
		t.Fatalf("project set: %s", errb)
	}
	if rule, src := effective(); rule != "ask" || src != "project_setting" {
		t.Fatalf("project = %s/%s", rule, src)
	}
	if _, _, code := c.run("prefs", "privacy_owner_messages", "nope"); code == 0 {
		t.Fatal("an invalid value must be refused")
	}
	// an agent run may not change it
	if _, errb, code := c.runEnv([]string{"COMMANDEM_AGENT_RUN=1"}, "prefs", "privacy_owner_messages", "label"); code == 0 || !strings.Contains(errb, "refused") {
		t.Fatalf("agent run must be refused: %d %s", code, errb)
	}
	if _, errb, code := c.run("prefs", "privacy_owner_messages", "--clear", "priv-eff"); code != 0 {
		t.Fatalf("project clear: %s", errb)
	}
	if rule, src := effective(); rule != "block" || src != "global_setting" {
		t.Fatalf("after clear = %s/%s", rule, src)
	}
	// Text the owner did not write, and unattended runs: log only by default,
	// stricter by opt-in, stated per authorship.
	other := func() (nonOwner, unattended, relayed, relayedSource, composed string) {
		out, errb, code := c.run("privacy", "show", "priv-eff", "--json")
		if code != 0 {
			t.Fatalf("privacy show: %d %s", code, errb)
		}
		var r struct {
			Effective struct {
				NonOwner   struct{ Rule string }                    `json:"non_owner_content"`
				Unattended struct{ Rule string }                    `json:"unattended_runs"`
				Authorship map[string]struct{ Rule, Source string } `json:"authorship"`
				Refused    []string                                 `json:"always_refused"`
			} `json:"effective"`
		}
		if err := json.Unmarshal([]byte(out), &r); err != nil {
			t.Fatal(err, out)
		}
		if len(r.Effective.Authorship) != 6 || len(r.Effective.Refused) == 0 {
			t.Fatalf("effective must state every authorship and what is always refused: %s", out)
		}
		a := r.Effective.Authorship
		return r.Effective.NonOwner.Rule, r.Effective.Unattended.Rule, a["relayed"].Rule, a["relayed"].Source, a["owner_composed"].Rule
	}
	if n, u, rel, src, own := other(); n != "label" || u != "label" || rel != "label" || src != "default" || own != "block" {
		t.Fatalf("default other rule = %s %s %s %s %s", n, u, rel, src, own)
	}
	if _, errb, code := c.run("prefs", "privacy_other_messages", "ask"); code != 0 {
		t.Fatalf("set other: %s", errb)
	}
	if n, u, rel, src, _ := other(); n != "ask" || u != "refuse" || rel != "ask" || src != "global_setting" {
		t.Fatalf("ask other rule = %s %s %s %s", n, u, rel, src)
	}
	if _, errb, code := c.run("prefs", "privacy_other_messages", "block", "priv-eff"); code != 0 {
		t.Fatalf("project set other: %s", errb)
	}
	if n, u, _, src, _ := other(); n != "block" || u != "block" || src != "project_setting" {
		t.Fatalf("project other rule = %s %s %s", n, u, src)
	}
	if _, errb, code := c.runEnv([]string{"COMMANDEM_PLUGIN=1"}, "prefs", "privacy_other_messages", "label"); code == 0 || !strings.Contains(errb, "refused") {
		t.Fatalf("a plugin must be refused: %d %s", code, errb)
	}
	out, _, _ := c.run("prefs", "--json")
	if !strings.Contains(out, `"privacy_other_messages"`) || !strings.Contains(out, `"privacy_other_messages_projects"`) {
		t.Fatalf("prefs --json must show the setting: %s", out)
	}
}

// With the rule set to ask, the refusal is answerable over the chat protocol:
// the occurrence is acknowledged with a privacy_ack line and the resend goes out.
func TestChatAskRuleIsAnswerableOverTheProtocol(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("privacy-demo")
	if _, errb, code := c.run("prefs", "privacy_owner_messages", "ask"); code != 0 {
		t.Fatalf("set: %s", errb)
	}
	// The chat runs under Seatbelt: the fake's receipt goes to a private
	// TMPDIR the floor grants, not the temp HOME root.
	tmp := filepath.Join(c.home, "chat-tmp")
	if err := os.Mkdir(tmp, 0o700); err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(tmp, "fake-claude.log")
	bin := filepath.Join(c.home, "fake-claude-chat")
	script := "#!/bin/sh\nwhile IFS= read -r line; do\n  printf '%s\\n' \"$line\" >> \"" + log + "\"\n" +
		"  printf '%s\\n' '{\"type\":\"system\",\"subtype\":\"init\",\"session_id\":\"sess-priv\"}'\n" +
		"  printf '%s\\n' '{\"type\":\"result\",\"subtype\":\"success\",\"result\":\"ok\",\"session_id\":\"sess-priv\",\"total_cost_usd\":0}'\ndone\n"
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binPath, "chat", "privacy-demo", "--mode", "default")
	cmd.Env = []string{"HOME=" + c.home, "PATH=" + os.Getenv("PATH"), "COMMANDEM_CLAUDE_BIN=" + bin,
		"TMPDIR=" + tmp, "COMMANDEM_AGENT_MEM_MB=0", "COMMANDEM_NO_DOTENV=1", "COMMANDEM_CHAT_RECONNECT_PROBE=0"}
	input, _ := cmd.StdinPipe()
	output, _ := cmd.StdoutPipe()
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	turn := `{"text":"please email jane.doe@gmail.com","authorship":"owner_composed","privacy_message_id":"m-1"}`
	stage := 0
	var acked, sawIssue bool
	scanner := bufio.NewScanner(output)
	scanner.Buffer(make([]byte, 1<<20), 1<<20)
	for scanner.Scan() {
		var e map[string]any
		if json.Unmarshal(scanner.Bytes(), &e) != nil {
			continue
		}
		switch {
		case e["event"] == "ready" && stage == 0:
			stage = 1
			_, _ = io.WriteString(input, turn+"\n")
		case e["privacy"] != nil && stage == 1:
			p := e["privacy"].(map[string]any)
			if p["kind"] != "review_required" || p["ackable"] != true || p["occurrence_id"] == nil {
				t.Fatalf("issue not ackable: %v", p)
			}
			sawIssue, stage = true, 2
			b, _ := json.Marshal(map[string]string{"type": "privacy_ack", "occurrence_id": p["occurrence_id"].(string)})
			_, _ = io.WriteString(input, string(b)+"\n")
		case e["privacy_ack"] != nil && stage == 2:
			if e["privacy_ack"].(map[string]any)["accepted"] != true {
				t.Fatalf("ack refused: %v", e)
			}
			acked, stage = true, 3
			_, _ = io.WriteString(input, turn+"\n")
		case e["event"] == "result" && stage == 3:
			_ = input.Close()
		}
	}
	_ = cmd.Wait()
	b, _ := os.ReadFile(log)
	if !sawIssue || !acked || !strings.Contains(string(b), "jane.doe@gmail.com") {
		t.Fatalf("issue=%v acked=%v delivered=%q stderr=%s", sawIssue, acked, b, stderr.String())
	}
	if strings.Count(string(b), "jane.doe@gmail.com") != 1 {
		t.Fatalf("the refused send and the ack line must never reach the provider: %q", b)
	}
}
