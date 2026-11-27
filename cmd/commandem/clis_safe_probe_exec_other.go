//go:build !(darwin || linux)

package main

import (
	"context"
	"io"
	"os/exec"
	"time"
)

// execCLIProbe on platforms without process groups kills only the direct child.
func execCLIProbe(ctx context.Context, command cliProbeCommand, stdout, stderr io.Writer) error {
	cmd := exec.CommandContext(ctx, command.Binary, command.Args...)
	cmd.Env = command.Env
	cmd.Stdout, cmd.Stderr = stdout, stderr
	cmd.WaitDelay = 100 * time.Millisecond
	return cmd.Run()
}
