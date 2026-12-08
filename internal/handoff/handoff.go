// Package handoff builds the STRUCTURED briefing a `commandem handoff` run
// carries to its recipient (roadmap Mission 809, paseo-analysis §1.10).
//
// Paseo's `paseo-handoff` skill builds a fixed-template briefing (Task /
// Context / Relevant files / Current state / ... ) that its ORCHESTRATING
// AGENT must author from its own context window. Commandem already HAS the
// data -- git, the roadmap manifest, the check store, cross-project memory,
// and the receipts log -- so Build assembles the same kind of briefing
// DETERMINISTICALLY from commandem's own already-persisted state: no model
// call, no new data source, every value traceable to an existing package
// this binary already ships (internal/registry, internal/roadmap,
// internal/checks, internal/brief, internal/agents).
//
// Every section carries an explicit Status alongside its data (StatusOK,
// StatusEmpty, or StatusUnknown -- the same tri-state convention
// internal/monitor.Status and internal/privacy.Status already use) so a
// missing source degrades to a stated "unknown" rather than a fabricated
// empty value a reader could mistake for "checked, nothing there". The
// sharpest case: a project whose checks have simply never run must render
// as "unknown", never as "no failing checks" (which a reader would read as
// a passing build that may not exist).
//
// Briefing is a STABLE, ADDITIVE JSON shape (CLAUDE.md's "State-file
// evolution is additive-only" doctrine applied to a one-shot wire value,
// not a persisted store): a future field is added, never renamed or
// repurposed, so an older reader of `commandem handoff --json` keeps
// parsing a newer binary's output.
package handoff

import (
	"fmt"
	"github.com/CommandemAI/commandem/internal/gitro"
	"os/exec"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/brief"
	"github.com/CommandemAI/commandem/internal/checks"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roadmap"
	"github.com/CommandemAI/commandem/internal/strutil"
)

// SchemaVersion is Briefing's wire version. Bump ONLY on a breaking change
// (a renamed or removed field); an additive field does not bump it, mirroring
// internal/stream's SchemaVersion doctrine (CLAUDE.md, "Contract resilience").
const SchemaVersion = 1

// Status is the tri-state outcome of assembling one section of a Briefing.
type Status string

const (
	// StatusOK means the source was queried and has real data (which may
	// still be an intentionally empty list -- e.g. zero failing checks is
	// OK, not Empty, because "checked and clean" is itself a real result).
	StatusOK Status = "ok"
	// StatusEmpty means the source was queried successfully and there is
	// genuinely nothing to report (no roadmap, no prior receipts, ...).
	StatusEmpty Status = "empty"
	// StatusUnknown means the source could not be determined at all (no
	// origin project to inspect, not a git repository, a read error). Never
	// render an Unknown section's data fields as if they were real.
	StatusUnknown Status = "unknown"
)

// Known handoff task types. ConstraintFor maps each to a disclosed
// type-appropriate constraint line (mirroring Paseo's own disclosed phrasing
// per the roadmap Mission's note -- a reasonable, uncopyrightable pattern).
const (
	TypeInvestigate = "investigate"
	TypeFix         = "fix"
	TypeRefactor    = "refactor"
	TypeBuild       = "build"
)

// ValidType reports whether t is one of the known handoff types ("" is valid
// too -- it means "no type requested", the legacy/plain behavior).
func ValidType(t string) bool {
	switch t {
	case "", TypeInvestigate, TypeFix, TypeRefactor, TypeBuild:
		return true
	}
	return false
}

// Briefing is the stable, additive JSON shape a handoff carries.
type Briefing struct {
	SchemaVersion int    `json:"schema_version"`
	Goal          string `json:"goal"`
	Type          string `json:"type,omitempty"`
	// Origin is the sending project's canonical registry name, "" for the
	// owner (a handoff with no --from and no cwd project).
	Origin string `json:"origin,omitempty"`
	Target string `json:"target"`
	// Context is the sender's free-text --note, carried through unchanged.
	Context string `json:"context,omitempty"`

	CurrentState  CurrentStateSection `json:"current_state"`
	RecentCommits CommitsSection      `json:"recent_commits"`
	OpenTasks     TasksSection        `json:"open_tasks"`
	FailingChecks ChecksSection       `json:"failing_checks"`
	MemoryLessons LessonsSection      `json:"memory_lessons"`
	LastReceipt   ReceiptSection      `json:"last_receipt"`

	// GeneratedAt is RFC3339 UTC. A string (not time.Time) by the project's
	// own wiretime convention: a zero time.Time never omits via
	// `,omitempty` (internal/wiretime's doc comment), so every timestamp in
	// this package is a pre-formatted string instead.
	GeneratedAt string `json:"generated_at"`
}

