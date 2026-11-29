package admiral

import (
	"github.com/CommandemAI/commandem/internal/ownerask"
	"os"
	"testing"
)

func TestCanaryPipeOptionsRejectUnrelatedReply(t *testing.T) {
	// Frozen copy of the t-ce7ac1bb note (Mission m-bfc9147b, 2026-11-29), so
	// later roadmap edits cannot change the incident this test pins.
	raw, err := os.ReadFile("testdata/t-ce7ac1bb-note.txt")
	if err != nil {
		t.Fatal(err)
	}
	note := string(raw)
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
