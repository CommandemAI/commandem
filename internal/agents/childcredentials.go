package agents

import (
	"context"
	"os/exec"
	"slices"
	"strings"

	"github.com/CommandemAI/commandem/internal/childenv"
	"github.com/CommandemAI/commandem/internal/credentialroute"
)

type childCredentialKey struct{}

type childCredentialBinding struct {
	request credentialroute.ChildRequest
	report  func(string)
}

// WithChildCredentials binds credential names and project authority to a
// launch context. Credential values are resolved only at child process start.
func WithChildCredentials(ctx context.Context, project, root string, specs []credentialroute.ChildEnvSpec, unattended bool, report func(string)) context.Context {
	if len(specs) == 0 {
		return ctx
	}
	return context.WithValue(ctx, childCredentialKey{}, childCredentialBinding{
		request: credentialroute.ChildRequest{Project: project, Root: root, Specs: slices.Clone(specs), Unattended: unattended},
		report:  report,
	})
}

func childCredentialsBound(ctx context.Context) bool {
	_, ok := ctx.Value(childCredentialKey{}).(childCredentialBinding)
	return ok
}

func prepareProviderChild(ctx context.Context, cmd *exec.Cmd, agent string, unattended bool) {
	defer func() { cmd.Env = childenv.WithoutChatLauncherControls(cmd.Environ()) }()

	cmd.Env = childenv.WithCommandemPath(cmd.Environ())
	binding, ok := ctx.Value(childCredentialKey{}).(childCredentialBinding)
	if !ok {
		return
	}
	req := binding.request
	req.Agent = agent
	req.RunID = RunIDFrom(ctx)
	env := cmd.Environ()
	req.Unattended = req.Unattended || unattended ||
		slices.Contains(env, "COMMANDEM_AGENT_RUN=1") || slices.Contains(env, "COMMANDEM_PLUGIN=1")
	if reason := resolveChildCredentialEnv(ctx, cmd, credentialroute.Default(), req); reason != "" && binding.report != nil {
		binding.report(reason)
	}
}

func resolveChildCredentialEnv(ctx context.Context, cmd *exec.Cmd, store credentialroute.Store, req credentialroute.ChildRequest) string {
	pairs, accesses, err := store.ResolveForChild(ctx, req)
	// Invalid specifications have no authority to change process settings.
	// The manifest parser normally catches these before binding the request.
	if err != nil && len(accesses) == 0 {
		return "credential_environment_invalid"
	}
	destinations := make(map[string]bool, len(req.Specs))
	for _, spec := range req.Specs {
		name := spec.Env
		if name == "" {
			name = credentialroute.EnvName(spec.Name)
		}
		destinations[name] = true
	}
	// Even on refusal a managed destination must never fall back to an
	// inherited value. Copy the environment before editing it.
	env := cmd.Environ()
	cmd.Env = slices.DeleteFunc(env, func(pair string) bool {
		name, _, _ := strings.Cut(pair, "=")
		return destinations[name]
	})
	if err != nil {
		if reason := accesses[len(accesses)-1].Reason; reason != "" {
			return reason
		}
		return "credential_unavailable"
	}
	for _, pair := range pairs {
		if strings.ContainsRune(pair, 0) {
			return "credential_environment_invalid"
		}
	}
	cmd.Env = append(cmd.Env, pairs...)
	return ""
}