// CurrentStateSection carries the origin project's roadmap "now" Mission.
type CurrentStateSection struct {
	Status  Status `json:"status"`
	Mission string `json:"mission,omitempty"`
	Detail  string `json:"detail,omitempty"`
}

// Commit is one origin-project commit (newest first).
type Commit struct {
	SHA     string `json:"sha"`
	Subject string `json:"subject"`
	At      string `json:"at,omitempty"`
}

// CommitsSection carries recent commits plus the working-tree diffstat
// ("relevant files" -- `git diff HEAD --stat` already names each changed
// file with its line delta).
type CommitsSection struct {
	Status  Status   `json:"status"`
	Commits []Commit `json:"commits,omitempty"`
	// DiffStat is `git diff HEAD --stat` (staged + unstaged changes against
	// the last commit). "" with Status OK means a clean working tree -- a
	// real, known fact, not an omission.
	DiffStat string `json:"diff_stat,omitempty"`
	Detail   string `json:"detail,omitempty"`
}

// OpenTask is one not-done checklist item under a now/next Mission.
type OpenTask struct {
	Mission string `json:"mission"`
	Task    string `json:"task"`
}

// TasksSection carries open roadmap tasks under the origin project's
// in-flight (now/next) Missions.
type TasksSection struct {
	Status Status     `json:"status"`
	Tasks  []OpenTask `json:"tasks,omitempty"`
	Detail string     `json:"detail,omitempty"`
}

// FailingCheck is one failing entry from the origin project's last recorded
// check run.
type FailingCheck struct {
	Name string `json:"name"`
	Msg  string `json:"msg,omitempty"`
}

// ChecksSection carries the origin project's failing checks, if any.
type ChecksSection struct {
	Status Status         `json:"status"`
	Checks []FailingCheck `json:"checks,omitempty"`
	Detail string         `json:"detail,omitempty"`
}

// LessonsSection carries relevant cross-project memory lessons for the
// origin project (the same feed `commandem brief`'s "Lessons from your own
// history" section renders -- internal/brief.ProjectLessons, reused
// verbatim, so this is not a new retrieval path).
type LessonsSection struct {
	Status  Status   `json:"status"`
	Lessons []string `json:"lessons,omitempty"`
	Detail  string   `json:"detail,omitempty"`
}

// ReceiptSummary is a bounded projection of the origin project's most
// recent agents.Receipt (content-free beyond the task preview: no prompt or
// response bodies, matching Receipt's own evidence-not-content discipline).
type ReceiptSummary struct {
	Kind       string  `json:"kind,omitempty"`
	Reason     string  `json:"reason,omitempty"`
	Task       string  `json:"task,omitempty"`
	Turns      int     `json:"turns,omitempty"`
	CostUSD    float64 `json:"cost_usd,omitempty"`
	FinishedAt string  `json:"finished_at,omitempty"`
}

// ReceiptSection carries the origin project's last finished-run receipt.
type ReceiptSection struct {
	Status  Status          `json:"status"`
	Receipt *ReceiptSummary `json:"receipt,omitempty"`
	Detail  string          `json:"detail,omitempty"`
}

// Input is everything Build needs, already resolved by the caller (exactly
// like resolveProject's output feeds the rest of cmdHandoff -- this package
// does no pattern matching of its own).
type Input struct {
	// Origin is the canonical origin project name, "" for the owner.
	Origin string
	// Target is the canonical target project name.
	Target string
	// Task is the handed-off task text (the Goal).
	Task string
	// Type is one of the Type* constants, or "" for none.
	Type string
	// Note is the sender's free-text --note.
	Note string
}

// now is overridable so GeneratedAt is deterministic in tests.
var now = time.Now

// maxCommits bounds the recent-commits list; maxOpenTasks bounds the open
// roadmap tasks list -- both so a large project can't make a handoff
// briefing unbounded (mirrors brief.MaxLessons's own display cap doctrine).
const (
	maxCommits   = 3
	maxOpenTasks = 8
)

