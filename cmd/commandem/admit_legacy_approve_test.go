package main

import (
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agents"
)

// Audit H3: legacy `approve <project>` must go through admission. An agent
// stored by a plan-mode `ask --agent goose` (which skips the flag check) used
// to be executed unattended, unsandboxed and ungated.
func TestLegacyApproveRefusesAnUnadmittedEngine(t *testing.T) {
	projectDir, _, _ := approveFixture(t)
	_ = projectDir
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Set(&agents.State{Project: "role-fixture", Phase: agents.Planned, Task: "t", Agent: "goose"}); err != nil {
		t.Fatal(err)
	}
	code, out := execVerb(t, "approve", "role-fixture")
	if code == 0 || strings.Contains(out, "executing approved plan") {
		t.Fatalf("approve with a goose plan must be refused before executing, code=%d out=%s", code, out)
	}
	if st, _ := mustReloadState(t, "role-fixture"); st != nil && st.Phase == agents.Running {
		t.Error("the task must not have been moved to running")
	}
}

func mustReloadState(t *testing.T, project string) (*agents.State, error) {
	t.Helper()
	s, err := agents.LoadStore()
	if err != nil {
		return nil, err
	}
	return s.Get(project), nil
}
