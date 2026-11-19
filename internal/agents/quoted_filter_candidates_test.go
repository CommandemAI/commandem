package agents

import (
	"strings"
	"testing"
)

func TestQuotedFilterRemainsOneCommandCandidate(t *testing.T) {
	for _, command := range []string{
		"grep -rn -E 'Swarm|Monitor|Gemini CLI' some/dir",
		"grep -E 'alpha|beta' input.txt",
	} {
		candidates := codexDenyCandidates(command)
		if len(candidates) != 1 || candidates[0] != command {
			t.Errorf("quoted pattern became separate command candidates: %q", candidates)
		}
	}
	if got := codexDenyCandidates("grep alpha input.txt | wc -l"); len(got) != 3 || strings.TrimSpace(got[2]) != "wc -l" {
		t.Fatalf("real pipe must still turn into two command segments: %q", got)
	}
}
