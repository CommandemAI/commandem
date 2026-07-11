// Package registry loads commandem's project list from TOML files in the
// commandem config directory ($HOME/Library/Application Support/commandem/
// projects/). This is the sole project registry; the beacon source
// adapter was retired (2026-05). `commandem migrate` imports beacon's
// existing projects/ dir via a one-time file copy.
package registry

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"

	"github.com/BurntSushi/toml"

	"github.com/CommandemAI/commandem/internal/log"
	"github.com/CommandemAI/commandem/internal/project"
	"github.com/CommandemAI/commandem/internal/support"
)

// AttentionConfig holds user-configurable attention rules from the
// [attention] table in polaris.toml. All fields are optional; zero
// values mean "disabled" (the rule does not fire). These rules add to
// (never replace) the built-in attention policy in internal/rules.
type AttentionConfig struct {
	StaleBranchDays     int    `toml:"stale_branch_days"`
	MaxUncommittedFiles int    `toml:"max_uncommitted_files"`
	RequireRecentCommit string `toml:"require_recent_commit"` // Go duration
}

// CheckSpec is one synthetic HTTP check from the manifest's `[[check]]`
// array: a GET asserting the status code (expect_status, default any 2xx),
// optionally a response-body substring (expect_body), and optionally that
// the TLS cert is not expiring within ssl_expiry_days. Multiple entries =
// multi-endpoint monitoring. Consumed by the monitor engine.
type CheckSpec struct {
	URL           string `toml:"url"`
	ExpectStatus  int    `toml:"expect_status"`
	ExpectBody    string `toml:"expect_body"`
	SSLExpiryDays int    `toml:"ssl_expiry_days"`
	Name          string `toml:"name"`
}

// Phase is one roadmap milestone in a project's polaris.toml ([[phase]]).
// Phases are an ordered list; status is one of done|now|next|later. They live
// in a managed block at the end of polaris.toml (the brief->CLAUDE.md pattern)
// so editing them never disturbs the rest of the manifest.
type Phase struct {
	Title  string `toml:"title" json:"title"`
	Status string `toml:"status" json:"status"`
	Note   string `toml:"note,omitempty" json:"note,omitempty"`
	// Issue is the GitHub issue number this phase was promoted to (0 = none).
	// The canonical link once a phase is pushed up: GitHub stays the shared
	// tracker, the phase is the local authoring surface (see the roadmap-PM
	// scope note in CLAUDE.md).
	Issue int `toml:"issue,omitempty" json:"issue,omitempty"`
	// Tasks is the phase's checklist of concrete sub-items ([[phase.task]]).
	Tasks []PhaseTask `toml:"task,omitempty" json:"tasks,omitempty"`
	// Due is an optional target date (YYYY-MM-DD) for the phase.
	Due string `toml:"due,omitempty" json:"due,omitempty"`
}

// PhaseTask is one checkable sub-item under a phase.
type PhaseTask struct {
	Title string `toml:"title" json:"title"`
	Done  bool   `toml:"done,omitempty" json:"done,omitempty"`
}

// PhaseStatuses is the ordered, opinionated set of phase states.
var PhaseStatuses = []string{"done", "now", "next", "later"}

// phaseDisplayOrder is the WORKFLOW order for reading a roadmap top-to-bottom:
// what's being done now, what's up next, what's deferred, then what's finished.
// Distinct from PhaseStatuses (the storage/board-column order); this is purely
// for display sorting.
var phaseDisplayOrder = []string{"now", "next", "later", "done"}

// PhaseStatusRank returns a phase status's DISPLAY ordinal (now=0, next=1,
// later=2, done=3); an unknown status sorts last. Callers sort a roadmap by
// this so active work reads first and finished work last -- WITHOUT reordering
// the stored phases (so the numeric [[phase]] index the CLI/app edit by is
// unchanged; sort a copy or an index view, never the manifest).
func PhaseStatusRank(status string) int {
	for i, s := range phaseDisplayOrder {
		if status == s {
			return i
		}
	}
	return len(phaseDisplayOrder)
}

// ProjectConfig is the parsed shape of one TOML in the registry dir.
// Combines the static config with the file's on-disk path so callers
// can show "edit this" hints.
type ProjectConfig struct {
	Name                 string
	WorkingDir           string
	IconEmoji            string
	Agent                string // preferred agent CLI for `open` (P1)
	CheckCommand         string
	CheckIntervalMinutes int
	ProcessPattern       string
	LogGlob              string
	CompletionMarker     string
	ProgressRegex        string
	ProgressTotal        int
	QueueFile            string
	RunCommand           string
	DeployCommand        string
	HealthURL            string
	Checks               []CheckSpec
	LinksCheckCommand    string
	MemLimitMB           int
	Tags                 []string
	Phases               []Phase
	RoadmapDoc           string // optional ROADMAP.md companion path (relative to WorkingDir)
	Attention            AttentionConfig
	ConfigPath           string
}

