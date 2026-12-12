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
	"errors"
	"time"

	"github.com/CommandemAI/commandem/internal/match"
	"github.com/CommandemAI/commandem/internal/registry"
)

// Result is a single check outcome. Matches beacon's per-check schema
// and what the commandem check script (internal) emits.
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
// process exited nonzero or has no Results (an empty array cannot pass).
func (r *Report) AllOK() bool {
	if r.ExitCode != 0 || len(r.Results) == 0 {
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

// MatchConfig resolves a pattern against the registry using
// match.Match: exact (case-sensitive) -> unique prefix
// (case-insensitive) -> unique substring (case-insensitive). Returns
// nil + a human-readable error on no-match / ambiguity.
func MatchConfig(pattern string, configs []registry.ProjectConfig) (*registry.ProjectConfig, error) {
	if len(configs) == 0 {
		return nil, errors.New("no projects in commandem registry")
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
