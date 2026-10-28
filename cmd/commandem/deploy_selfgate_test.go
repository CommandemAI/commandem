package main

import "testing"

// TestDeployEnvFlagsSelfGated pins the "zero new gate code" claim
// (DESIGN.md (g)): --env/--rollback/--promote are refused inside an
// unattended agent run and for a plugin-invoked commandem for FREE,
// because agentSelfVerbs["deploy"] / pluginExecutionVerbs["deploy"]
// already match on the verb name alone, before any flag is inspected.
// This test exercises the exact argv shapes the new flags produce, so a
// future refactor that keys off flags instead of the verb can't silently
// narrow the refusal.
func TestDeployEnvFlagsSelfGated(t *testing.T) {
	t.Setenv("COMMANDEM_AGENT_RUN", "1")
	for _, args := range [][]string{
		{"deploy", "someproj", "--env", "staging"},
		{"deploy", "someproj", "--env", "production", "--rollback", "--yes"},
		{"deploy", "someproj", "--promote", "staging->production", "--yes"},
	} {
		if refused, code := agentSelfGate(args); !refused || code != 1 {
			t.Errorf("agentSelfGate(%v) = refused=%v code=%d, want refused=true code=1", args, refused, code)
		}
	}
	t.Setenv("COMMANDEM_AGENT_RUN", "")

	t.Setenv("COMMANDEM_PLUGIN", "1")
	for _, args := range [][]string{
		{"deploy", "someproj", "--env", "staging"},
		{"deploy", "someproj", "--env", "production", "--rollback", "--yes"},
		{"deploy", "someproj", "--promote", "staging->production", "--yes"},
	} {
		if refused, code := pluginFleetGate(args); !refused || code != 1 {
			t.Errorf("pluginFleetGate(%v) = refused=%v code=%d, want refused=true code=1", args, refused, code)
		}
	}
}
