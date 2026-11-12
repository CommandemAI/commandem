package geminibin

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSimulationRefusesUnboundOverrideBeforeProviderResolution(t *testing.T) {
	root := t.TempDir()
	wrong := filepath.Join(root, "wrong-provider")
	if err := os.WriteFile(wrong, []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_SEEDED_DEMO_SIMULATION", "1")
	t.Setenv("COMMANDEM_SEEDED_DEMO_ROOT", root)
	t.Setenv("COMMANDEM_SEEDED_DEMO_SIMULATION_SHA256", "missing-binding")
	t.Setenv("COMMANDEM_GEMINI_BIN", wrong)
	if got := Path(); got != "" {
		t.Fatal("unbound simulation override was accepted; no provider was executed")
	}
}
