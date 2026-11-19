package ctxeval

import (
	"os"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/brief"
)

// The live two-turn pilot must measure the shipped directive, not a paraphrase.
func TestMultiTurnPilotUsesShippedFinishDirective(t *testing.T) {
	b, err := os.ReadFile("../../scripts/capstone/finish-directive.txt")
	if os.IsNotExist(err) {
		t.Skip("requires scripts/capstone/finish-directive.txt, a research harness file withheld from the public export")
	}
	if err != nil {
		t.Fatal(err)
	}
	want := brief.ModuleConfig{FinishHonestly: brief.FinishModule{Enabled: true, Tests: "local"}}.Render()
	if strings.TrimSpace(string(b)) != strings.TrimSpace(want) {
		t.Fatal("pilot directive drifted from shipped finish-honestly module")
	}
}
