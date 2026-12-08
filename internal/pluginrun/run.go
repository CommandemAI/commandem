package pluginrun

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"time"
)

// killGrace is how long the group gets between SIGTERM and SIGKILL.
const killGrace = 1500 * time.Millisecond

// Result is the outcome of one contained run.
type Result struct {
	ExitCode int
	TimedOut bool
	Canceled bool
	// Reason is non-empty when the run counts as a failure.
	Reason string
}

// Failed reports whether the run counts toward the failure streak.
func (r Result) Failed() bool { return r.Reason != "" }

// Run starts cmd in its own process group and waits for it. When ctx ends or
// timeout elapses, the whole group is terminated (SIGTERM, then SIGKILL), so
// grandchildren die with the plugin and a caller never hangs on inherited
// pipes. A timeout of 0 means no limit beyond ctx.
func Run(ctx context.Context, cmd *exec.Cmd, timeout time.Duration) Result {
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	if restore := setGroup(cmd); restore != nil {
		defer restore()
	}
	// Bound the wait on stdout/stderr copy goroutines in case a stray
	// descendant escaped the group and still holds the pipes.
	cmd.WaitDelay = killGrace
	if err := cmd.Start(); err != nil {
		return Result{ExitCode: 1, Reason: "failed to start: " + err.Error()}
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	var err error
	select {
	case err = <-done:
		if ctx.Err() == nil {
			return classify(err, false, false, timeout)
		}
		// The leader can exit at the same time the deadline expires.
		signalGroup(cmd, true)
	case <-ctx.Done():
		signalGroup(cmd, false)
		t := time.NewTimer(killGrace)
		select {
		case err = <-done:
		case <-t.C:
			signalGroup(cmd, true)
			err = <-done
		}
		t.Stop()
		// Sweep stragglers that ignored SIGTERM after the leader exited.
		signalGroup(cmd, true)
	}
	timedOut := errors.Is(ctx.Err(), context.DeadlineExceeded)
	return classify(err, timedOut, !timedOut, timeout)
}

func classify(err error, timedOut, canceled bool, timeout time.Duration) Result {
	switch {
	case timedOut:
		return Result{ExitCode: 124, TimedOut: true, Reason: fmt.Sprintf("timed out after %s", timeout)}
	case canceled:
		return Result{ExitCode: 130, Canceled: true, Reason: "canceled"}
	case err == nil:
		return Result{}
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		code := ee.ExitCode()
		if code < 0 {
			code = 1
			return Result{ExitCode: code, Reason: "killed by signal: " + ee.Error()}
		}
		return Result{ExitCode: code, Reason: fmt.Sprintf("exited %d", code)}
	}
	return Result{ExitCode: 1, Reason: err.Error()}
}
