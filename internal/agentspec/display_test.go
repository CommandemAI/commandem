package agentspec

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agentcli"
)

// displayRow is one row of contract/agent_display.json, the fixture the Swift
// menubar's agent display table is asserted against (AgentDisplayTests).
type displayRow struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	Summary string `json:"summary"`
}

func displayFixturePath() string {
	return filepath.Join("..", "..", "contract", "agent_display.json")
}

func currentDisplay() []displayRow {
	rows := []displayRow{}
	for _, spec := range Registry() {
		rows = append(rows, displayRow{ID: spec.Name, Label: spec.Label, Summary: spec.Summary})
	}
	return rows
}

func TestEveryCatalogAgentHasASummary(t *testing.T) {
	for _, spec := range Registry() {
		if strings.TrimSpace(spec.Summary) == "" {
			t.Errorf("%s: catalog agent has no summary", spec.Name)
		}
		if strings.Contains(spec.Summary, "—") || strings.Contains(spec.Summary, "–") {
			t.Errorf("%s: summary must not contain dashes: %q", spec.Name, spec.Summary)
		}
	}
	// Open-only terminal CLIs are launched by agentcli but are not chat
	// dispatch targets; they still need a picker-ready summary.
	for _, agent := range agentcli.Registry() {
		if Summary(agent.Name) == "" {
			t.Errorf("%s: agentcli agent has no summary", agent.Name)
		}
	}
	if Summary("api:fixture") != "" || Summary("") != "" {
		t.Error("dynamic or empty ids must have no summary")
	}
}

func TestGeminiAndAntigravityAreDistinguishable(t *testing.T) {
	gemini, _ := Lookup("gemini")
	agy, _ := Lookup("antigravity")
	if gemini.Label != "Gemini CLI" || agy.Label != "Antigravity" {
		t.Fatalf("labels = %q / %q", gemini.Label, agy.Label)
	}
	if !strings.Contains(gemini.Summary, "terminal agent") || !strings.Contains(agy.Summary, "agy") {
		t.Fatalf("summaries do not separate the two: %q / %q", gemini.Summary, agy.Summary)
	}
	// Machine identifiers are unchanged by the label change.
	want := []string{"claude", "codex", "gemini", "antigravity", "goose", "local", "grok", "muse"}
	var got []string
	for _, spec := range Registry() {
		got = append(got, spec.Name)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("routing ids changed: %v", got)
	}
	if a, ok := func() (agentcli.Agent, bool) { return agentcli.Lookup("gemini") }(); !ok || a.Bin != "gemini" || a.Label != "Gemini CLI" {
		t.Fatalf("agentcli gemini = %+v", a)
	}
}

func TestDisplayFixtureMatchesCatalog(t *testing.T) {
	want, err := json.MarshalIndent(map[string]any{"agents": currentDisplay()}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	want = append(want, '\n')
	if os.Getenv("COMMANDEM_UPDATE_AGENT_DISPLAY") == "1" {
		if err := os.WriteFile(displayFixturePath(), want, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(displayFixturePath())
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	if string(got) != string(want) {
		t.Fatalf("contract/agent_display.json is stale; run COMMANDEM_UPDATE_AGENT_DISPLAY=1 go test ./internal/agentspec")
	}
}
