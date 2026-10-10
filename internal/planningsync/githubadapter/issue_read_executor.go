package githubadapter

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"sync"
	"sync/atomic"
	"time"
)

const cliReadOutputLimit = 1 << 20
const cliReadTimeout = 30 * time.Second
const cliReadDrainTimeout = 2 * time.Second

// ErrCLIReadOutputTooLarge is transport uncertainty, not evidence that an
// exact remote resource was deleted or became inaccessible.
var ErrCLIReadOutputTooLarge = errors.New("Mission polling gh capture exceeded its output limit")

// ErrCLIReadCaptureIncomplete refuses an incomplete local capture without
// retaining an I/O cause or inventing remote deletion/access evidence.
var ErrCLIReadCaptureIncomplete = errors.New("Mission polling gh capture did not complete")

// ExecCLIReadCommandExecutor is separate from the shared mutation boundary.
type ExecCLIReadCommandExecutor struct{}

func (ExecCLIReadCommandExecutor) Run(ctx context.Context, command CLICommand) (CLICommandResult, error) {
	return runCLIReadCommand(ctx, command, cliReadTimeout, cliReadDrainTimeout)
}

// Each stream retains at most the reader's existing 1 MiB limit. Overflow
// cancels this read's child, and no partial capture escapes on any refusal.
// Explicit pipe draining is independent of status: Cmd.Wait can suppress its
// own ErrWaitDelay behind a nonzero exit. Neither policy kills descendants.
func runCLIReadCommand(ctx context.Context, command CLICommand, timeout, drainTimeout time.Duration) (CLICommandResult, error) {
	childCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var overflow atomic.Bool
	stdout := &cliReadCapture{overflow: &overflow, cancel: cancel}
	stderr := &cliReadCapture{overflow: &overflow, cancel: cancel}
	cmd := exec.CommandContext(childCtx, "gh", command.Args...)
	cmd.Stdin = bytes.NewReader(command.Stdin)
	outRead, outWrite, err := os.Pipe()
	if err != nil {
		return CLICommandResult{}, err
	}
	defer outRead.Close()
	defer outWrite.Close()
	errRead, errWrite, err := os.Pipe()
	if err != nil {
		return CLICommandResult{}, err
	}
	defer errRead.Close()
	defer errWrite.Close()
	cmd.Stdout, cmd.Stderr = outWrite, errWrite
	cmd.WaitDelay = drainTimeout
	if err := cmd.Start(); err != nil {
		return CLICommandResult{}, err
	}
	// Only the child retains the writing descriptors. Closing these parent
	// copies is necessary for EOF when the child (and inherited writers) exit.
	_ = outWrite.Close()
	_ = errWrite.Close()
	captured := make(chan error, 2)
	go func() { _, err := io.Copy(stdout, outRead); captured <- err }()
	go func() { _, err := io.Copy(stderr, errRead); captured <- err }()
	err = cmd.Wait()
	captureErr := waitCLIReadCapture(childCtx, captured, outRead, errRead, drainTimeout)
	// A caller cancellation is never resource-unavailable evidence. The cap's
	// own cancellation must retain its distinct meaning rather than appearing
	// as a generic failed final GET.
	if ctx.Err() != nil {
		return CLICommandResult{}, ctx.Err()
	}
	if overflow.Load() {
		return CLICommandResult{}, ErrCLIReadOutputTooLarge
	}
	if childCtx.Err() != nil {
		return CLICommandResult{}, childCtx.Err()
	}
	if errors.Is(err, exec.ErrWaitDelay) {
		return CLICommandResult{}, context.DeadlineExceeded
	}
	if captureErr != nil {
		if errors.Is(captureErr, context.DeadlineExceeded) || errors.Is(captureErr, context.Canceled) {
			return CLICommandResult{}, captureErr
		}
		return CLICommandResult{}, ErrCLIReadCaptureIncomplete
	}
	result := CLICommandResult{Stdout: stdout.snapshot(), Stderr: stderr.snapshot()}
	if err == nil {
		return result, nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		result.ExitCode = exitErr.ExitCode()
		return result, nil
	}
	return CLICommandResult{}, err
}

func waitCLIReadCapture(ctx context.Context, captured <-chan error, stdout, stderr *os.File, timeout time.Duration) error {
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	var firstErr error
	remaining := 2
	stop := func(err error) error {
		// Closing only our read descriptors releases both owned copy goroutines.
		// It does not signal or kill an inherited writer in another process.
		_ = stdout.Close()
		_ = stderr.Close()
		for remaining > 0 {
			<-captured
			remaining--
		}
		return err
	}
	for remaining > 0 {
		select {
		case err := <-captured:
			remaining--
			if firstErr == nil {
				firstErr = err
			}
		case <-ctx.Done():
			return stop(ctx.Err())
		case <-timer.C:
			return stop(context.DeadlineExceeded)
		}
	}
	return firstErr
}

type cliReadCapture struct {
	mu       sync.Mutex
	buffer   bytes.Buffer
	overflow *atomic.Bool
	cancel   context.CancelFunc
}

func (w *cliReadCapture) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	remaining := cliReadOutputLimit - w.buffer.Len()
	if len(p) > remaining {
		_, _ = w.buffer.Write(p[:remaining])
		w.overflow.Store(true)
		w.cancel()
		return remaining, ErrCLIReadOutputTooLarge
	}
	return w.buffer.Write(p)
}

func (w *cliReadCapture) snapshot() []byte {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]byte(nil), w.buffer.Bytes()...)
}
