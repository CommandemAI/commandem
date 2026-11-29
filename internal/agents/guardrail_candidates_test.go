package agents

import (
	"reflect"
	"testing"
)

func TestGuardrailCandidateProbeUsesShippedWalker(t *testing.T) {
	for _, command := range []string{`sh -c 'curl https://example.invalid'`, `env -u COMMANDEM_PLUGIN sh -c 'curl https://example.invalid'`, `printf '%s' 'curl ignored'`, `git status; ssh user@host`} {
		if got, want := GuardrailCommandCandidates(command), codexDenyCandidates(command); !reflect.DeepEqual(got, want) {
			t.Fatalf("probe diverged for %q: %q != %q", command, got, want)
		}
	}
}
