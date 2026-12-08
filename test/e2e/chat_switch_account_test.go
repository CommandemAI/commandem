package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
)

// `commandem chat switch-account <lane> <account>` (Mission m-1b9e9163) stages
// a switch-account command for one live lane; the app restarts that lane's
// proxy on the new account and resumes its session, without relaunching.
// The lane itself may ask (agent-triggerable), as may the owner, the Admiral
// or the Coordinator. An unattended agent run is refused unless the owner set
// agent_account_switch, and a plugin is always refused. Nothing is staged on
// any refusal.
func TestChatSwitchAccount(t *testing.T) {
	c := newCLI(t)
	state := filepath.Join(c.home, "switch-support")
	env := []string{"COMMANDEM_SUPPORT_DIR=" + state}
	repo := c.gitRepo("switch-fixture")
	if _, stderr, code := c.runEnv(env, "add", repo); code != 0 {
		t.Fatalf("add: %d %s", code, stderr)
	}
	if _, stderr, code := c.runEnv(env, "account", "--agent", "claude", "add", "work"); code != 0 {
		t.Fatalf("account add: %d %s", code, stderr)
	}
	const session = "0b8f4c62-7a51-4c3e-9d0e-5f2b6a1c9e47"
	const address = "claude@" + session
	const other = "claude@1c2d3e4f-5a6b-4c7d-8e9f-0a1b2c3d4e5f"
	pid := os.Getpid()
	birth := agents.ProcLstart(pid)
	if birth == "" {
		t.Fatal("INVALID_INSTRUMENT: cannot establish the fixture process birth")
	}
	// This test process is the lane: the commandem child it runs descends
	// from it, so a call from here is the lane asking for itself.
	raw, _ := json.Marshal([]map[string]any{{
		"pid": pid, "lstart": birth, "project": "switch-fixture", "agent": "claude",
		"account": "default", "session_id": session, "address": address, "state": "idle",
		"preferenceKey": "switch-fixture\u0001tab:1",
		"last_turn_end": time.Now().UTC().Format(time.RFC3339),
	}})
	announceLanesBinaryWrite(t, filepath.Join(state, "chat_processes.json"), string(raw))

	staged := func() string {
		t.Helper()
		out, stderr, code := c.runEnv(env, "announce", "--history", "--json")
		if code != 0 {
			t.Fatalf("announce --history: %d %s", code, stderr)
		}
		return out
	}

	refusals := []struct {
		name string
		env  []string
		args []string
		want string
	}{
		{"plugin", []string{"COMMANDEM_PLUGIN=1"}, []string{address, "work"}, "plugin"},
		{"agent run without the owner's allowance", []string{"COMMANDEM_AGENT_RUN=1"}, []string{address, "work"}, "agent_account_switch"},
		{"unknown account", nil, []string{address, "nosuch"}, "not found"},
		{"already on that account", nil, []string{address, "default"}, "already"},
		{"not a live lane", nil, []string{other, "work"}, "no live lane"},
		{"not a lane address", nil, []string{"claude", "work"}, "lane"},
		{"needs two arguments", nil, []string{address}, "usage"},
	}
	for _, tc := range refusals {
		t.Run(tc.name, func(t *testing.T) {
			out, stderr, code := c.runEnv(append(append([]string{}, env...), tc.env...), append([]string{"chat", "switch-account"}, tc.args...)...)
			if code == 0 || !strings.Contains(stderr, tc.want) || strings.Contains(out, "Staged") {
				t.Fatalf("exit=%d stdout=%q stderr=%q (want refusal containing %q)", code, out, stderr, tc.want)
			}
		})
	}
	if h := staged(); strings.Contains(h, `"id"`) {
		t.Fatalf("a refusal staged a record: %s", h)
	}

	t.Run("the lane switches itself", func(t *testing.T) {
		out, stderr, code := c.runEnv(env, "chat", "switch-account", address, "work", "--reason", "usage limit", "--json")
		if code != 0 {
			t.Fatalf("exit=%d stderr=%q", code, stderr)
		}
		var v struct {
			Switch struct {
				ID, Lane, Project, Account, From, Origin string
			} `json:"switch_account"`
		}
		if err := json.Unmarshal([]byte(out), &v); err != nil || v.Switch.ID == "" {
			t.Fatalf("bad --json: %v %q", err, out)
		}
		if v.Switch.Lane != address || v.Switch.Project != "switch-fixture" || v.Switch.Account != "work" ||
			v.Switch.From != "default" || v.Switch.Origin != "lane" {
			t.Fatalf("wrong switch: %+v", v.Switch)
		}
		if h := staged(); !strings.Contains(h, v.Switch.ID) {
			t.Fatalf("history lacks the staged record %s: %s", v.Switch.ID, h)
		}
		raw, err := os.ReadFile(filepath.Join(state, "announce", v.Switch.ID+".json"))
		if err != nil {
			t.Fatalf("staged record unreadable: %v", err)
		}
		var rec struct{ Command, Account, To, Project string }
		if err := json.Unmarshal(raw, &rec); err != nil || rec.Command != "switch-account" ||
			rec.Account != "work" || rec.To != address || rec.Project != "switch-fixture" {
			t.Fatalf("staged record is wrong: %v %s", err, raw)
		}
	})

	t.Run("an agent run the owner allowed", func(t *testing.T) {
		if _, stderr, code := c.runEnv(env, "prefs", "agent_account_switch", "true"); code != 0 {
			t.Fatalf("prefs: %d %s", code, stderr)
		}
		out, stderr, code := c.runEnv(append(append([]string{}, env...), "COMMANDEM_AGENT_RUN=1"), "chat", "switch-account", address, "work")
		if code != 0 || !strings.Contains(out, "Staged") {
			t.Fatalf("exit=%d stdout=%q stderr=%q", code, out, stderr)
		}
	})
}
