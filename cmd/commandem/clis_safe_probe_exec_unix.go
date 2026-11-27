//go:build darwin || linux

package main

import (
	"context"
	"io"
	"os/exec"
	"syscall"
	"time"
)

// killProbeGroup signals a probe's process group. A variable so a test can
// observe the state of the leader at the moment of the kill.
var killProbeGroup = func(pgid int) {
	if pgid > 1 { // never signal pid 0 (our own group) or 1
		_ = syscall.Kill(-pgid, syscall.SIGKILL)
	}
}

// execCLIProbe runs one version/help probe in its own process group and kills
// the whole group when the probe ends, however it ends. A vendor CLI can fork a
// helper (a package extractor, a cache refresh, a telemetry sender) and exit, or
// be cancelled by the timeout while the helper keeps running; with only the
// direct child killed, that helper kept writing into the caller's HOME after
// `commandem` itself had exited. A command must not outlive itself silently, so
// a probe leaves no process behind. A helper that deliberately starts its own
// session (setsid) is outside the group and outside this guarantee.
//
// The kill always happens BEFORE the leader is reaped. Once reaped, an empty
// group's id (the leader's pid) is free to be reused, and kill(-pgid) would then
// hit an unrelated process group; while the leader is an unreaped zombie, the
// pid and the group id cannot be reused. So the exit is observed without
// reaping (waitProbeLeaderExit), the group is killed, and only then does
// cmd.Wait reap the leader and drain the pipes. exec.CommandContext is not used
// because its cancel watcher could signal the group after the reap.
func execCLIProbe(ctx context.Context, command cliProbeCommand, stdout, stderr io.Writer) error {
	cmd := exec.Command(command.Binary, command.Args...)
	cmd.Env = command.Env
	cmd.Stdout, cmd.Stderr = stdout, stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = 100 * time.Millisecond
	if err := cmd.Start(); err != nil {
		return err
	}
	pgid := cmd.Process.Pid // Setpgid with Pgid zero makes the child its own group leader.
	exited := make(chan struct{})
	go func() {
		waitProbeLeaderExit(pgid) // returns once the leader exited; it is NOT reaped
		close(exited)
	}()
	var ctxErr error
	select {
	case <-exited:
	case <-ctx.Done():
		ctxErr = ctx.Err()
		killProbeGroup(pgid) // the leader is still unreaped here
		<-exited
	}
	killProbeGroup(pgid) // stragglers of a normal exit; the leader is still unreaped
	err := cmd.Wait()    // reap the leader and drain the pipes
	if ctxErr != nil {
		return ctxErr
	}
	return err
}
