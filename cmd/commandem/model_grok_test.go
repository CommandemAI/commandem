//go:build darwin || linux

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

type grokModelWire struct {
	Agent   string   `json:"agent"`
	State   string   `json:"state"`
	Models  []string `json:"models"`
	Default string   `json:"default"`
	Reason  string   `json:"reason"`
}

func grokModelsVerb(t *testing.T) grokModelWire {
	t.Helper()
	code, out := execVerb(t, "model", "--agent", "grok", "--json")
	if code != 0 {
		t.Fatalf("model --agent grok --json: %d %q", code, out)
	}
	var wire grokModelWire
	if err := json.Unmarshal([]byte(out), &wire); err != nil {
		t.Fatalf("not one JSON object: %v: %q", err, out)
	}
	return wire
}

func TestModelAgentGrokListsWhatTheCLIReports(t *testing.T) {
	cmdGrokPrepR1New(t)
	bin := filepath.Join(t.TempDir(), "grok")
	script := "#!/bin/sh\nprintf 'Default model: grok-9\\n\\nAvailable models:\\n  * grok-9 (default)\\n  grok-9-mini\\n'\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_GROK_BIN", bin)
	wire := grokModelsVerb(t)
	if wire.Agent != "grok" || wire.State != "ready" || len(wire.Models) != 2 || wire.Models[1] != "grok-9-mini" || wire.Default != "grok-9" {
		t.Fatalf("wire = %+v", wire)
	}
}

func TestModelAgentGrokIsUnknownNotInvented(t *testing.T) {
	cmdGrokPrepR1New(t)
	t.Setenv("COMMANDEM_GROK_BIN", filepath.Join(t.TempDir(), "absent"))
	wire := grokModelsVerb(t)
	if wire.State != "unknown" || len(wire.Models) != 0 || wire.Reason == "" {
		t.Fatalf("a missing CLI must report unknown with no models: %+v", wire)
	}
}
