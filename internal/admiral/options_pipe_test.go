package admiral

import (
	"github.com/CommandemAI/commandem/internal/ownerask"
	"os"
	"strings"
	"testing"
)

func TestCanaryPipeOptionsRejectUnrelatedReply(t *testing.T) {
	raw, err := os.ReadFile("../../.commandem/roadmap/missions/m-bfc9147b.toml")
	if err != nil {
		t.Fatal(err)
	}
	// Exact incident note, without binding the fixture to changing answer state.
	start := strings.Index(string(raw), "Criteria are written first")
	end := strings.Index(string(raw)[start:], "\"\n")
	note := string(raw)[start : start+end]
	for _, options := range [][]string{ParseOptions(note), MatchOptions(note)} {
		if len(options) != 3 {
			t.Fatalf("want three canary choices, got %q", options)
		}
		if ownerask.ReplyMatchesOption("why did i get this prompt in full auto mode again", options) {
			t.Fatal("unrelated reply answered canary")
		}
		if !ownerask.ReplyMatchesOption("hold", options) {
			t.Fatal("hold must match")
		}
	}
}
