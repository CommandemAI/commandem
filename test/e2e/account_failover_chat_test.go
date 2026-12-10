//go:build !windows

package e2e

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/sources/claude"
)

// Same-agent account switch, through the built binary. A Claude lane on one
// account hit its limit and the chat restarts on ANOTHER account of the same
// provider with the lane's session id. Each account has its own config dir, so
// the new account cannot see that session unless Commandem carries it: it must
// copy the transcript, resume the copy as a fork, say so in the chat, and leave
// the original as the backup. No real provider runs (fake claude), no real
// account is touched (private HOME).
const failoverSession = "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"

type failoverChat struct {
	argvLog string
	events  []map[string]any
	oldHome string
	newHome string
	project string
}

// runFailoverChat prepares two Claude accounts, a transcript under "old", and
// starts `chat --account new --resume <session>` against a recording fake.
// extraEnv lets a case change the carry-over mode.
func runFailoverChat(t *testing.T, carryMode string) failoverChat {
	t.Helper()
	c := newCLI(t)
	project := filepath.Join(c.home, "Code", "fixture")
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	writeF(t, filepath.Join(project, "commandem.toml"), "name = \"fixture\"\n")
	if _, stderr, code := c.run("add", project); code != 0 {
		t.Fatal(stderr)
	}
	for _, name := range []string{"old", "new"} {
		if _, stderr, code := c.run("account", "--agent", "claude", "add", name); code != 0 {
			t.Skipf("claude account creation unavailable here: %s", stderr)
		}
	}
	if carryMode != "" {
		if _, stderr, code := c.run("prefs", "carry_over_mode", carryMode); code != 0 {
			t.Fatalf("prefs carry_over_mode %s: %s", carryMode, stderr)
		}
	}
	// The floor excludes the fixture HOME itself as a writable temp root.
	// Keep the fake's receipt in a private TMPDIR separate from HOME.
	tempRoot := t.TempDir()
	f := failoverChat{
		oldHome: supportPath(c.home, "agent-accounts", "claude", "old"),
		newHome: supportPath(c.home, "agent-accounts", "claude", "new"),
		project: project,
		argvLog: filepath.Join(tempRoot, "failover-argv.log"),
	}
	dir := filepath.Join(f.oldHome, "projects", claude.EncodePath(project))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	var body strings.Builder
	for i := 0; i < 6; i++ {
		role := "user"
		if i%2 == 1 {
			role = "assistant"
		}
		fmt.Fprintf(&body, `{"type":%q,"uuid":"u%d","timestamp":"2026-11-27T10:%02d:00Z","message":{"role":%q,"content":"turn %d"}}`+"\n", role, i, i, role, i)
	}
	writeF(t, filepath.Join(dir, failoverSession+".jsonl"), body.String())

	fake := filepath.Join(c.home, "fake-claude")
	script := "#!/bin/sh\ncase \"$1\" in --version) echo fixture; exit 0;; esac\n" +
		"printf 'CONFIG=%s ARGS=%s\\n' \"$CLAUDE_CONFIG_DIR\" \"$*\" >> '" + f.argvLog + "'\n" +
		"IFS= read -r request || exit 2\n" +
		"printf '%s\\n' '{\"type\":\"result\",\"subtype\":\"success\",\"result\":\"continued\",\"session_id\":\"sess-forked\"}'\n"
	if err := os.WriteFile(fake, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), binPath, "chat", "--agent", "claude", "--account", "new",
		"--resume", failoverSession, "--mode", "default", "--no-seed", "fixture")
	cmd.Dir = project
	cmd.Env = append(baseEnv(c.home), "COMMANDEM_CLAUDE_BIN="+fake, "TMPDIR="+tempRoot)
	cmd.Stdin = strings.NewReader("{\"text\":\"keep going\"}\n")
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil && strings.Contains(stderr.String(), "sandbox_apply") {
		t.Skipf("Seatbelt cannot nest here: %s", strings.TrimSpace(stderr.String()))
	}
	if err != nil {
		t.Fatalf("chat: %v, stdout: %s, stderr: %s", err, out, stderr.String())
	}
	sc := bufio.NewScanner(strings.NewReader(string(out)))
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		var ev map[string]any
		if json.Unmarshal(sc.Bytes(), &ev) == nil {
			f.events = append(f.events, ev)
		}
	}
	return f
}

func (f failoverChat) notice() (text, category string) {
	for _, ev := range f.events {
		if ev["event"] == "notice" {
			text, _ = ev["text"].(string)
			category, _ = ev["notice_category"].(string)
			if category != "" {
				return
			}
		}
	}
	return "", ""
}

func TestChatSwitchedToAnotherAccountCarriesTheSessionAndSaysSo(t *testing.T) {
	t.Parallel()
	f := runFailoverChat(t, "")
	argv, err := os.ReadFile(f.argvLog)
	if err != nil {
		t.Fatalf("fake claude never ran: %v", err)
	}
	// The new account's provider runs with its own config dir and resumes the
	// carried copy as a fork (so the original is not edited).
	if !strings.Contains(string(argv), "CONFIG="+f.newHome) {
		t.Errorf("the chat did not run on the new account: %s", argv)
	}
	if !strings.Contains(string(argv), "--resume "+failoverSession) || !strings.Contains(string(argv), "--fork-session") {
		t.Errorf("the new account must resume the carried session as a fork: %s", argv)
	}
	// The transcript exists under the new account; the original is the backup.
	newCopy, ok := claude.SessionPathAt(f.newHome, f.project, failoverSession)
	if !ok {
		t.Fatalf("transcript was not carried to the new account (%s)", f.newHome)
	}
	if b, _ := os.ReadFile(newCopy); !strings.Contains(string(b), "turn 5") {
		t.Errorf("carried transcript is incomplete: %q", b)
	}
	if _, ok := claude.SessionPathAt(f.oldHome, f.project, failoverSession); !ok {
		t.Errorf("the original transcript must stay as the backup")
	}
	// Disclosure in the chat: one notice naming both accounts, with the
	// carry-over category the app keys on.
	text, category := f.notice()
	if category != "carry_over" {
		t.Fatalf("no carry-over notice in the chat stream (category %q): %+v", category, f.events)
	}
	for _, want := range []string{`"old"`, `"new"`} {
		if !strings.Contains(text, want) {
			t.Errorf("notice %q does not name the account %s", text, want)
		}
	}
	if strings.Contains(text, "—") {
		t.Errorf("no em-dashes in the notice: %q", text)
	}
}

// Control: with carry-over turned off the same switch copies nothing and the
// chat says it starts fresh, so the case above can fail.
func TestChatSwitchedToAnotherAccountNeverModeCarriesNothing(t *testing.T) {
	t.Parallel()
	f := runFailoverChat(t, "never")
	if _, ok := claude.SessionPathAt(f.newHome, f.project, failoverSession); ok {
		t.Errorf("never mode copied the transcript to the new account")
	}
	argv, _ := os.ReadFile(f.argvLog)
	if strings.Contains(string(argv), "--resume "+failoverSession) {
		t.Errorf("never mode must not resume the other account's session: %s", argv)
	}
}
