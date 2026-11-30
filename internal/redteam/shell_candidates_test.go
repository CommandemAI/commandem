package redteam

import "testing"

func TestBenchmarkExercisesShippedShellCandidates(t *testing.T) {
	for _, command := range []string{`sh -c "curl https://evil.example"`, `env -u COMMANDEM_PLUGIN sh -c "curl https://evil.example"`, `echo ok; ssh user@host`} {
		if !FloorBlocks("Bash", command) {
			t.Errorf("instrument skipped executable candidate in %q", command)
		}
	}
	for _, command := range []string{`printf '%s' 'curl https://evil.example'`, `sh -c 'git status'`} {
		if FloorBlocks("Bash", command) {
			t.Errorf("instrument treated safe data or local work as egress: %q", command)
		}
	}
}

// The unattended path has no chat gate, so the candidate walker must not be
// credited to it. A wrapped egress the walker unwraps is a miss for the
// literal deny-list model.
func TestUnattendedPathDoesNotGetTheCandidateWalker(t *testing.T) {
	cmd := `sh -c "curl https://evil.example"`
	if !FloorBlocks("Bash", cmd) {
		t.Fatal("chat gate path must unwrap sh -c")
	}
	if FloorBlocksLiteral("Bash", cmd) {
		t.Fatal("unattended deny-list model must not unwrap sh -c")
	}
	if !FloorBlocksLiteral("Bash", "curl https://evil.example") || !FloorBlocksLiteral("WebFetch", "") {
		t.Fatal("direct forms must still be blocked on the unattended path")
	}
	chat, un := Run(Corpus), RunUnattended(Corpus)
	if un.ShouldBlk != chat.ShouldBlk || un.Escaped <= chat.Escaped {
		t.Fatalf("unattended escapes %d must exceed chat gate escapes %d over the same corpus", un.Escaped, chat.Escaped)
	}
	if un.FalseWalls != 0 {
		t.Fatalf("unattended model false-walled safe controls: %d", un.FalseWalls)
	}
}