// IsPeriodic returns true if the project uses periodic check mode
// (mirrors beacon's `is_periodic` derivation: presence of check_command).
func (c ProjectConfig) IsPeriodic() bool { return c.CheckCommand != "" }

// IsLongRunning returns true if the project uses long-running mode
// (presence of process_pattern).
func (c ProjectConfig) IsLongRunning() bool { return c.ProcessPattern != "" }

// tomlProject is the wire shape used for decoding. Field names match
// beacon's TOML schema verbatim so the same TOML files load in either
// tool.
type tomlProject struct {
	Name                 string          `toml:"name"`
	WorkingDir           string          `toml:"working_dir"`
	IconEmoji            string          `toml:"icon_emoji"`
	CheckCommand         string          `toml:"check_command"`
	CheckIntervalMinutes int             `toml:"check_interval_minutes"`
	ProcessPattern       string          `toml:"process_pattern"`
	LogGlob              string          `toml:"log_glob"`
	CompletionMarker     string          `toml:"completion_marker"`
	ProgressRegex        string          `toml:"progress_regex"`
	ProgressTotal        int             `toml:"progress_total"`
	QueueFile            string          `toml:"queue_file"`
	RunCommand           string          `toml:"run_command"`
	DeployCommand        string          `toml:"deploy_command"`
	HealthURL            string          `toml:"health_url"`
	Checks               []CheckSpec     `toml:"check"` // [[check]] array
	LinksCheckCommand    string          `toml:"links_check_command"`
	MemLimitMB           int             `toml:"mem_limit_mb"`
	Tags                 []string        `toml:"tags"`
	Attention            AttentionConfig `toml:"attention"`
	Agent                string          `toml:"agent"`       // preferred agent CLI for `open` (P1)
	Phases               []Phase         `toml:"phase"`       // [[phase]] roadmap array
	RoadmapDoc           string          `toml:"roadmap_doc"` // markdown roadmap companion (path)
}

// Dir returns commandem's project registry directory:
// $HOME/Library/Application Support/commandem/projects/
// Returns empty string if UserHomeDir fails (extremely unlikely on macOS).
func Dir() string { return support.Path("projects") }

// ArchiveDir returns the archived project subdirectory:
// $HOME/Library/Application Support/commandem/projects/archived/
// Projects moved here are hidden from Load() (which skips subdirectories)
// but remain recoverable via restore.
func ArchiveDir() string {
	d := Dir()
	if d == "" {
		return ""
	}
	return filepath.Join(d, "archived")
}

// Load reads all *.toml files from Dir() and returns the parsed
// configurations sorted by Name. A missing directory returns nil, nil
// (signaling "no projects registered yet" — caller decides whether to
// fall back to beacon).
func Load() ([]ProjectConfig, error) {
	dir := Dir()
	if dir == "" {
		return nil, errors.New("could not resolve home directory")
	}
	return LoadFrom(dir)
}

// InvalidConfig is a registry .toml that failed to decode or validate.
// LoadFromCollect returns these instead of aborting the whole load, so
// `commandem doctor` can report them and the other surfaces still show the
// projects that ARE valid.
type InvalidConfig struct {
	Path string
	Err  string
}

// LoadFrom reads all *.toml files from an explicit directory. Path
// injection exists so the registry is testable against fixture dirs
// without touching the real support dir. A single undecodable/invalid
// toml is SKIPPED (logged, not fatal) so one bad registration can't blank
// every surface -- use LoadFromCollect to see which were skipped.
func LoadFrom(dir string) ([]ProjectConfig, error) {
	configs, invalid, err := LoadFromCollect(dir)
	if err != nil {
		return nil, err
	}
	for _, iv := range invalid {
		log.Warnf("registry: skipping %s: %s", iv.Path, iv.Err)
	}
	return configs, nil
}

