package contract

// ProjectCheck is one named check_command result shown on a project's
// detail screen. Relocated verbatim from cmd/commandem/web.go's
// webCheckJSON.
type ProjectCheck struct {
	Name string `json:"name"`
	OK   bool   `json:"ok"`
}

// ProjectDetail is the body of GET /api/project: one project's git/check
// state for its detail screen. Relocated verbatim from
// cmd/commandem/web.go's webProjectDetailJSON.
type ProjectDetail struct {
	Name       string         `json:"name"`
	WorkingDir string         `json:"working_dir"`
	Bucket     string         `json:"bucket"`
	Summary    string         `json:"summary"`
	Suggest    string         `json:"suggest"`
	GitBranch  string         `json:"git_branch,omitempty"`
	GitDirty   bool           `json:"git_dirty"`
	GitAhead   int            `json:"git_ahead"`
	GitBehind  int            `json:"git_behind"`
	Checks     []ProjectCheck `json:"checks"`
}
