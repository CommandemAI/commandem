// Package watermarkhook owns the optional, project-scoped Watermarks Remover
// adapter. Installing or binding files never enables it; activation is a
// separate explicit owner action, with runtime availability reported honestly.
package watermarkhook

// Status separates the stored mode from current runtime availability. Reading
// status must never install, execute, enable, or create support state.
type Status struct {
	SchemaVersion   int      `json:"schema_version"`
	ProjectRoot     string   `json:"project_root"`
	Mode            string   `json:"mode"`
	State           string   `json:"state"`
	Reason          string   `json:"reason,omitempty"`
	BundlePath      string   `json:"bundle_path,omitempty"`
	BundleSHA256    string   `json:"bundle_sha256,omitempty"`
	PythonPath      string   `json:"python_path,omitempty"`
	SupportedAgents []string `json:"supported_agents"`
	CoverageNote    string   `json:"coverage_note"`
}

// Result contains the bounded provider-hook streams and literal hook status.
// A finding is independent of whether the original file operation succeeded.
type Result struct {
	ExitCode int
	Stdout   string
	Stderr   string
}

const maxBackups = 20
