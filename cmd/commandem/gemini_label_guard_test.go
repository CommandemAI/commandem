package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agentinstall"
	"github.com/CommandemAI/commandem/internal/clitracking"
)

// Owner decision 2026-11-16: the Google command-line agent is shown as
// "Gemini", never "Gemini CLI"; Antigravity keeps its own name and the two
// labels stay distinct. Every table that carries a display label for the
// agent is checked here, plus the frozen help goldens.
func TestGeminiDisplayLabelIsGeminiEverywhere(t *testing.T) {
	if e, ok := agentinstall.Lookup("gemini"); !ok || e.Label != "Gemini" {
		t.Errorf("agentinstall label = %q", e.Label)
	}
	if e, ok := agentinstall.Lookup("antigravity"); !ok || e.Label != "Antigravity" {
		t.Errorf("agentinstall antigravity label = %q", e.Label)
	}
	if tg, ok := clitracking.Lookup("gemini"); !ok || tg.Label != "Gemini" {
		t.Errorf("clitracking label = %q", tg.Label)
	}
	goldens, _ := filepath.Glob(filepath.Join("testdata", "golden", "*.txt"))
	for _, g := range goldens {
		b, err := os.ReadFile(g)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), "Gemini CLI") {
			t.Errorf("%s still shows \"Gemini CLI\"", g)
		}
	}
}