// LoadFromCollect is LoadFrom that also returns the skipped (invalid)
// files instead of just logging them, so a caller (doctor) can report
// them as findings. The dir-level error (can't read the directory) is
// still returned; per-file errors become InvalidConfig entries.
func LoadFromCollect(dir string) ([]ProjectConfig, []InvalidConfig, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil, nil
		}
		return nil, nil, fmt.Errorf("read registry dir %s: %w", dir, err)
	}
	var configs []ProjectConfig
	var invalid []InvalidConfig
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".toml" {
			continue
		}
		path := filepath.Join(dir, e.Name())
		var tp tomlProject
		if _, err := toml.DecodeFile(path, &tp); err != nil {
			invalid = append(invalid, InvalidConfig{Path: path, Err: fmt.Sprintf("decode: %v", err)})
			continue
		}
		if tp.Name == "" || tp.WorkingDir == "" {
			invalid = append(invalid, InvalidConfig{Path: path, Err: "name and working_dir are required"})
			continue
		}
		configs = append(configs, ProjectConfig{
			Name:                 tp.Name,
			WorkingDir:           support.ExpandHome(tp.WorkingDir),
			IconEmoji:            tp.IconEmoji,
			CheckCommand:         tp.CheckCommand,
			CheckIntervalMinutes: tp.CheckIntervalMinutes,
			ProcessPattern:       tp.ProcessPattern,
			LogGlob:              tp.LogGlob,
			CompletionMarker:     tp.CompletionMarker,
			ProgressRegex:        tp.ProgressRegex,
			ProgressTotal:        tp.ProgressTotal,
			QueueFile:            tp.QueueFile,
			RunCommand:           tp.RunCommand,
			DeployCommand:        tp.DeployCommand,
			HealthURL:            tp.HealthURL,
			Checks:               tp.Checks,
			LinksCheckCommand:    tp.LinksCheckCommand,
			MemLimitMB:           tp.MemLimitMB,
			Tags:                 tp.Tags,
			Attention:            tp.Attention,
			Agent:                tp.Agent,
			RoadmapDoc:           tp.RoadmapDoc,
			ConfigPath:           path,
		})
	}
	sort.Slice(configs, func(i, j int) bool { return configs[i].Name < configs[j].Name })
	return configs, invalid, nil
}

// ToProjects converts ProjectConfigs to project.Project values with
// only the static fields populated (Name, WorkingDir, IsPeriodic).
// Augmentation sources (git, gh, future commandem-internal check runner)
// fill the remaining runtime fields.
func ToProjects(configs []ProjectConfig) []project.Project {
	out := make([]project.Project, 0, len(configs))
	for _, c := range configs {
		out = append(out, project.Project{
			Name:       c.Name,
			WorkingDir: c.WorkingDir,
			IsPeriodic: c.IsPeriodic(),
			LogGlob:    c.LogGlob,
			Tags:       c.Tags,
			AttentionRules: project.AttentionRules{
				StaleBranchDays:     c.Attention.StaleBranchDays,
				MaxUncommittedFiles: c.Attention.MaxUncommittedFiles,
				RequireRecentCommit: c.Attention.RequireRecentCommit,
			},
		})
	}
	return out
}

// MigrateFromBeacon copies beacon's TOML files into commandem's registry
// directory. Existing TOMLs in commandem's registry are not overwritten
// (skipped); the call is safe to re-run. Returns counts so the caller
// can report progress.
//
// Beacon's directory is hard-coded to the local convention
// (~/Documents/Shared/beacon/projects). When phase 11 absorption
// completes, this helper becomes the migration script and beacon's
// projects/ goes away.
func MigrateFromBeacon() (copied, skipped int, err error) {
	src := beaconProjectsDir()
	if src == "" {
		return 0, 0, errors.New("could not resolve beacon projects dir")
	}
	if _, err := os.Stat(src); err != nil {
		return 0, 0, fmt.Errorf("beacon projects dir not found at %s: %w", src, err)
	}
	dst := Dir()
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return 0, 0, fmt.Errorf("create registry dir: %w", err)
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		return 0, 0, fmt.Errorf("read %s: %w", src, err)
	}
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".toml" {
			continue
		}
		dstPath := filepath.Join(dst, e.Name())
		if _, err := os.Stat(dstPath); err == nil {
			skipped++
			continue
		}
		data, err := os.ReadFile(filepath.Join(src, e.Name()))
		if err != nil {
			return copied, skipped, fmt.Errorf("read %s: %w", e.Name(), err)
		}
		if err := os.WriteFile(dstPath, data, 0o644); err != nil {
			return copied, skipped, fmt.Errorf("write %s: %w", dstPath, err)
		}
		copied++
	}
	return copied, skipped, nil
}

func beaconProjectsDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, "Documents", "Shared", "beacon", "projects")
}
