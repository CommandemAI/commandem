package agents

import (
	"context"
	"os"
	"os/exec"
	"strings"
)

// The run id rides the context (the WithRunBudget pattern), never os.Setenv:
// one orchestrate or conduct process runs several workers at once, and a
// process-wide variable would hand every child the same id.
//
// COMMANDEM_RUN_ID is attribution, not authority. An agent can unset or change
// it, the same class as COMMANDEM_AGENT_RUN; it only lets a run that a child
// commandem creates record parent_run_id.

type runIDKey struct{}

// WithRunID returns ctx carrying the run id every provider child spawned under
// it should see as COMMANDEM_RUN_ID.
func WithRunID(ctx context.Context, id string) context.Context {
	if strings.TrimSpace(id) == "" {
		return ctx
	}
	return context.WithValue(ctx, runIDKey{}, id)
}

// RunIDFrom returns the run id carried by ctx, or "".
func RunIDFrom(ctx context.Context) string {
	id, _ := ctx.Value(runIDKey{}).(string)
	return id
}

// withRunIDEnv returns env with COMMANDEM_RUN_ID set from ctx, REPLACING any
// inherited value. With no id on ctx the inherited value is left alone, so a
// nested `commandem ask` inside a run still names its parent. A nil env means
// "inherit the process environment" and is expanded first.
func withRunIDEnv(env []string, ctx context.Context) []string {
	id := RunIDFrom(ctx)
	if id == "" {
		return env
	}
	if env == nil {
		env = os.Environ()
	}
	out := make([]string, 0, len(env)+1)
	for _, e := range env {
		if !strings.HasPrefix(e, RunIDEnv+"=") {
			out = append(out, e)
		}
	}
	return append(out, RunIDEnv+"="+id)
}

// applyRunID sets the run id on a provider child's environment.
func applyRunID(cmd *exec.Cmd, ctx context.Context) {
	cmd.Env = withRunIDEnv(cmd.Env, ctx)
}
