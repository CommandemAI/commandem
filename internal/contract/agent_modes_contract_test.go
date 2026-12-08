package contract_test

import (
	"encoding/json"
	"os"
	"reflect"
	"slices"
	"testing"

	"github.com/CommandemAI/commandem/internal/agentspec"
	"github.com/CommandemAI/commandem/internal/contract"
)

func TestAgentModeCatalogContract(t *testing.T) {
	var vocab struct {
		ChatModes []string `json:"chat_modes"`
	}
	readContract(t, "../../contract/vocab.json", &vocab)
	var table contract.AgentModeTable
	readContract(t, "../../contract/agent_modes.json", &table)
	embedded, err := contract.ChatAgentModes()
	if err != nil || !reflect.DeepEqual(table, embedded) {
		t.Fatalf("embedded table differs from canonical JSON: %v", err)
	}
	if len(table.Agents) != len(agentspec.Registry()) {
		t.Errorf("table has %d providers, want %d", len(table.Agents), len(agentspec.Registry()))
	}

	ids := make([]string, 0, len(table.Modes))
	for _, mode := range table.Modes {
		if !slices.Contains(vocab.ChatModes, mode.ID) || slices.Contains(ids, mode.ID) {
			t.Errorf("unknown or duplicate mode %q", mode.ID)
		}
		ids = append(ids, mode.ID)
	}
	if len(ids) != len(vocab.ChatModes) {
		t.Errorf("mode inventory %v differs from vocabulary %v", ids, vocab.ChatModes)
	}
	for _, spec := range agentspec.Registry() {
		row, ok := table.Agents[spec.Name]
		if !ok {
			t.Errorf("missing provider %q", spec.Name)
			continue
		}
		if !slices.Contains(row.Available, row.Default) {
			t.Errorf("provider %q default %q is unavailable", spec.Name, row.Default)
		}
		for _, id := range ids {
			available := slices.Contains(row.Available, id)
			reason := row.Unavailable[id]
			if available == (reason != "") {
				t.Errorf("provider %q mode %q needs either availability or an unavailable reason", spec.Name, id)
			}
		}
	}
}

func readContract(t *testing.T, path string, dst any) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, dst); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
}
