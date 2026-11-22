package e2e

// Mission 1138: the ACP preset agents in `setup agents` (installed from PATH,
// never from notes) and their own sign-in, against the fake peers.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type acpSetupRow struct {
	ID            string `json:"id"`
	Label         string `json:"label"`
	Installed     bool   `json:"installed"`
	AccountState  string `json:"account_state"`
	SignInCommand string `json:"sign_in_command"`
}

func acpSetupRows(t *testing.T, c *cli, env []string) map[string]acpSetupRow {
	t.Helper()
	out, stderr, code := c.runEnv(env, "setup", "agents", "--json")
	if code != 0 {
		t.Fatalf("setup agents: %d %s", code, stderr)
	}
	var rep struct {
		Agents []acpSetupRow `json:"agents"`
	}
	if err := json.Unmarshal([]byte(out), &rep); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	rows := map[string]acpSetupRow{}
	for _, r := range rep.Agents {
		rows[r.ID] = r
	}
	return rows
}

func TestACPPresetSetupRowsFollowPATHAndSignIn(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	fakes, _ := filepath.Abs(filepath.Join("..", "fakeagents"))
	empty := t.TempDir()
	// A PATH that holds no agent (plus the system dirs the verb itself needs).
	// COMMANDEM_STANDARD_BIN_DIRS keeps host installs (/opt/homebrew/bin etc.)
	// invisible to the probe; it replaces the standard folder list.
	hostless := "COMMANDEM_STANDARD_BIN_DIRS=" + filepath.Join(c.home, ".local", "bin")
	noAgents := []string{"PATH=" + empty + ":/usr/bin:/bin", hostless}
	for id, label := range map[string]string{
		"copilot": "Copilot CLI (ACP, preview)", "opencode": "OpenCode (ACP, preview)", "cursor": "Cursor CLI (ACP, preview)"} {
		r, ok := acpSetupRows(t, c, noAgents)[id]
		if !ok || r.Label != label || r.Installed {
			t.Fatalf("%s with no binary: %+v ok=%v", id, r, ok)
		}
	}

	bin := t.TempDir()
	for _, n := range []string{"copilot", "opencode", "cursor-agent"} {
		if err := os.Symlink(filepath.Join(fakes, n), filepath.Join(bin, n)); err != nil {
			t.Fatal(err)
		}
	}
	log := filepath.Join(c.home, "fake.log")
	env := []string{"PATH=" + bin + ":/usr/bin:/bin", "FAKE_AGENT_LOG=" + log, hostless}
	rows := acpSetupRows(t, c, env)
	for _, id := range []string{"copilot", "opencode", "cursor"} {
		r := rows[id]
		if !r.Installed || r.AccountState != "unverified" || !strings.Contains(r.SignInCommand, "model --agent "+id+" --sign-in") {
			t.Fatalf("%s with the binary on PATH: %+v", id, r)
		}
	}

	// The sign-in runs each vendor's OWN login (embedded = run in this PTY).
	for id, want := range map[string]string{"copilot": `["login"]`, "opencode": `["auth", "login"]`, "cursor": `["login"]`} {
		if _, stderr, code := c.runEnv(env, "model", "--agent", id, "--sign-in", "--embedded"); code != 0 {
			t.Fatalf("%s sign-in: %d %s", id, code, stderr)
		}
		data, _ := os.ReadFile(log)
		if !strings.Contains(string(data), `"argv": `+want) {
			t.Fatalf("%s sign-in did not run its own login %s; log:\n%s", id, want, data)
		}
	}
}
