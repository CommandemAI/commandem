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
	"time"

	"github.com/example-org/private-repo/internal/registry"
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
// the project config does not specify a custom check_timeout.
const DefaultCheckTimeout = 5 * time.Minute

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
		msg = msg[:400] + "..."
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

// MatchConfig resolves a pattern against the registry, mirroring
// matchProject in main.go: exact (case-sensitive) → unique prefix
// (case-insensitive) → unique substring (case-insensitive). Returns
// nil + a human-readable error on no-match / ambiguity.
func MatchConfig(pattern string, configs []registry.ProjectConfig) (*registry.ProjectConfig, error) {
	if len(configs) == 0 {
		return nil, errors.New("no projects in polaris registry")
	}

	for i := range configs {
		if configs[i].Name == pattern {
			return &configs[i], nil
		}
	}

	lower := strings.ToLower(pattern)

	var prefix []*registry.ProjectConfig
	for i := range configs {
		if strings.HasPrefix(strings.ToLower(configs[i].Name), lower) {
			prefix = append(prefix, &configs[i])
		}
	}
	if len(prefix) == 1 {
		return prefix[0], nil
	}
	if len(prefix) > 1 {
		return nil, ambiguousErr(pattern, "prefix", prefix)
	}

	var substr []*registry.ProjectConfig
	for i := range configs {
		if strings.Contains(strings.ToLower(configs[i].Name), lower) {
			substr = append(substr, &configs[i])
		}
	}
	if len(substr) == 1 {
		return substr[0], nil
	}
	if len(substr) > 1 {
		return nil, ambiguousErr(pattern, "substring", substr)
	}

	return nil, errors.New("no project matches '" + pattern + "'")
}

func ambiguousErr(pattern, kind string, matches []*registry.ProjectConfig) error {
	names := make([]string, len(matches))
	for i, m := range matches {
		names[i] = m.Name
	}
	return errors.New("pattern '" + pattern + "' matches multiple by " + kind + ": " +
		strings.Join(names, ", "))
}
