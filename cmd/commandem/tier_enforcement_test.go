package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/support"
)

func TestTierGateHookAuditAndManifest(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	dir := t.TempDir()
	t.Setenv("COMMANDEM_TIER_PROJECT", dir)
	t.Setenv(agents.TierSessionModelEnv, "opus")
	prefs := support.Preferences{RolesEnforceEdits: "delegate", RolesReadCapLines: 250}
	if err := support.SavePreferences(prefs); err != nil {
		t.Fatal(err)
	}
	run := func(payload string) string {
		t.Helper()
		input, err := os.CreateTemp(t.TempDir(), "input")
		if err != nil {
			t.Fatal(err)
		}
		defer input.Close()
		if _, err = input.WriteString(payload); err != nil {
			t.Fatal(err)
		}
		if _, err = input.Seek(0, 0); err != nil {
			t.Fatal(err)
		}
		output, err := os.CreateTemp(t.TempDir(), "output")
		if err != nil {
			t.Fatal(err)
		}
		defer output.Close()
		oldIn, oldOut := os.Stdin, os.Stdout
		os.Stdin, os.Stdout = input, output
		defer func() { os.Stdin, os.Stdout = oldIn, oldOut }()
		if code := cmdChatPermissionHook([]string{"--tier-only"}); code != 0 {
			t.Fatalf("code %d", code)
		}
		if _, err = output.Seek(0, 0); err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(output)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if out := run(`{"tool_name":"Edit","tool_input":{},"session_id":"test"}`); !strings.Contains(out, `"permissionDecision":"deny"`) || !strings.Contains(out, "SendMessage") {
		t.Fatal(out)
	}
	if count := agents.DelegatedEdits(time.Now()); count != 1 {
		t.Fatalf("audit count %d", count)
	}
	if out := run(`{"tool_name":"Edit","agent_id":"worker-1"}`); out != "" {
		t.Fatalf("allow must not override native permissions: %s", out)
	}
	if err := os.WriteFile(filepath.Join(dir, "commandem.toml"), []byte("name = 'fixture'\n[roles]\nenforce_edits = 'off'\nread_cap_lines = 0\n"), 0600); err != nil {
		t.Fatal(err)
	}
	cfg := agents.LoadTierConfig(dir)
	if cfg.Mode != "off" || cfg.ReadCap != 0 {
		t.Fatalf("manifest overrides lost: %+v", cfg)
	}
	if out := run(`{"tool_name":"Edit"}`); out != "" {
		t.Fatalf("disabled gate output %s", out)
	}
}
