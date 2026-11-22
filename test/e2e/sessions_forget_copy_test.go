package e2e

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/chatcopy"
)

// forgetRun runs the real binary with a private HOME and support dir and the
// given stdin, returning stdout, stderr and the exit code.
func forgetRun(t *testing.T, c *cli, sup, stdin string, extraEnv []string, args ...string) (string, string, int) {
	t.Helper()
	cmd := exec.Command(binPath, args...)
	cmd.Env = append(append(baseEnv(c.home), "COMMANDEM_SUPPORT_DIR="+sup), extraEnv...)
	cmd.Stdin = strings.NewReader(stdin)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	code := 0
	if err := cmd.Run(); err != nil {
		ee, ok := err.(*exec.ExitError)
		if !ok {
			t.Fatalf("run %v: %v", args, err)
		}
		code = ee.ExitCode()
	}
	return out.String(), errb.String(), code
}

func TestSessionsForgetCopy(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	sup := filepath.Join(c.home, "sup")
	seed := func(agent, id string) {
		t.Helper()
		if err := chatcopy.Append(sup, agent, id, chatcopy.Entry{Role: "user", Text: "synthetic " + id}); err != nil {
			t.Fatal(err)
		}
	}
	has := func(agent, id string) bool {
		t.Helper()
		p, err := chatcopy.SessionPath(sup, agent, id)
		if err != nil {
			t.Fatal(err)
		}
		_, err = os.Stat(p)
		return err == nil
	}
	seed("grok", "s1")
	seed("grok", "s2")
	seed("muse", "m1")
	seed("acp:copilot", "c1")

	// Declining the prompt (n, or no input at all) deletes nothing.
	for _, in := range []string{"n\n", ""} {
		out, errOut, code := forgetRun(t, c, sup, in, nil, "sessions", "--forget-copy", "--agent", "grok", "--session", "s1")
		if code == 0 || out != "" || !strings.Contains(errOut, "Aborted") || !has("grok", "s1") {
			t.Fatalf("decline %q: code=%d out=%q err=%q", in, code, out, errOut)
		}
	}

	// One session, --yes, --json: only that session goes; shape is a named key.
	out, errOut, code := forgetRun(t, c, sup, "", nil, "sessions", "--forget-copy", "--agent", "grok", "--session", "s1", "--yes", "--json")
	if code != 0 || errOut != "" {
		t.Fatalf("forget one: code=%d err=%q", code, errOut)
	}
	var one struct {
		Forgot map[string]any `json:"forgot"`
	}
	if err := json.Unmarshal([]byte(out), &one); err != nil || one.Forgot["agent"] != "grok" || one.Forgot["session"] != "s1" ||
		one.Forgot["all"] != false || one.Forgot["sessions_removed"] != float64(1) {
		t.Fatalf("json: %q (%v)", out, err)
	}
	if has("grok", "s1") || !has("grok", "s2") || !has("muse", "m1") || !has("acp:copilot", "c1") {
		t.Fatal("forget one touched the wrong copies")
	}

	// The prompt accepts y; --all removes one agent's copies only.
	out, _, code = forgetRun(t, c, sup, "y\n", nil, "sessions", "--forget-copy", "--agent", "grok", "--all", "--json")
	var all struct {
		Forgot map[string]any `json:"forgot"`
	}
	if code != 0 || json.Unmarshal([]byte(out), &all) != nil || all.Forgot["all"] != true || all.Forgot["sessions_removed"] != float64(1) {
		t.Fatalf("forget all: code=%d out=%q", code, out)
	}
	if has("grok", "s2") || !has("muse", "m1") || !has("acp:copilot", "c1") {
		t.Fatal("forget all touched other agents")
	}

	// "copilot" names the Copilot preset's copies.
	if _, _, code = forgetRun(t, c, sup, "", nil, "sessions", "--forget-copy", "--agent", "copilot", "--session", "c1", "--yes"); code != 0 || has("acp:copilot", "c1") {
		t.Fatalf("copilot alias: code=%d", code)
	}

	// Refused inside an unattended run; nothing deleted.
	if _, errOut, code = forgetRun(t, c, sup, "", []string{"COMMANDEM_AGENT_RUN=1"}, "sessions", "--forget-copy", "--agent", "muse", "--all", "--yes"); code == 0 || !strings.Contains(errOut, "unattended") || !has("muse", "m1") {
		t.Fatalf("agent run: code=%d err=%q", code, errOut)
	}

	errCases := []struct {
		name string
		args []string
		code int
		want string
	}{
		{"unknown id", []string{"--agent", "muse", "--session", "nope", "--yes"}, 1, "no kept copy"},
		{"invalid id", []string{"--agent", "muse", "--session", "../x", "--yes"}, 2, "invalid"},
		{"invalid agent", []string{"--agent", "../muse", "--session", "m1", "--yes"}, 2, "invalid"},
		{"claude", []string{"--agent", "claude", "--all", "--yes"}, 2, "no copy is kept for claude"},
		{"codex", []string{"--agent", "codex", "--all", "--yes"}, 2, "no copy is kept for codex"},
		{"gemini", []string{"--agent", "gemini", "--all", "--yes"}, 2, "no copy is kept for gemini"},
		{"antigravity", []string{"--agent", "antigravity", "--all", "--yes"}, 2, "no copy is kept for antigravity"},
		{"local", []string{"--agent", "local", "--all", "--yes"}, 2, "no copy is kept for local"},
		{"no agent", []string{"--all", "--yes"}, 2, "needs --agent"},
		{"neither", []string{"--agent", "muse", "--yes"}, 2, "exactly one"},
		{"both", []string{"--agent", "muse", "--session", "m1", "--all", "--yes"}, 2, "exactly one"},
		{"pattern", []string{"--agent", "muse", "--all", "--yes", "someproject"}, 2, "no project pattern"},
	}
	for _, tc := range errCases {
		out, errOut, code := forgetRun(t, c, sup, "", nil, append([]string{"sessions", "--forget-copy"}, tc.args...)...)
		if code != tc.code || out != "" || !strings.HasPrefix(errOut, "commandem: ") || !strings.Contains(errOut, tc.want) {
			t.Errorf("%s: code=%d out=%q err=%q", tc.name, code, out, errOut)
		}
	}
	if !has("muse", "m1") {
		t.Fatal("an error case deleted a copy")
	}
	if _, errOut, code := forgetRun(t, c, sup, "", nil, "sessions", "--yes", "x"); code != 2 || !strings.Contains(errOut, "--forget-copy") {
		t.Fatalf("--yes alone: code=%d err=%q", code, errOut)
	}
}