// Build assembles a Briefing deterministically from commandem's own
// already-persisted state. It never calls a model and never spawns a
// network request; the only subprocess is `git log` / `git diff` against
// the origin project's own working directory, exactly like
// internal/activity's commitsForProject.
func Build(in Input) Briefing {
	b := Briefing{
		SchemaVersion: SchemaVersion,
		Goal:          in.Task,
		Type:          in.Type,
		Origin:        in.Origin,
		Target:        in.Target,
		Context:       in.Note,
		GeneratedAt:   now().UTC().Format(time.RFC3339),
	}

	cfg, found := resolveOrigin(in.Origin)
	switch {
	case in.Origin == "":
		detail := "handed off by the owner; no origin project to inspect"
		b.CurrentState = CurrentStateSection{Status: StatusUnknown, Detail: detail}
		b.RecentCommits = CommitsSection{Status: StatusUnknown, Detail: detail}
		b.OpenTasks = TasksSection{Status: StatusUnknown, Detail: detail}
		b.FailingChecks = ChecksSection{Status: StatusUnknown, Detail: detail}
		b.MemoryLessons = LessonsSection{Status: StatusUnknown, Detail: detail}
		b.LastReceipt = ReceiptSection{Status: StatusUnknown, Detail: detail}
		return b
	case !found:
		detail := "origin project \"" + in.Origin + "\" is not registered"
		b.CurrentState = CurrentStateSection{Status: StatusUnknown, Detail: detail}
		b.RecentCommits = CommitsSection{Status: StatusUnknown, Detail: detail}
		b.OpenTasks = TasksSection{Status: StatusUnknown, Detail: detail}
		b.FailingChecks = ChecksSection{Status: StatusUnknown, Detail: detail}
		b.MemoryLessons = LessonsSection{Status: StatusUnknown, Detail: detail}
		b.LastReceipt = ReceiptSection{Status: StatusUnknown, Detail: detail}
		return b
	}

	b.CurrentState = buildCurrentState(cfg.WorkingDir)
	b.RecentCommits = buildCommits(cfg.WorkingDir)
	b.OpenTasks = buildOpenTasks(cfg.WorkingDir)
	b.FailingChecks = buildFailingChecks(cfg.Name)
	b.MemoryLessons = buildLessons(cfg.Name)
	b.LastReceipt = buildLastReceipt(cfg.Name)
	return b
}

// resolveOrigin looks up origin (a canonical, already-resolved project name)
// in the registry. "" never matches (callers handle it before calling this).
func resolveOrigin(origin string) (registry.ProjectConfig, bool) {
	if origin == "" {
		return registry.ProjectConfig{}, false
	}
	configs, err := registry.Load()
	if err != nil {
		return registry.ProjectConfig{}, false
	}
	for _, c := range configs {
		if strings.EqualFold(c.Name, origin) {
			return c, true
		}
	}
	return registry.ProjectConfig{}, false
}

func buildCurrentState(workingDir string) CurrentStateSection {
	nowMission, _, total, err := roadmap.ProgressChecked(workingDir)
	if err != nil {
		return CurrentStateSection{Status: StatusUnknown, Detail: "roadmap unavailable: " + err.Error()}
	}
	if total == 0 {
		return CurrentStateSection{Status: StatusEmpty, Detail: "no roadmap in the origin project"}
	}
	if nowMission == "" {
		return CurrentStateSection{Status: StatusEmpty, Detail: "no mission marked \"now\""}
	}
	return CurrentStateSection{Status: StatusOK, Mission: nowMission}
}

func buildCommits(workingDir string) CommitsSection {
	commits, cerr := gitCommits(workingDir, maxCommits)
	diffStat, derr := gitDiffStat(workingDir)
	if cerr != nil && derr != nil {
		return CommitsSection{Status: StatusUnknown, Detail: "could not read git history (not a git repository?)"}
	}
	return CommitsSection{Status: StatusOK, Commits: commits, DiffStat: diffStat}
}

