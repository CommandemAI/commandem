package agents

import (
	"context"
	"os/exec"
	"testing"
)

func TestSpawnObserverSeesCommandBeforeStart(t *testing.T) {
	var got []SpawnInfo
	ctx := WithSpawnObserver(context.Background(), func(i SpawnInfo) { got = append(got, i) })
	cmd := exec.Command("/bin/echo", "hello")
	cmd.Env = []string{"CODEX_HOME=/acct/one"}
	cmd.Dir = "/work"
	applyRunID(cmd, ctx)
	if len(got) != 1 {
		t.Fatalf("observer calls = %d, want 1", len(got))
	}
	if got[0].Path != cmd.Path || len(got[0].Args) != 2 || got[0].Args[1] != "hello" || got[0].Dir != "/work" {
		t.Fatalf("observed %+v", got[0])
	}
	if len(got[0].Env) != 1 || got[0].Env[0] != "CODEX_HOME=/acct/one" {
		t.Fatalf("observed env %v", got[0].Env)
	}
	// The observation is a copy: mutating it cannot change the command.
	got[0].Args[1] = "changed"
	if cmd.Args[1] != "hello" {
		t.Fatalf("observer mutated the command argv: %v", cmd.Args)
	}
}

func TestSpawnObserverExpandsInheritedEnvironment(t *testing.T) {
	t.Setenv("DOCTOR_LIVE_PROBE", "inherited")
	var got SpawnInfo
	ctx := WithSpawnObserver(context.Background(), func(i SpawnInfo) { got = i })
	cmd := exec.Command("/bin/echo")
	applyRunID(cmd, ctx)
	found := false
	for _, e := range got.Env {
		if e == "DOCTOR_LIVE_PROBE=inherited" {
			found = true
		}
	}
	if !found {
		t.Fatalf("a nil command Env must be reported as the process environment; got %d entries", len(got.Env))
	}
	if cmd.Env != nil {
		t.Fatalf("observing must not rewrite the command environment")
	}
}

func TestSpawnObserverLeavesCredentialValuesOutOfEvidence(t *testing.T) {
	var got SpawnInfo
	ctx := WithSpawnObserver(t.Context(), func(i SpawnInfo) { got = i })
	cmd := exec.Command("/bin/echo")
	cmd.Env = []string{"COPILOT_HOME=/acct/work", "COPILOT_GITHUB_TOKEN=" + copilotCredentialCanary}
	applyRunID(cmd, ctx)
	if len(got.Env) != 2 || got.Env[0] != "COPILOT_HOME=/acct/work" || got.Env[1] != "COPILOT_GITHUB_TOKEN=[redacted]" {
		t.Fatal("Copilot spawn evidence must record the credential name without its value")
	}
	if cmd.Env[1] != "COPILOT_GITHUB_TOKEN="+copilotCredentialCanary {
		t.Fatal("redacting evidence must preserve the actual child environment")
	}
}

func TestSpawnObserverCancelStopsStart(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ctx = WithSpawnObserver(ctx, func(SpawnInfo) { cancel() })
	cmd := exec.CommandContext(ctx, "/usr/bin/false")
	applyRunID(cmd, ctx)
	if err := cmd.Start(); err == nil {
		_ = cmd.Wait()
		t.Fatal("a command whose context was cancelled in the observer must not start")
	}
}

func TestApplyRunIDWithoutObserverIsUnchanged(t *testing.T) {
	cmd := exec.Command("/bin/echo")
	applyRunID(cmd, context.Background())
	if cmd.Env != nil {
		t.Fatalf("no run id, no privacy, no observer: env must stay nil, got %v", cmd.Env)
	}
}
