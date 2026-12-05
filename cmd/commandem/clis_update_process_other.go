//go:build !darwin && !linux

package main

import "context"

func runCLIUpdateProcess(context.Context, string, []string) string {
	return "update_unsupported_platform"
}

func runCLIUpdateProcessResult(context.Context, string, []string) cliUpdateProcessResult {
	return cliUpdateProcessResult{Reason: "update_unsupported_platform", ClosureVerified: true}
}

func runSetupNPMProcess(ctx context.Context, agent string, argv []string) cliUpdateProcessResult {
	return runCLIUpdateProcessResult(ctx, agent, argv)
}
