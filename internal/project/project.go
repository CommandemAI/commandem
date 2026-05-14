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

	// --- augmentation source data (nil when unavailable) ---
	Git *GitStatus `json:"git,omitempty"`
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
