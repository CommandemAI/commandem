package main

import "testing"

func TestAuditSelfGateDispatchAndManifest(t *testing.T) {
	for _, marker := range []string{"COMMANDEM_AGENT_RUN", "COMMANDEM_PLUGIN"} {
		t.Run(marker, func(t *testing.T) {
			t.Setenv(marker, "1")
			gate := agentSelfGate
			if marker == "COMMANDEM_PLUGIN" {
				gate = pluginFleetGate
			}
			for _, args := range [][]string{{"approve", "p"}, {"approve", "--all"}, {"approve", "--run", "r"}, {"ask", "p", "task"}, {"retry", "--run", "r"}, {"manifest", "p", "--write"}, {"conduct", "goal", "--execute"}, {"orchestrate", "goal", "--execute=true"}, {"recipe", "run", "r", "--execute"}} {
				if refused, code := gate(args); !refused || code != 1 {
					t.Errorf("%v allowed: %v %d", args, refused, code)
				}
			}
			for _, args := range [][]string{{"manifest", "p", "--json"}, {"conduct", "goal"}, {"orchestrate", "goal"}, {"recipe", "run", "r"}} {
				if refused, _ := gate(args); refused {
					t.Errorf("read/preview refused: %v", args)
				}
			}
			t.Setenv(marker, "")
			if refused, _ := gate([]string{"ask", "p", "task"}); refused {
				t.Fatal("owner dispatch was removed")
			}
		})
	}
}
