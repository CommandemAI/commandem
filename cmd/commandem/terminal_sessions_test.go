package main

import (
	"encoding/json"
	"testing"
)

func TestOpenTerminalListIsExplicitAndDoesNotOpenAProvider(t *testing.T) {
	skipUnlessDarwin(t, "persistent terminal holders (macOS screen)")
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", home)
	code, out := execVerb(t, "open", "--shell-session", "list", "--fleet", "--json")
	if code != 0 {
		t.Fatalf("list exit%d: %s", code, out)
	}
	var got []map[string]any
	if json.Unmarshal([]byte(out), &got) != nil || len(got) != 0 {
		t.Fatalf("empty fleet references: %s", out)
	}
}

func TestOpenTerminalCloseAllIsExplicitAndRefusesScopes(t *testing.T) {
	skipUnlessDarwin(t, "persistent terminal holders (macOS screen)")
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", home)
	code, out := execVerb(t, "open", "--shell-session", "close-all", "--json")
	if code != 0 {
		t.Fatalf("close-all exit%d: %s", code, out)
	}
	var got map[string]any
	if json.Unmarshal([]byte(out), &got) != nil || got["closed"] != float64(0) || got["retained"] != float64(0) {
		t.Fatalf("empty namespace: %s", out)
	}
	if code, _ := execVerb(t, "open", "--shell-session", "close-all", "--fleet"); code != 2 {
		t.Fatalf("close-all with --fleet must be refused, got %d", code)
	}
	t.Setenv("COMMANDEM_AGENT_RUN", "1")
	if code, _ := execVerb(t, "open", "--shell-session", "close-all"); code != 1 {
		t.Fatalf("close-all inside an agent run must be refused, got %d", code)
	}
}
