package main

import "testing"

// The Guardrails rename: `guardrails` is a cobra alias of `persona`, and the
// unattended-run gate (which reads the raw verb) must refuse BOTH spellings.
func TestGuardrailsAliasResolvesToPersonaAndIsGated(t *testing.T) {
	root := newRootCmd()
	c, _, err := root.Find([]string{"guardrails"})
	if err != nil || c == nil || c.Name() != "persona" {
		t.Fatalf("guardrails must resolve to persona: %v %v", c, err)
	}
	t.Setenv("COMMANDEM_AGENT_RUN", "1")
	for _, verb := range []string{"persona", "guardrails"} {
		if refused, _ := agentSelfGate([]string{verb, "apply", "solo", "--yes"}); !refused {
			t.Errorf("%s apply must be refused inside an unattended run", verb)
		}
	}
}
