package main

import (
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
)

func TestRestartStepsUseOnlyTheRegisteredBaseProject(t *testing.T) {
	alpha, beta := ownerStepFixture(t)
	addOwnerStep(t, "stepalpha", alpha, "Alpha owner step", "")
	addOwnerStep(t, "stepbeta", beta, "Beta owner step", "")
	for _, name := range []string{"stepalpha-codex", "stepalpha-codex-2"} {
		if _, err := registry.Register(registry.ProjectConfig{
			Name: name, WorkingDir: t.TempDir(), Tags: []string{"agent-worktree"},
		}); err != nil {
			t.Fatal(err)
		}
	}
	for _, project := range []string{"stepalpha", "stepalpha-codex", "stepalpha-codex-2"} {
		got := restartOpenSteps(project)
		if len(got) != 1 || got[0].Project != project || got[0].Text != "Alpha owner step" {
			t.Fatalf("steps for %q = %+v", project, got)
		}
	}
	if got := restartOpenSteps("stepalpha-unregistered"); len(got) != 0 {
		t.Fatalf("unregistered prefix selected another project's steps: %+v", got)
	}
}