func buildOpenTasks(workingDir string) TasksSection {
	if !registry.HasManifest(workingDir) {
		return TasksSection{Status: StatusEmpty, Detail: "no roadmap manifest (commandem.toml) in the origin project"}
	}
	cfg, err := registry.LoadManifest(workingDir)
	if err != nil {
		return TasksSection{Status: StatusUnknown, Detail: "could not parse the origin project's commandem.toml"}
	}
	var tasks []OpenTask
	for _, m := range cfg.Missions {
		if m.Status != "now" && m.Status != "next" {
			continue
		}
		for _, t := range m.Tasks {
			if t.Done || t.State == registry.TaskStateSkip {
				continue
			}
			tasks = append(tasks, OpenTask{Mission: m.Title, Task: t.Title})
			if len(tasks) == maxOpenTasks {
				return TasksSection{Status: StatusOK, Tasks: tasks}
			}
		}
	}
	if len(tasks) == 0 {
		return TasksSection{Status: StatusEmpty, Detail: "no open tasks under a now/next mission"}
	}
	return TasksSection{Status: StatusOK, Tasks: tasks}
}

func buildFailingChecks(project string) ChecksSection {
	store, err := checks.LoadStore()
	if err != nil {
		return ChecksSection{Status: StatusUnknown, Detail: "could not read the check store"}
	}
	report := store.Get(project)
	if report == nil {
		return ChecksSection{Status: StatusUnknown, Detail: "checks have not been run for this project"}
	}
	var failing []FailingCheck
	for _, r := range report.Results {
		if !r.OK {
			failing = append(failing, FailingCheck{Name: r.Name, Msg: strutil.Ellipsis(r.Msg, 200)})
		}
	}
	return ChecksSection{Status: StatusOK, Checks: failing}
}

func buildLessons(project string) LessonsSection {
	// brief.ProjectLessons is best-effort by its own doc comment (a memory
	// read error renders no section rather than failing); this package
	// inherits that same honest limit rather than inventing a second memory
	// read path that could disagree with it (the "no new data
	// source" rule in docs/verb-index.md).
	lessons := brief.ProjectLessons(project)
	if len(lessons) == 0 {
		return LessonsSection{Status: StatusEmpty, Detail: "no relevant lessons recorded for this project"}
	}
	return LessonsSection{Status: StatusOK, Lessons: lessons}
}

func buildLastReceipt(project string) ReceiptSection {
	receipts, err := agents.RecentReceipts(0)
	if err != nil {
		return ReceiptSection{Status: StatusUnknown, Detail: "could not read the receipts log"}
	}
	var last *agents.Receipt
	for i := range receipts {
		if strings.EqualFold(receipts[i].Project, project) {
			r := receipts[i]
			last = &r
		}
	}
	if last == nil {
		return ReceiptSection{Status: StatusEmpty, Detail: "no prior runs recorded for this project"}
	}
	summary := &ReceiptSummary{
		Kind:    last.Kind,
		Reason:  last.Reason,
		Task:    strutil.Ellipsis(last.Task, 140),
		Turns:   last.Turns,
		CostUSD: last.CostUSD,
	}
	if !last.FinishedAt.IsZero() {
		summary.FinishedAt = last.FinishedAt.UTC().Format(time.RFC3339)
	}
	return ReceiptSection{Status: StatusOK, Receipt: summary}
}

// gitCommits reads the last n non-merge commits from workingDir, newest
// first. Mirrors internal/activity's commitsForProject (same unit-separator
// delimited --pretty=format so a subject can contain anything).
func gitCommits(workingDir string, n int) ([]Commit, error) {
	cmd := exec.Command("git", "-C", workingDir, "log",
		fmt.Sprintf("--max-count=%d", n), "--no-merges", "--pretty=format:%H%x1f%cI%x1f%s")
	raw, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	var out []Commit
	for _, line := range strings.Split(strings.TrimRight(string(raw), "\n"), "\n") {
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "\x1f", 3)
		if len(parts) != 3 {
			continue
		}
		sha := parts[0]
		short := sha
		if len(short) > 8 {
			short = short[:8]
		}
		at := ""
		if t, terr := time.Parse(time.RFC3339, parts[1]); terr == nil {
			at = t.UTC().Format(time.RFC3339)
		}
		out = append(out, Commit{SHA: short, Subject: parts[2], At: at})
	}
	// git log already returns newest-first; no re-sort needed.
	return out, nil
}

// gitDiffStat reports the origin project's uncommitted changes (staged +
// unstaged) against HEAD, in `git diff --stat` form -- the "relevant files"
// Paseo's template names, auto-populated instead of hand-typed.
func gitDiffStat(workingDir string) (string, error) {
	cmd := gitro.Apply(exec.Command("git", "-C", workingDir, "diff", "HEAD", "--stat"))
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}
