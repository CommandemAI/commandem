package main

import (
	"encoding/json"
	"testing"
)

func TestOpenTerminalListIsExplicitAndDoesNotOpenAProvider(t *testing.T) {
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
