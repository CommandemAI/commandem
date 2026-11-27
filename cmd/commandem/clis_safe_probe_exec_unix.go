//go:build darwin || linux

package main

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"syscall"
	"time"
)

// execCLIProbe runs one version/help probe in its own process group and kills
// the whole group when the probe ends, however it ends. A vendor CLI can fork a
// helper (a package extractor, a cache refresh, a telemetry sender) and exit, or
// be cancelled by the timeout while the helper keeps running; with only the
// direct child killed, that helper kept writing into the caller's HOME after
// `commandem` itself had exited. A command must not outlive itself silently, so
// a probe leaves no process behind. A helper that deliberately starts its own
// session (setsid) is outside the group and outside this guarantee.
func execCLIProbe(ctx context.Context, command cliProbeCommand, stdout, stderr io.Writer) error {
	cmd := exec.CommandContext(ctx, command.Binary, command.Args...)
	cmd.Env = command.Env
	cmd.Stdout, cmd.Stderr = stdout, stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = 100 * time.Millisecond
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return os.ErrProcessDone
		}
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	pgid := cmd.Process.Pid // Setpgid with Pgid zero makes the child its own group leader.
	err := cmd.Wait()
	_ = syscall.Kill(-pgid, syscall.SIGKILL) // stragglers; ESRCH when none remain
	return err
}
