package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const e2eFakeToken = "ghp" + "_1234567890abcdefghijklmnopqrstuvwxyz"

// Slice B: a holder's text is unreadable until the owner shares the tab, is
// masked and logged when read, and an unattended run may read but never share.
func TestTerminalReadShareLogEvidence(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS screen holders")
	}
	c := newCLI(t)
	c.gitRepo("app")
	shell := filepath.Join(t.TempDir(), "shell.sh")
	writeF(t, shell, "#!/bin/sh\necho hello-e2e\necho TOKEN="+e2eFakeToken+"\nexec sleep 120\n")
	if err := os.Chmod(shell, 0o755); err != nil {
		t.Fatal(err)
	}
	out, errOut, code := c.runEnv([]string{"SHELL=" + shell}, "open", "app", "--shell-session", "create")
	if code != 0 {
		t.Fatalf("create: %d %s", code, errOut)
	}
	var created struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal([]byte(out), &created); err != nil || created.ID == "" {
		t.Fatalf("create output %q: %v", out, err)
	}
	t.Cleanup(func() { c.run("open", "app", "--shell-session", "close", "--session-id", created.ID) })
	id := created.ID

	// 1. Unshared: refused, nothing on stdout.
	out, errOut, code = c.run("terminal", "read", "app", "--tab", id)
	if code != 1 || out != "" || !strings.Contains(errOut, "commandem: terminal read") || !strings.Contains(errOut, "not shared") {
		t.Fatalf("unshared read: code=%d out=%q err=%q", code, out, errOut)
	}
	// 2. Shared: masked text. The app writes terminal-share.json; the share
	// verb itself refuses descendants of a chat proxy (which this test may be),
	// so its owner path is covered in-process by TestTerminalShareVerb.
	writeF(t, supportPath(c.home, "terminal-share.json"),
		`{"schema_version":1,"tabs":{"`+id+`":{"shared":true,"changed_at":"2026-11-25T00:00:00Z","changed_by":"macos_app"}}}`)
	var read struct {
		R struct {
			Text       string `json:"text"`
			Redactions int    `json:"redactions"`
		} `json:"terminal_read"`
	}
	readOnce := func(env ...string) int {
		t.Helper()
		var o string
		o, errOut, code = c.runEnv(env, "terminal", "read", "app", "--tab", id, "--json")
		if code == 0 {
			if err := json.Unmarshal([]byte(o), &read); err != nil {
				t.Fatalf("read json %q: %v", o, err)
			}
		}
		return code
	}
	// The holder prints asynchronously: retry until the first line is there.
	for i := 0; i < 40; i++ {
		if readOnce() == 0 && strings.Contains(read.R.Text, "hello-e2e") {
			break
		}
	}
	if !strings.Contains(read.R.Text, "hello-e2e") || strings.Contains(read.R.Text, e2eFakeToken) || read.R.Redactions < 1 {
		t.Fatalf("shared read: %+v (%s)", read, errOut)
	}
	// 3. Redaction holds with the display switch off.
	if readOnce("COMMANDEM_NO_REDACT=1") != 0 || strings.Contains(read.R.Text, e2eFakeToken) {
		t.Fatalf("NO_REDACT leaked the token: %+v", read)
	}
	// 4. Unattended run: read allowed, share refused, plugin refused.
	if readOnce("COMMANDEM_AGENT_RUN=1") != 0 {
		t.Fatalf("unattended read refused: %s", errOut)
	}
	if o, e, cd := c.runEnv([]string{"COMMANDEM_AGENT_RUN=1"}, "terminal", "share", "app", "--tab", id, "--off"); cd != 1 || o != "" || !strings.Contains(e, "commandem:") {
		t.Fatalf("unattended share: %d %q %q", cd, o, e)
	}
	if o, e, cd := c.runEnv([]string{"COMMANDEM_PLUGIN=1"}, "terminal", "share", "app", "--tab", id, "--off"); cd != 1 || o != "" {
		t.Fatalf("plugin share: %d %q %q", cd, o, e)
	}
	if o, _, cd := c.runEnv([]string{"COMMANDEM_PLUGIN=1"}, "terminal", "read", "app", "--tab", id); cd != 1 || o != "" {
		t.Fatalf("plugin read: %d %q", cd, o)
	}
	// Still shared after the refused share attempts.
	if readOnce() != 0 {
		t.Fatal("a refused share changed the tab")
	}

	// 5. The log has a row per access, content-free, unattended flagged.
	out, errOut, code = c.run("terminal", "log", "app", "--json")
	if code != 0 {
		t.Fatalf("log: %d %s", code, errOut)
	}
	var log struct {
		Rows []struct {
			Kind       string `json:"kind"`
			Result     string `json:"result"`
			Reason     string `json:"reason"`
			Unattended bool   `json:"unattended"`
		} `json:"terminal_access"`
	}
	if err := json.Unmarshal([]byte(out), &log); err != nil {
		t.Fatal(err)
	}
	refused, unattended, plugin := 0, 0, 0
	for _, r := range log.Rows {
		if r.Result == "refused" {
			refused++
		}
		if r.Reason == "plugin" {
			plugin++
		}
		if r.Unattended && r.Result == "served" {
			unattended++
		}
	}
	if refused != 2 || plugin != 1 || unattended != 1 || len(log.Rows) < 5 {
		t.Fatalf("log rows: %+v", log.Rows)
	}
	raw, _ := os.ReadFile(supportPath(c.home, "terminal-access.jsonl"))
	if strings.Contains(string(raw), "hello-e2e") || strings.Contains(string(raw), "ghp_") {
		t.Fatal("access log contains terminal text")
	}
	if out, _, code = c.run("terminal", "log", "app", "--since", "1h", "--json"); code != 0 || !strings.Contains(out, "terminal_access") {
		t.Fatalf("log --since: %d %s", code, out)
	}

	// 6. ls reports the share state.
	out, _, code = c.run("terminal", "ls", "app", "--json")
	if code != 0 || !strings.Contains(out, `"terminals"`) || !strings.Contains(out, id) || !strings.Contains(out, `"shared": true`) {
		t.Fatalf("ls: %d %s", code, out)
	}

	// 7. Evidence: redacted on save, readable by id.
	out, errOut, code = c.runStdin("failed: TOKEN="+e2eFakeToken+"\nexit 1\n", "terminal", "evidence", "app", "--save", "--exit", "1", "--duration", "12.4s", "--json", "--", "go", "test", "./...")
	if code != 0 {
		t.Fatalf("evidence save: %d %s", code, errOut)
	}
	var saved struct {
		E struct {
			ID      string `json:"id"`
			Command string `json:"command"`
			Exit    int    `json:"exit"`
		} `json:"terminal_evidence"`
	}
	if err := json.Unmarshal([]byte(out), &saved); err != nil || !strings.HasPrefix(saved.E.ID, "te-") || saved.E.Command != "go test ./..." || saved.E.Exit != 1 {
		t.Fatalf("saved: %s", out)
	}
	out, _, code = c.run("terminal", "evidence", "app", saved.E.ID)
	if code != 0 || strings.Contains(out, e2eFakeToken) || !strings.Contains(out, "failed:") {
		t.Fatalf("evidence show: %d %s", code, out)
	}
}
