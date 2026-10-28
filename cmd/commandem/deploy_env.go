package main

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/registry"
)

// resolveEnvironment resolves --env against cfg's declared [[environment]]
// blocks (OWNER DECISION 2026-10-28: once ANY environment is declared,
// --env is REQUIRED on every deploy -- a bare `deploy` refuses and lists
// the declared names; there is no implicit "default" once any exist). A
// project with NO declared environments synthesizes one implicit
// "production" environment from its legacy top-level fields, so deploy's
// behavior is byte-identical to before --env existed.
func resolveEnvironment(cfg registry.ProjectConfig, name string) (registry.Environment, error) {
	name = strings.TrimSpace(name)
	if len(cfg.Environments) == 0 {
		if name != "" && !strings.EqualFold(name, "production") {
			return registry.Environment{}, fmt.Errorf(
				"%s declares no [[environment]] blocks -- only --env production (or no --env) applies",
				cfg.Name)
		}
		return implicitProductionEnvironment(cfg), nil
	}
	if name == "" {
		return registry.Environment{}, fmt.Errorf(
			"%s declares environments (%s); --env <name> is required",
			cfg.Name, strings.Join(registry.EnvironmentNames(cfg), ", "))
	}
	if env, ok := registry.FindEnvironment(cfg, name); ok {
		return env, nil
	}
	return registry.Environment{}, fmt.Errorf(
		"%s has no environment named %q; declared: %s",
		cfg.Name, name, strings.Join(registry.EnvironmentNames(cfg), ", "))
}

// implicitProductionEnvironment synthesizes the single "production"
// environment a project with no [[environment]] blocks has always had,
// from its legacy top-level fields.
func implicitProductionEnvironment(cfg registry.ProjectConfig) registry.Environment {
	return registry.Environment{
		Name:          "production",
		DeployCommand: cfg.DeployCommand,
		HealthURL:     cfg.HealthURL,
		Checks:        cfg.Checks,
	}
}

// resolveNamedEnvironment is the stricter sibling of resolveEnvironment for
// `--promote A->B`: promotion only makes sense between DECLARED
// environments (there is nothing to promote FROM/TO on a project with a
// single implicit environment), so this never synthesizes one.
func resolveNamedEnvironment(cfg registry.ProjectConfig, name string) (registry.Environment, error) {
	if len(cfg.Environments) == 0 {
		return registry.Environment{}, fmt.Errorf(
			"%s declares no [[environment]] blocks -- nothing to promote between", cfg.Name)
	}
	if env, ok := registry.FindEnvironment(cfg, name); ok {
		return env, nil
	}
	return registry.Environment{}, fmt.Errorf(
		"%s has no environment named %q; declared: %s",
		cfg.Name, name, strings.Join(registry.EnvironmentNames(cfg), ", "))
}

// gitRevParseHEAD returns the full commit SHA at HEAD in dir, or "" if git
// can't answer (mirrors gitDescribe's total-failure-is-empty-string shape).
func gitRevParseHEAD(dir string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "git", "-C", dir, "rev-parse", "HEAD").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// shortSHA returns the first 7 characters of a commit SHA for display (or
// the whole string if shorter), mirroring `git log --oneline`'s width.
func shortSHA(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}
