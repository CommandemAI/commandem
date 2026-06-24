// Package checks runs a project's check_command on demand and returns
// a structured Report. This is phase 11b's foundation — on-demand
// execution today; the periodic scheduler that turns this into a
// background loop lands later.
//
// Output convention matches beacon's: when check_command's stdout is a
// JSON array of {name, ok, msg}, the array is the per-check breakdown.
// Otherwise the whole output becomes one synthesized Result, with
// OK = (exit code == 0).
package checks

import (
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"github.com/example-org/private-repo/internal/match"
	"github.com/example-org/private-repo/internal/registry"
	"github.com/example-org/private-repo/internal/strutil"
)

// Result is a single check outcome. Matches beacon's per-check schema
// and what scripts/polaris_check.sh emits.
type Result struct {
	Name string `json:"name"`
	OK   bool   `json:"ok"`
	Msg  string `json:"msg,omitempty"`
}

// Report is the full outcome of running a project's check_command.
type Report struct {
	ProjectName  string    `json:"project"`
	CheckCommand string    `json:"check_command"`
	WorkingDir   string    `json:"working_dir"`
	Results      []Result  `json:"results"`
	ExitCode     int       `json:"exit_code"`
	DurationMS   int64     `json:"duration_ms"`
	StartedAt    time.Time `json:"started_at"`
	RawOutput    string    `json:"raw_output,omitempty"` // set only when parse falls back
}

// AllOK reports whether every Result in the report is OK. False if the
// report has no Results (defensively — an empty array shouldn't pass).
func (r *Report) AllOK() bool {
	if len(r.Results) == 0 {
		return false
	}
	for _, res := range r.Results {
		if !res.OK {
			return false
		}
	}
	return true
}

// DefaultCheckTimeout is the per-check execution timeout applied when
// the project config does not specify a custom check_timeout. A var (not
// const) only so a test can shrink it to exercise the hung-check path.
var DefaultCheckTimeout = 5 * time.Minute

// checkWaitDelay bounds how long cmd.Wait blocks AFTER the timeout fires
// before force-closing the inherited pipes. Without it, a grandchild
// that the check_command backgrounded keeps the stdout pipe open and
// cmd.Output()'s Wait never returns (the documented Go stdlib gotcha).
const checkWaitDelay = 10 * time.Second

// Run executes the project's check_command via `/bin/sh -c` (so users
// can use shell features in their command). Working dir is the
// project's working_dir. Exit code is preserved; the error return is
// reserved for environmental failures (couldn't fork, etc.), not
// check-failed states -- those surface via Result.OK and ExitCode.
// A per-check timeout (DefaultCheckTimeout) prevents a hanging
// check_command from blocking the scheduler slot indefinitely.
func Run(ctx context.Context, cfg registry.ProjectConfig) (*Report, error) {
	if cfg.CheckCommand == "" {
		return nil, errors.New("project has no check_command (not a periodic project)")
	}
	checkCtx, cancel := context.WithTimeout(ctx, DefaultCheckTimeout)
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

	exitCode := 0
	var stderr string
	var exitErr *exec.ExitError
	if errors.As(runErr, &exitErr) {
		exitCode = exitErr.ExitCode()
		stderr = string(exitErr.Stderr)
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
	if strings.HasPrefix(trimmed, "[") {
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
	if len(msg) > 400 {
		msg = strutil.Ellipsis(msg, 400)
	}
	report.Results = []Result{{
		Name: "(stdout)",
		OK:   exitCode == 0,
		Msg:  msg,
	}}
	if trimmed != "" {
		report.RawOutput = trimmed
	}
	return report, nil
}

// MatchConfig resolves a pattern against the registry using
// match.Match: exact (case-sensitive) -> unique prefix
// (case-insensitive) -> unique substring (case-insensitive). Returns
// nil + a human-readable error on no-match / ambiguity.
func MatchConfig(pattern string, configs []registry.ProjectConfig) (*registry.ProjectConfig, error) {
	if len(configs) == 0 {
		return nil, errors.New("no projects in polaris registry")
	}
	names := make([]string, len(configs))
	for i, c := range configs {
		names[i] = c.Name
	}
	idx, err := match.Match(pattern, names)
	if err != nil {
		return nil, err
	}
	return &configs[idx], nil
}
