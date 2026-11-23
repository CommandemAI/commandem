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

type privacyKey struct{}

// WithPrivacy returns ctx carrying the privacy decision (standard, incognito,
// strict, unknown) every provider child spawned under it should see as
// COMMANDEM_PRIVACY_MODE. Like the run id it rides the context, never
// os.Setenv: one web server process serves chats of different privacy at once.
func WithPrivacy(ctx context.Context, mode string) context.Context {
	if strings.TrimSpace(mode) == "" {
		return ctx
	}
	return context.WithValue(ctx, privacyKey{}, mode)
}

// PrivacyFrom returns the privacy carried by ctx, or "".
func PrivacyFrom(ctx context.Context) string {
	m, _ := ctx.Value(privacyKey{}).(string)
	return m
}

// ChatPrivacy is the privacy of a chat launch from the options the privacy
// gate itself uses (the CLI flags and env, or the web and iOS per-request
// fields, all end up in ChatOpts). An unrecognised mode is unknown, never
// silently standard.
func ChatPrivacy(opts ChatOpts) string {
	switch strings.ToLower(strings.TrimSpace(opts.PrivacyMode)) {
	case PrivacyStrict:
		return PrivacyStrict
	case PrivacyIncognito:
		return PrivacyIncognito
	case "", PrivacyStandard:
		if opts.Incognito {
			return PrivacyIncognito
		}
		return PrivacyStandard
	}
	return PrivacyUnknown
}

// WithRun carries both the run id and the run's recorded privacy, so a child
// commandem (a tool call inside the run) creates its runs with the same
// privacy.
func WithRun(ctx context.Context, runID, privacy string) context.Context {
	return WithPrivacy(WithRunID(ctx, runID), privacy)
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
	id, privacy := RunIDFrom(ctx), PrivacyFrom(ctx)
	if id == "" && privacy == "" {
		return env
	}
	if env == nil {
		env = os.Environ()
	}
	out := make([]string, 0, len(env)+2)
	for _, e := range env {
		if id != "" && strings.HasPrefix(e, RunIDEnv+"=") {
			continue
		}
		if privacy != "" && strings.HasPrefix(e, PrivacyEnv+"=") {
			continue
		}
		out = append(out, e)
	}
	if id != "" {
		out = append(out, RunIDEnv+"="+id)
	}
	if privacy != "" {
		out = append(out, PrivacyEnv+"="+privacy)
	}
	return out
}

// applyRunID sets the run id on a provider child's environment. Every
// provider child passes through here after its builder has chosen the account
// root, so it is also where a caller-supplied SpawnObserver sees the command.
func applyRunID(cmd *exec.Cmd, ctx context.Context) {
	cmd.Env = withRunIDEnv(cmd.Env, ctx)
	observeSpawn(cmd, ctx)
}

// SpawnInfo is what a provider turn command carries at the moment it is about
// to start: the executable, argv and the environment the child would receive
// (a nil Env on the command means the child inherits the process environment,
// reported here already expanded).
type SpawnInfo struct {
	Path string
	Args []string
	Env  []string
	Dir  string
}

type spawnObserverKey struct{}

// WithSpawnObserver registers fn to be called with every provider child
// command built under ctx, immediately before it starts. It is read-only
// evidence for `doctor --live` (which account root a turn really carries);
// fn must not retain or mutate the command. Cancelling ctx from inside fn
// stops the start (exec refuses to start a command whose context is done),
// which is how a dry run learns the argv without spawning anything.
func WithSpawnObserver(ctx context.Context, fn func(SpawnInfo)) context.Context {
	if fn == nil {
		return ctx
	}
	return context.WithValue(ctx, spawnObserverKey{}, fn)
}

func observeSpawn(cmd *exec.Cmd, ctx context.Context) {
	fn, _ := ctx.Value(spawnObserverKey{}).(func(SpawnInfo))
	if fn == nil || cmd == nil {
		return
	}
	env := cmd.Env
	if env == nil {
		env = os.Environ()
	}
	evidenceEnv := append([]string(nil), env...)
	for i, entry := range evidenceEnv {
		name, value, _ := strings.Cut(entry, "=")
		if name == "COPILOT_GITHUB_TOKEN" && value != "" {
			evidenceEnv[i] = name + "=[redacted]"
		}
	}
	fn(SpawnInfo{
		Path: cmd.Path,
		Args: append([]string(nil), cmd.Args...),
		Env:  evidenceEnv,
		Dir:  cmd.Dir,
	})
}
