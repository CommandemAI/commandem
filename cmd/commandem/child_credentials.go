package main

import (
	"context"
	"fmt"
	"os"

	"github.com/Scarcrux/commandem/internal/agents"
	"github.com/Scarcrux/commandem/internal/credentialroute"
	"github.com/Scarcrux/commandem/internal/registry"
)

func withProjectChildCredentials(ctx context.Context, cfg *registry.ProjectConfig, unattended bool, logf func(string, ...any)) context.Context {
	if len(cfg.Credentials.Env) == 0 {
		return ctx
	}
	report := func(reason string) {
		if logf != nil {
			logf("Child credentials unavailable: %s", reason)
		} else {
			fmt.Fprintf(os.Stderr, "commandem: child credentials unavailable: %s\n", reason)
		}
	}
	specs, err := credentialroute.ParseEnvList(cfg.Credentials.Env)
	if err != nil {
		report("credential_environment_invalid")
		return ctx
	}
	return agents.WithChildCredentials(ctx, cfg.Name, cfg.WorkingDir, specs, unattended, report)
}
