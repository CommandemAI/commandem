// Package project defines the shared cross-source view of a project.
// Sources (beacon, git, gh, ...) each contribute their own fields.
// Merging happens by working_dir.
package project

import "time"

// Project is the polaris-typed view of a project, populated by one or
// more sources keyed by working_dir. Beacon-side fields are populated
// by the beacon source. Augmentation sources (git, gh, ...) fill their
// respective pointer fields when they have something to add.
type Project struct {
	// --- beacon-sourced fields (top-level for legacy reasons; beacon
	// is the canonical project lister and these fields existed before
	// the multi-source extraction) ---
	Name           string        `json:"name"`
	WorkingDir     string        `json:"working_dir"`
	IsPeriodic     bool          `json:"is_periodic"`
	CheckOK        *bool         `json:"check_ok"`
	CheckResults   []CheckResult `json:"check_results"`
	Error          string        `json:"error"`
	RunningPID     *int          `json:"running_pid"`
	RunningElapsed string        `json:"running_elapsed"`
	ProgressDone   *int          `json:"progress_done"`
	ProgressTotal  *int          `json:"progress_total"`
	LastCompletion string        `json:"last_completion"`
	// LogGlob mirrors the manifest's log_glob (relative to working_dir).
	// `polaris log` falls back to this when LastCompletion is empty so
	// long-running projects can still tail their freshest log even
	// before the first completed run trips completion_marker.
	LogGlob string `json:"log_glob,omitempty"`

	// --- augmentation source data (nil when unavailable) ---
	Git    *GitStatus    `json:"git,omitempty"`
	GH     *GHStatus     `json:"gh,omitempty"`
	Claude *ClaudeStatus `json:"claude,omitempty"`
	Agent  *AgentStatus  `json:"agent,omitempty"`

	// Monitor holds uptime monitoring state when the project has a
	// health_url configured. Populated by merging persisted monitor
	// state in fetchSnapshot; nil when monitoring is not configured.
	Monitor *MonitorInfo `json:"monitor,omitempty"`

	// VSCodeOpen: this project's working_dir is currently open as a
	// VS Code window (internal/sources/vscode). One input to
	// rules.Focus. omitempty keeps the snapshot/JSON unchanged when
	// false - additive and backward-compatible.
	VSCodeOpen bool `json:"vscode_open,omitempty"`
}

// MonitorInfo is the per-project uptime monitoring state surfaced in
// the status view. Populated from the persisted monitor.json state
// when the project declares a health_url. ConsecutiveDown is the
// count of consecutive failures; attention rules can key on it to
// promote a persistently-down service to the attention bucket.
type MonitorInfo struct {
	URL             string `json:"url"`
	Status          string `json:"status"` // "up", "down", "unknown"
	Latency         int64  `json:"latency_ms,omitempty"`
	LastChecked     string `json:"last_checked,omitempty"`
	ConsecutiveDown int    `json:"consecutive_down,omitempty"`
}

type CheckResult struct {
	Name string `json:"name"`
	OK   bool   `json:"ok"`
}

// GitStatus is the per-project view contributed by the git source.
type GitStatus struct {
	Branch    string    `json:"branch"`
	Dirty     bool      `json:"dirty"`
	Ahead     int       `json:"ahead"`
	Behind    int       `json:"behind"`
	FetchedAt time.Time `json:"fetched_at"`
}

// ClaudeStatus is the per-project view contributed by the claude
// source: a cheap STAT-ONLY summary (SessionCount = number of
// transcript files; LastActivity = newest transcript's mtime). It
// deliberately does NOT parse transcripts — titles / per-session
// listing / transcript viewing live behind `polaris sessions`, so
// `polaris status`'s fan-out stays sub-second.
type ClaudeStatus struct {
	SessionCount int       `json:"session_count"`
	LastActivity time.Time `json:"last_activity"`
	// WaitingInput is true when a live `polaris chat` session has
	// finished Claude's turn and is waiting for the user to type.
	// Populated from agents.State.WaitingInput during snapshot merge.
	WaitingInput bool `json:"waiting_input,omitempty"`
}

// AgentStatus is the per-project view of a phase-15b headless Claude
// agent task. Phase is a plain string ("planned"|"executed"|"failed")
// so this leaf type needn't import internal/agents. A "planned" task
// is awaiting `polaris approve` — actionable, so it elevates the
// project to the attention bucket.
type AgentStatus struct {
	Task      string    `json:"task"`
	Phase     string    `json:"phase"`
	UpdatedAt time.Time `json:"updated_at"`
	// RunID is set when this status comes from a runtime AgentRun
	// (phase 15b), enabling `polaris approve --run <id>` from the
	// menubar. Empty for the legacy synchronous `ask` State path.
	RunID string `json:"run_id,omitempty"`
}

// GHStatus is the per-project view contributed by the gh (GitHub) source.
// OpenPRs counts open PRs in the repo (any author); MyOpenPRs counts PRs
// authored by the current user; AwaitingMyReview counts PRs where the
// current user is requested as a reviewer.
type GHStatus struct {
	OpenPRs          int       `json:"open_prs"`
	MyOpenPRs        int       `json:"my_open_prs"`
	AwaitingMyReview int       `json:"awaiting_my_review"`
	FetchedAt        time.Time `json:"fetched_at"`
}
