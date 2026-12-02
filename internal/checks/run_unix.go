//go:build !windows

package checks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/strutil"
)

// Run executes the project's check_command via `/bin/sh -c` (so users
// can use shell features in their command). Working dir is the
// project's working_dir. Exit code is preserved. Environmental
// errors and interruptions return no report; completed check failures
// surface via Result.OK and ExitCode.
// A per-check timeout (DefaultCheckTimeout) prevents a hanging
// check_command from blocking the scheduler slot indefinitely.
func Run(ctx context.Context, cfg registry.ProjectConfig) (*Report, error) {
	if cfg.CheckCommand == "" {
		return nil, errors.New("project has no check_command (not a periodic project)")
	}
	timeout := DefaultCheckTimeout
	checkCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	started := time.Now()
	cmd := exec.CommandContext(checkCtx, "/bin/sh", "-c", cfg.CheckCommand)
	cmd.Dir = cfg.WorkingDir
	// Run the check in its own process group so a hung GRANDCHILD (a
	// process the check_command backgrounds) gets killed too, not just
	// the direct /bin/sh. CommandContext's default cancel SIGKILLs only
	// the shell; a surviving grandchild holding the inherited stdout pipe
	// would keep cmd.Output()'s Wait blocked forever, wedging the
	// scheduler slot and -- once all slots wedge -- blocking daemon
	// SIGTERM shutdown entirely.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		// Negative pid targets the whole group (Setpgid makes the child
		// the leader, so pgid == its pid). ESRCH = already gone.
		if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL); err != nil && err != syscall.ESRCH {
			return err
		}
		return nil
	}
	// Backstop: bound Wait even if the group kill misses something.
	cmd.WaitDelay = checkWaitDelay

	out, runErr := cmd.Output()
	duration := time.Since(started)

	if runErr != nil && ctx.Err() != nil {
		return nil, fmt.Errorf("%w: %w", errCheckInterrupted, ctx.Err())
	}
	timedOut := runErr != nil && errors.Is(checkCtx.Err(), context.DeadlineExceeded)
	exitCode := 0
	var stderr string
	var exitErr *exec.ExitError
	if errors.As(runErr, &exitErr) {
		exitCode = exitErr.ExitCode()
		stderr = string(exitErr.Stderr)
		if exitCode == -1 && !timedOut {
			return nil, fmt.Errorf("%w: %v", errCheckInterrupted, exitErr)
		}
	} else if timedOut {
		exitCode = -1
	} else if runErr != nil {
		return nil, runErr
	}

	report := &Report{
		ProjectName:  cfg.Name,
		CheckCommand: cfg.CheckCommand,
		WorkingDir:   cfg.WorkingDir,
		ExitCode:     exitCode,
		DurationMS:   duration.Milliseconds(),
		StartedAt:    started.UTC(),
	}

	trimmed := strings.TrimSpace(string(out))
	if !timedOut && strings.HasPrefix(trimmed, "[") {
		var results []Result
		if err := json.Unmarshal([]byte(trimmed), &results); err == nil && len(results) > 0 {
			report.Results = results
			return report, nil
		}
	}

	// Fallback: synthesize one Result from raw output (matches beacon's
	// behavior for check_commands that don't emit per-check JSON).
	msg := strings.TrimSpace(string(out))
	if msg == "" {
		msg = strings.TrimSpace(stderr)
	}
	if timedOut {
		msg = fmt.Sprintf("timed out after %s", timeout)
	} else if msg == "" && exitCode != 0 {
		msg = fmt.Sprintf("exited with code %d", exitCode)
	}
	if len(msg) > 400 {
		msg = strutil.Ellipsis(msg, 400)
	}
	report.Results = []Result{{
		Name: "check",
		OK:   exitCode == 0,
		Msg:  msg,
	}}
	if trimmed != "" {
		report.RawOutput = trimmed
	}
	return report, nil
}
