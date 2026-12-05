//go:build darwin || linux

package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/CommandemAI/commandem/internal/clitracking"
)

const (
	cliUpdateProcessTimeout         = 10 * time.Minute
	cliUpdateProcessOutputLimit     = 1 << 20
	cliUpdateGroupObservationWindow = 100 * time.Millisecond
)

type cliUpdateDiscardOutput struct {
	mu       sync.Mutex
	total    int
	overflow bool
	cancel   context.CancelFunc
}

func (output *cliUpdateDiscardOutput) Write(data []byte) (int, error) {
	output.mu.Lock()
	defer output.mu.Unlock()
	if output.overflow || len(data) > cliUpdateProcessOutputLimit-output.total {
		output.overflow = true
		output.cancel()
		return 0, errors.New("update output limit")
	}
	output.total += len(data)
	return len(data), nil
}

// runCLIUpdateProcess executes only the planner's exact argv, with no shell
// wrapper or raw diagnostics. Ownership/rollback admission belongs to its
// caller. The new process group is the only group this runner may signal;
// escaped descendants and unrelated/external vendor processes are not covered.
func runCLIUpdateProcess(ctx context.Context, agent string, argv []string) string {
	return runCLIUpdateProcessResult(ctx, agent, argv).Reason
}

func runCLIUpdateProcessResult(ctx context.Context, agent string, argv []string) cliUpdateProcessResult {
	return runCLIUpdateProcessResultWithProbe(ctx, agent, argv, func(pgid int) error { return syscall.Kill(-pgid, 0) })
}

func runCLIUpdateProcessWithProbe(ctx context.Context, agent string, argv []string, probe func(int) error) string {
	return runCLIUpdateProcessResultWithProbe(ctx, agent, argv, probe).Reason
}

func runCLIUpdateProcessResultWithProbe(ctx context.Context, agent string, argv []string, probe func(int) error) cliUpdateProcessResult {
	return runCLIProcess(ctx, agent, argv, probe, false)
}

func runSetupNPMProcess(ctx context.Context, agent string, argv []string) cliUpdateProcessResult {
	return runCLIProcess(ctx, agent, argv, func(pgid int) error { return syscall.Kill(-pgid, 0) }, true)
}

type npmStderr struct {
	bytes.Buffer
	clipped bool
}

func (w *npmStderr) Write(p []byte) (int, error) {
	const limit = 8192
	n := min(len(p), limit-w.Len())
	_, _ = w.Buffer.Write(p[:n])
	w.clipped = w.clipped || n < len(p)
	return len(p), nil
}

func runCLIProcess(ctx context.Context, agent string, argv []string, probe func(int) error, captureNPMError bool) cliUpdateProcessResult {
	target, known := clitracking.Lookup(agent)
	if ctx == nil || !known || target.ID != agent || target.Binary == "" || len(argv) == 0 || !filepath.IsAbs(argv[0]) || strings.ContainsRune(argv[0], '\x00') || probe == nil {
		return cliUpdateProcessResult{Reason: "update_invalid_command", ClosureVerified: true}
	}
	if ctx.Err() != nil {
		return cliUpdateProcessResult{Reason: "update_cancelled", ClosureVerified: true}
	}
	ctx, cancel := context.WithTimeout(ctx, cliUpdateProcessTimeout)
	defer cancel()
	output := &cliUpdateDiscardOutput{cancel: cancel}
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Env = cliProbeEnv(agent)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Stdout, cmd.Stderr = output, output
	var diagnostic npmStderr
	if captureNPMError {
		cmd.Stderr = io.MultiWriter(output, &diagnostic)
	}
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
		return cliUpdateProcessResult{Reason: "update_start_failed", ClosureVerified: true}
	}
	pgid := cmd.Process.Pid // Setpgid with Pgid zero assigns the child's PID.
	waitErr := cmd.Wait()
	group := observeCLIUpdateGroup(ctx, pgid, probe)
	// Cleanup gets its own bounded observation even after the run context has
	// expired. An initially retained/unknown group never becomes success merely
	// because this cleanup proves its original members now absent.
	closed := group == "absent"
	if !closed {
		_ = syscall.Kill(-pgid, syscall.SIGKILL)
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), cliUpdateGroupObservationWindow)
		closed = waitCLIUpdateGroupAbsent(cleanupCtx, pgid, probe)
		cleanupCancel()
	}
	result := cliUpdateProcessResult{PGID: pgid, ClosureVerified: closed}
	output.mu.Lock()
	overflow := output.overflow
	output.mu.Unlock()
	switch {
	case !closed:
		result.Reason = "update_process_group_unresolved"
	case overflow:
		result.Reason = "update_output_limit"
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		result.Reason = "update_timed_out"
	case ctx.Err() != nil:
		result.Reason = "update_cancelled"
	case waitErr != nil:
		result.Reason = "update_process_failed"
		detail := diagnostic.String()
		if diagnostic.clipped {
			if last := strings.LastIndexByte(detail, '\n'); last >= 0 {
				detail = detail[:last]
			} else {
				detail = ""
			}
		}
		result.Diagnostic = scrubSetupNPMError(detail)
	case group == "present":
		result.Reason = "update_process_group_present"
	case group != "absent":
		result.Reason = "update_process_group_unknown"
	}
	return result
}

// Unlike the initial observation, cleanup retries present as well as unknown
// only until its independent 100ms context expires. Only explicit ESRCH closes.
func waitCLIUpdateGroupAbsent(ctx context.Context, pgid int, probe func(int) error) bool {
	for {
		if errors.Is(probe(pgid), syscall.ESRCH) {
			return true
		}
		if ctx.Err() != nil {
			return false
		}
		timer := time.NewTimer(5 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return false
		case <-timer.C:
		}
	}
}

// Only unknown observations are retried, within both the active context and
// a 100ms ceiling. Present is not an eventual-success polling condition.
func observeCLIUpdateGroup(ctx context.Context, pgid int, probe func(int) error) string {
	deadline := time.Now().Add(cliUpdateGroupObservationWindow)
	for {
		err := probe(pgid)
		if errors.Is(err, syscall.ESRCH) {
			return "absent"
		}
		if err == nil {
			return "present"
		}
		if ctx.Err() != nil || !time.Now().Before(deadline) {
			return "unknown"
		}
		delay := 5 * time.Millisecond
		if remaining := time.Until(deadline); remaining < delay {
			delay = remaining
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return "unknown"
		case <-timer.C:
		}
	}
}

var _ io.Writer = (*cliUpdateDiscardOutput)(nil)
