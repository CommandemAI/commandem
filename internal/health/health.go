// Package health audits engineering hygiene across registered projects.
// Where `commandem doctor` checks registry health (stale working_dirs,
// toml drift), health checks each project for best practices: pre-commit
// hooks, test coverage, linter config, trunk-based development, git
// hygiene, CLAUDE.md brief currency, CLAUDE.md content quality (the
// non-managed prose -- internal/claudemdaudit), gitignore coverage, large
// files, and backup status. It owns the check + auto-fix + state-persistence logic;
// the `commandem health` verb in cmd/commandem owns flag parsing, the
// per-project parallel fan-out, and output formatting.
//
// Fixes (ApplyFix) are opt-in (the verb's `--apply`). Findings are
// tracked in health.json (in the support dir) so first-seen / resolved-at
// timestamps survive across runs.
package health

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/brief"
	"github.com/CommandemAI/commandem/internal/claudemdaudit"
	"github.com/CommandemAI/commandem/internal/experiment"
	"github.com/CommandemAI/commandem/internal/gitguard"
	"github.com/CommandemAI/commandem/internal/gitro"
	"github.com/CommandemAI/commandem/internal/log"
	"github.com/CommandemAI/commandem/internal/manifestfix"
	"github.com/CommandemAI/commandem/internal/policy"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roadmap"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/tempclean"
	"github.com/CommandemAI/commandem/internal/workbenchlane"
)

// Status is a check outcome. A named type (not a bare string) so the
// compiler catches a mistyped status at the assignment/compare sites, not
// just the contract test. It marshals to JSON as its underlying string, so
// the wire format is unchanged.
type Status string

// Check status values (the Result.Status field). They cross the
// --json / MCP boundary into the Swift shell, so the literals are
// asserted against contract/vocab.json -- a rename can't drift silently.
const (
	StatusPass Status = "pass"
	StatusFail Status = "fail"
	StatusSkip Status = "skip"
)

// StatusReason distinguishes informational outcomes without changing the
// existing status vocabulary consumed by older clients.
type StatusReason string

const (
	ReasonNotConfigured StatusReason = "not_configured"
	ReasonStale         StatusReason = "stale"
)

// Result is the outcome of a single check on a single project.
type Result struct {
	Name         string       `json:"name"`
	Status       Status       `json:"status"` // pass / fail / skip
	StatusReason StatusReason `json:"status_reason,omitempty"`
	Message      string       `json:"message"`
	Fixable      bool         `json:"fixable,omitempty"`
	FixHint      string       `json:"fix_hint,omitempty"`
	// State is an additive, check-specific word for checks whose outcome has
	// more than pass/fail (directive_drift: current, stale, deferred, missing).
	State string `json:"state,omitempty"`
}

// Project collects all check results for one project.
type Project struct {
	ProjectName string   `json:"name"`
	WorkingDir  string   `json:"working_dir"`
	Passed      int      `json:"passed"`
	Total       int      `json:"total"`
	Checks      []Result `json:"checks"`
}

// ----- persistence (health.json) --------------------------------------

type Finding struct {
	Check        string       `json:"check"`
	Status       Status       `json:"status"`
	StatusReason StatusReason `json:"status_reason,omitempty"`
	Message      string       `json:"message"`
	Hash         string       `json:"hash"`
	FirstSeen    time.Time    `json:"first_seen"`
	ResolvedAt   *time.Time   `json:"resolved_at"`
}

type ProjectState struct {
	LastAudit time.Time `json:"last_audit"`
	Findings  []Finding `json:"findings"`
	// AckedBranches are branch names the user deliberately keeps (e.g. backup
	// branches); the trunk_based check excludes them from its stale count and
	// reports "N acked" so the exclusion stays honest. Additive field per the
	// state-file doctrine (older binaries ignore it on read; the schema-version
	// ceiling guards their write-back).
	AckedBranches []string `json:"acked_branches,omitempty"`
}

type State struct {
	SchemaVersion int                     `json:"schema_version"`
	Projects      map[string]ProjectState `json:"projects"`
}

func StatePath() string { return support.Path("health.json") }

// CurrentSchemaVersion is the health.json schema this binary writes. A
// loaded file stamped higher was written by a newer commandem; the verb's
// read-modify-write path refuses to rewrite it (see cmdHealth) so a
// downgrade can't strip fields it doesn't understand.
const CurrentSchemaVersion = 1

func emptyState() State {
	return State{SchemaVersion: CurrentSchemaVersion, Projects: map[string]ProjectState{}}
}

func LoadState() State {
	p := StatePath()
	if p == "" {
		return emptyState()
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return emptyState()
	}
	var hs State
	if err := json.Unmarshal(data, &hs); err != nil {
		// Corrupt (e.g. truncated by a crash mid-write). Quarantine the
		// bytes rather than silently returning empty: the caller's next
		// save would otherwise overwrite a recoverable file, losing
		// finding history. Quarantine makes the loss recoverable + the
		// event observable.
		if q, qerr := store.QuarantineCorrupt(p); qerr == nil {
			log.Errorf("health: corrupt %s quarantined to %s: %v", p, q, err)
		} else {
			log.Errorf("health: corrupt %s (quarantine failed: %v): %v", p, qerr, err)
		}
		return emptyState()
	}
	if hs.Projects == nil {
		hs.Projects = map[string]ProjectState{}
	}
	return hs
}

func SaveState(hs State) error {
	p := StatePath()
	if p == "" {
		return errors.New("could not resolve support dir")
	}
	data, err := json.MarshalIndent(hs, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal health state: %w", err)
	}
	return store.WriteAtomic(p, data, 0o644)
}

func findingHash(name string, status Status, message string) string {
	h := sha256.Sum256([]byte(name + "\x00" + string(status) + "\x00" + message))
	return fmt.Sprintf("%x", h[:8])
}

// UpdateFindings merges current check results into the persisted
// findings for a project. New failures get first_seen stamped; old
// failures that disappeared get resolved_at stamped.
func UpdateFindings(prev ProjectState, checks []Result, now time.Time) ProjectState {
	next := ProjectState{
		LastAudit: now,
		// Carry the branch acks forward: they are user intent, not audit
		// output, so a re-audit must never drop them.
		AckedBranches: prev.AckedBranches,
	}
	// Index previous findings by hash for lookup.
	prevByHash := map[string]*Finding{}
	for i := range prev.Findings {
		prevByHash[prev.Findings[i].Hash] = &prev.Findings[i]
	}
	// Current findings: carry forward first_seen or stamp new.
	currentHashes := map[string]bool{}
	for _, c := range checks {
		if c.Status == StatusPass {
			continue
		}
		h := findingHash(c.Name, c.Status, c.Message)
		currentHashes[h] = true
		f := Finding{
			Check:        c.Name,
			Status:       c.Status,
			StatusReason: c.StatusReason,
			Message:      c.Message,
			Hash:         h,
		}
		if old, ok := prevByHash[h]; ok {
			f.FirstSeen = old.FirstSeen
		} else {
			f.FirstSeen = now
		}
		next.Findings = append(next.Findings, f)
	}
	// Mark resolved any previous finding not in current set.
	for _, old := range prev.Findings {
		if currentHashes[old.Hash] || old.ResolvedAt != nil {
			continue
		}
		resolved := old
		resolved.ResolvedAt = &now
		next.Findings = append(next.Findings, resolved)
	}
	return next
}

// ----- individual checks ----------------------------------------------

func checkPreCommitHooks(workingDir string) Result {
	r := Result{Name: "pre_commit_hooks"}
	configPath := filepath.Join(workingDir, ".pre-commit-config.yaml")
	hookPath := filepath.Join(workingDir, ".git", "hooks", "pre-commit")

	_, configErr := os.Stat(configPath)
	_, hookErr := os.Stat(hookPath)

	// Also check gitdir pointer file (iCloud hygiene: .git may be a
	// plain text file pointing at .git.nosync).
	if hookErr != nil {
		gitPath := filepath.Join(workingDir, ".git")
		if fi, err := os.Stat(gitPath); err == nil && fi.Mode().IsRegular() {
			// Read gitdir pointer and check hooks there.
			if data, err := os.ReadFile(gitPath); err == nil {
				content := strings.TrimSpace(string(data))
				if strings.HasPrefix(content, "gitdir: ") {
					realGitDir := content[len("gitdir: "):]
					if !filepath.IsAbs(realGitDir) {
						realGitDir = filepath.Join(workingDir, realGitDir)
					}
					hookPath = filepath.Join(realGitDir, "hooks", "pre-commit")
					_, hookErr = os.Stat(hookPath)
				}
			}
		}
	}

	switch {
	case configErr != nil && hookErr != nil:
		r.Status, r.StatusReason = StatusSkip, ReasonNotConfigured
		r.Message = "no .pre-commit-config.yaml"
		return r
	case configErr == nil && hookErr != nil:
		r.Status = StatusFail
		r.Message = "config exists but hooks not installed"
		r.Fixable = true
		r.FixHint = "run `pre-commit install` in " + workingDir
		return r
	case configErr == nil && hookErr == nil:
		r.Status = StatusPass
		r.Message = "installed"
		return r
	default:
		// Hook exists without config -- unusual but not a failure.
		r.Status = StatusPass
		r.Message = "hook present (no config file)"
		return r
	}
}

func checkTestDirectory(workingDir string) Result {
	r := Result{Name: "test_files"}
	count := 0

	// Go test files.
	_ = filepath.WalkDir(workingDir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		base := d.Name()
		// Skip hidden dirs and common vendor/build dirs.
		if d.IsDir() {
			switch base {
			case ".git", ".git.nosync", ".build", ".build.nosync",
				"node_modules", "vendor", "__pycache__", ".next",
				"dist", "DerivedData":
				return filepath.SkipDir
			}
			if strings.HasPrefix(base, ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(base, "_test.go") ||
			strings.HasSuffix(base, ".test.js") ||
			strings.HasSuffix(base, ".test.ts") ||
			strings.HasSuffix(base, ".test.tsx") ||
			strings.HasSuffix(base, "_test.py") ||
			strings.HasSuffix(base, "Tests.swift") {
			count++
		}
		return nil
	})

	// Also check for test directories.
	for _, td := range []string{"tests", "test", "Tests", "spec"} {
		if fi, err := os.Stat(filepath.Join(workingDir, td)); err == nil && fi.IsDir() {
			// Count files inside.
			_ = filepath.WalkDir(filepath.Join(workingDir, td), func(path string, d os.DirEntry, err error) error {
				if err != nil || d.IsDir() {
					return nil
				}
				ext := filepath.Ext(d.Name())
				switch ext {
				case ".go", ".py", ".js", ".ts", ".tsx", ".swift", ".rb", ".rs":
					count++
				}
				return nil
			})
		}
	}

	if count == 0 {
		r.Status, r.StatusReason = StatusSkip, ReasonNotConfigured
		r.Message = "no test files found"
	} else {
		r.Status = StatusPass
		r.Message = fmt.Sprintf("%d test file(s) found", count)
	}
	return r
}

func checkLinterConfigured(workingDir string) Result {
	r := Result{Name: "linter_configured"}
	var found []string

	// Pre-commit with lint hooks.
	if data, err := os.ReadFile(filepath.Join(workingDir, ".pre-commit-config.yaml")); err == nil {
		content := string(data)
		if strings.Contains(content, "gofmt") || strings.Contains(content, "go-vet") ||
			strings.Contains(content, "go vet") {
			found = append(found, "gofmt", "go vet")
		}
		if strings.Contains(content, "ruff") {
			found = append(found, "ruff")
		}
		if strings.Contains(content, "eslint") {
			found = append(found, "eslint")
		}
		if strings.Contains(content, "biome") {
			found = append(found, "biome")
		}
		if strings.Contains(content, "clippy") {
			found = append(found, "clippy")
		}
	}

	// Standalone linter configs.
	linterFiles := map[string]string{
		".golangci.yml":     "golangci-lint",
		".golangci.yaml":    "golangci-lint",
		".eslintrc":         "eslint",
		".eslintrc.js":      "eslint",
		".eslintrc.json":    "eslint",
		".eslintrc.yml":     "eslint",
		"eslint.config.js":  "eslint",
		"eslint.config.mjs": "eslint",
		"biome.json":        "biome",
		"ruff.toml":         "ruff",
		".swiftlint.yml":    "swiftlint",
		".swiftlint.yaml":   "swiftlint",
	}
	for file, name := range linterFiles {
		if _, err := os.Stat(filepath.Join(workingDir, file)); err == nil {
			found = append(found, name)
		}
	}

	// Check pyproject.toml for ruff config.
	if data, err := os.ReadFile(filepath.Join(workingDir, "pyproject.toml")); err == nil {
		if strings.Contains(string(data), "[tool.ruff") {
			found = append(found, "ruff")
		}
	}

	// Dedupe.
	seen := map[string]bool{}
	var deduped []string
	for _, f := range found {
		if !seen[f] {
			seen[f] = true
			deduped = append(deduped, f)
		}
	}
	sort.Strings(deduped)

	if len(deduped) == 0 {
		r.Status, r.StatusReason = StatusSkip, ReasonNotConfigured
		r.Message = "no linter configuration found"
		// Fixable for Python and JS/TS projects (Go has go vet built-in).
		lang := detectProjectLang(workingDir)
		if lang == "python" || lang == "js" {
			r.Fixable = true
			r.FixHint = "run `commandem health --apply`"
		}
	} else {
		r.Status = StatusPass
		r.Message = strings.Join(deduped, ", ")
	}
	return r
}

// AckBranch records branch as acknowledged for project's trunk_based check
// (idempotent). Returns whether it was newly added.
func (s *State) AckBranch(project, branch string) bool {
	ps := s.Projects[project]
	if slices.Contains(ps.AckedBranches, branch) {
		return false
	}
	ps.AckedBranches = append(ps.AckedBranches, branch)
	s.Projects[project] = ps
	return true
}

// BranchExists reports whether branch exists as a local head in workingDir
// (so an ack can be refused for a typo'd branch).
func BranchExists(workingDir, branch string) bool {
	if branch == "" || !isGitRepo(workingDir) {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "-C", workingDir,
		"rev-parse", "--verify", "--quiet", "refs/heads/"+branch)
	return cmd.Run() == nil
}

func checkTrunkBased(workingDir string, ackedBranches []string) Result {
	r := Result{Name: "trunk_based"}

	if !isGitRepo(workingDir) {
		r.Status = StatusSkip
		r.Message = "not a git repo"
		return r
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Find the primary branch.
	cmd := exec.CommandContext(ctx, "git", "-C", workingDir,
		"rev-parse", "--abbrev-ref", "HEAD")
	out, err := cmd.Output()
	if err != nil {
		r.Status = StatusSkip
		r.Message = "could not determine branch"
		return r
	}
	primary := strings.TrimSpace(string(out))

	// Count stale branches (last commit > 30 days old).
	cmd = exec.CommandContext(ctx, "git", "-C", workingDir,
		"for-each-ref", "--format=%(refname:short) %(committerdate:unix)",
		"refs/heads/")
	out, err = cmd.Output()
	if err != nil {
		r.Status = StatusSkip
		r.Message = "could not list branches"
		return r
	}

	ackedSet := make(map[string]bool, len(ackedBranches))
	for _, b := range ackedBranches {
		ackedSet[b] = true
	}

	cutoff := time.Now().Add(-30 * 24 * time.Hour).Unix()
	var stale int
	var ackedStale int
	var totalBranches int
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if line == "" {
			continue
		}
		parts := strings.Fields(line)
		if len(parts) < 2 {
			continue
		}
		totalBranches++
		branch := parts[0]
		if branch == primary || branch == "main" || branch == "master" {
			continue
		}
		var ts int64
		if _, err := fmt.Sscanf(parts[1], "%d", &ts); err == nil && ts < cutoff {
			if ackedSet[branch] {
				ackedStale++ // deliberately kept; excluded but reported
			} else {
				stale++
			}
		}
	}

	r.Status = StatusPass
	r.Message = fmt.Sprintf("%s, %d stale branch(es)", primary, stale)
	if stale > 0 {
		r.Status, r.StatusReason = StatusSkip, ReasonStale
		r.Message = fmt.Sprintf("%s, %d stale branch(es) (>30 days)", primary, stale)
	}
	if ackedStale > 0 {
		r.Message += fmt.Sprintf(", %d acked", ackedStale)
	}
	return r
}

func checkGitClean(workingDir string) Result {
	r := Result{Name: "git_clean"}

	if !isGitRepo(workingDir) {
		r.Status = StatusSkip
		r.Message = "not a git repo"
		return r
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	cmd := gitro.Apply(exec.CommandContext(ctx, "git", "-C", workingDir,
		"status", "--porcelain"))
	out, err := cmd.Output()
	if err != nil {
		r.Status = StatusSkip
		r.Message = "could not run git status"
		return r
	}

	if strings.TrimSpace(string(out)) == "" {
		r.Status = StatusPass
		r.Message = "clean"
	} else {
		lines := strings.Split(strings.TrimSpace(string(out)), "\n")
		r.Status = StatusFail
		r.Message = fmt.Sprintf("%d uncommitted change(s)", len(lines))
	}
	return r
}

const briefLessonsOnlyCurrentMessage = "brief directives current; recorded lessons differ (refresh explicitly with commandem brief --apply)"

// Keep the stable check ID for existing clients, while auditing every mirror.
func checkCLAUDEMDBrief(name, workingDir string) Result {
	result := Result{Name: "claudemd_brief", Status: StatusSkip, StatusReason: ReasonNotConfigured, Message: "no CLAUDE.md"}
	var advisory *Result
	for _, filename := range brief.Targets(workingDir, false) {
		r := checkAgentBrief(name, workingDir, filename)
		if r.Status == StatusFail {
			r.Message = filename + ": " + r.Message
			return r
		}
		if r.StatusReason != "" {
			if advisory == nil {
				r.Message = filename + ": " + r.Message
				advisory = &r
			}
			continue
		}
		if r.Status == StatusSkip && r.Message != "no "+filename {
			r.Status = StatusFail
			return r
		}
		if r.Status == StatusPass && (result.Message != briefLessonsOnlyCurrentMessage || r.Message == briefLessonsOnlyCurrentMessage) {
			// Preserve a history-only note from an earlier mirror. A later
			// fully current mirror must not silently hide that distinction.
			result = r
		}
	}
	if advisory != nil {
		return *advisory
	}
	return result
}

func checkAgentBrief(name, workingDir, filename string) Result {
	r := Result{Name: "claudemd_brief"}

	claudemd := filepath.Join(workingDir, filename)
	existing, err := os.ReadFile(claudemd)
	if err != nil {
		if os.IsNotExist(err) {
			r.Status = StatusSkip
			r.Message = "no " + filename
		} else {
			r.Status = StatusSkip
			r.Message = fmt.Sprintf("could not read %s: %v", filename, err)
		}
		return r
	}

	// Load directives to render what the block should be.
	directives, _, loadErr := brief.LoadOrScaffoldDirectives()
	if loadErr != nil {
		r.Status = StatusSkip
		r.Message = "could not load directives"
		return r
	}
	// Directive freshness is independent of rotating historical lessons.
	// The shared comparator preserves only an unambiguous recorded section;
	// authored directive input is composed separately and never stripped.
	directiveComposed := expectedBriefContentWithoutLessons(name, workingDir, directives)
	action, lessonsOnly := brief.GuidanceFreshness(string(existing),
		directiveComposed,
		expectedBriefContent(name, workingDir, directives))

	switch action {
	case brief.ActionInSync:
		r.Status = StatusPass
		r.Message = "brief current"
		if lessonsOnly {
			r.Message = briefLessonsOnlyCurrentMessage
		}
	case brief.ActionSkip:
		r.Status = StatusFail
		r.Message = "managed block has malformed markers or ambiguous historical lessons"
		r.FixHint = "review the managed block manually, then run `commandem brief --apply`"
	default:
		r.Status = StatusFail
		plan, err := brief.PlanGuidance(workingDir, directiveComposed, false, false)
		if err != nil {
			r.Message = "brief sync deferred: " + err.Error()
			return r
		}
		for _, target := range plan.Targets {
			if target.Action == brief.ActionSkip {
				r.Message = "managed block has malformed markers or ambiguous historical lessons"
				r.FixHint = "review the managed block manually, then run `commandem brief --apply`"
				return r
			}
		}
		r.Status, r.StatusReason = StatusSkip, ReasonStale
		if action == brief.ActionAppend {
			r.StatusReason = ReasonNotConfigured
		}
		r.Message = fmt.Sprintf("brief out of date (would %s)", action)
		r.Fixable = true
		r.FixHint = "run `commandem health --apply`"
	}
	return r
}

// checkDirectiveDrift reports whether this project's managed guidance block
// matches what `commandem brief` would write now: current, stale, deferred
// (a write is due but the writer refuses, typically dirty tracked guidance)
// or missing. It reuses the brief composer and writer preflight, so the word
// here is the word `brief --apply` acts on. Deterministic; no model output.
//
// Trigger: Mission m-b101887a. Evidence: a fleet `brief --apply` deferred 51
// projects for dirty_tracked_guidance and only stdout said so, so agents ran
// on stale directives. Change: the deferral is a failing health finding (so
// it flows into attention) that names its cause.
func checkDirectiveDrift(name, workingDir string) Result {
	r := Result{Name: "directive_drift"}
	directives, _, err := brief.LoadOrScaffoldDirectives()
	if err != nil {
		r.Status, r.Message = StatusSkip, "could not load directives"
		return r
	}
	d := brief.ClassifyDrift(workingDir,
		expectedBriefContentWithoutLessons(name, workingDir, directives),
		expectedBriefContent(name, workingDir, directives))
	r.State = string(d.State)
	files := strings.Join(d.Files, ", ")
	switch d.State {
	case brief.DriftCurrent:
		r.Status, r.Message = StatusPass, "current: managed block matches the standing directives"
	case brief.DriftStale:
		r.Status, r.StatusReason = StatusSkip, ReasonStale
		r.Message = "stale: managed block differs from the standing directives (" + files + ")"
		r.FixHint = "run `commandem brief --apply " + name + "`"
	case brief.DriftMissing:
		r.Status = StatusFail
		r.Message = "missing: no managed block in " + files
		r.FixHint = "run `commandem brief --apply " + name + "`"
	default:
		return DeferredDriftResult(name, d.Reason)
	}
	return r
}

// DeferredDriftResult is the directive_drift finding for a project whose sync
// is due but refused. One constructor, so the health audit and `brief --apply`
// produce byte-identical findings (same hash, one entry, not two).
func DeferredDriftResult(name, reason string) Result {
	r := Result{Name: "directive_drift", Status: StatusSkip, StatusReason: ReasonStale, State: string(brief.DriftDeferred),
		Message: "deferred: a sync is due but was refused (" + reason + ")"}
	if reason == "dirty_tracked_guidance" {
		r.FixHint = "commit or discard the local guidance edits, then run `commandem brief --apply " + name + "`"
	} else {
		r.FixHint = "resolve the cause named above, then run `commandem brief --apply " + name + "`"
	}
	return r
}

// MergeFinding folds ONE check result into a project's findings without
// touching the others (UpdateFindings replaces the whole set, which a
// single-check writer must not do). A previous open finding of the same check
// with a different hash is marked resolved; an identical one is kept.
func MergeFinding(prev ProjectState, c Result, now time.Time) ProjectState {
	next := prev
	next.Findings = nil
	have := false
	h := findingHash(c.Name, c.Status, c.Message)
	for _, f := range prev.Findings {
		if f.Check == c.Name && f.ResolvedAt == nil {
			if c.Status != StatusPass && f.Hash == h {
				f.StatusReason = c.StatusReason
				have = true
			} else {
				t := now
				f.ResolvedAt = &t
			}
		}
		next.Findings = append(next.Findings, f)
	}
	if c.Status != StatusPass && !have {
		next.Findings = append(next.Findings, Finding{Check: c.Name, Status: c.Status, StatusReason: c.StatusReason, Message: c.Message, Hash: h, FirstSeen: now})
	}
	return next
}

// RecordFinding persists one check result into health.json under the shared
// lock so a surface other than `health` (brief --apply) can raise attention
// at once instead of waiting for the next audit. Best effort: it refuses to
// rewrite a file stamped by a newer commandem.
func RecordFinding(project string, c Result, now time.Time) error {
	return store.WithLock(StatePath(), func() error {
		hs := LoadState()
		if hs.SchemaVersion > CurrentSchemaVersion {
			return fmt.Errorf("health.json written by a newer commandem (v%d > v%d)", hs.SchemaVersion, CurrentSchemaVersion)
		}
		hs.Projects[project] = MergeFinding(hs.Projects[project], c, now)
		return SaveState(hs)
	})
}

// checkCLAUDEMDQuality grades the user-authored (non-managed) portion of a
// project's CLAUDE.md/AGENTS.md via internal/claudemdaudit's deterministic
// rubric: build/test commands present, stale path references, dead
// markdown links, contradictions with the brief-managed block, secrets,
// a size budget, and missing sections a coding agent needs. Unlike
// claudemd_brief (which verifies the MANAGED block is current),
// claudemd_quality never touches that block -- it grades everything
// outside it. Report-only like roadmap_current: content judgment needs a
// human, so this is never Fixable, even under --apply.
func checkCLAUDEMDQuality(workingDir string) Result {
	r := Result{Name: "claudemd_quality"}
	for _, filename := range brief.Targets(workingDir, false) {
		data, err := os.ReadFile(filepath.Join(workingDir, filename))
		if err != nil {
			continue
		}
		rep := claudemdaudit.Audit(workingDir, string(data))
		r.Status = StatusFail
		if rep.Score >= 80 {
			r.Status = StatusPass
		}
		msg := fmt.Sprintf("%s: grade %s (%d/100)", filename, rep.Grade, rep.Score)
		if gaps := rep.TopGaps(2); len(gaps) > 0 {
			parts := make([]string, len(gaps))
			for i, g := range gaps {
				parts[i] = g.Message
				if g.Informational {
					// Scored vs informational matters here: an informational
					// finding never moved the grade above, so it must read
					// as a note, not as "why you got this grade" (see
					// docs/claudemd-quality-precision.md).
					parts[i] += " (informational, not scored)"
				}
			}
			msg += " -- " + strings.Join(parts, "; ")
		}
		r.Message = msg
		return r
	}
	r.Status = StatusSkip
	r.Message = "no CLAUDE.md/AGENTS.md"
	return r
}

func checkGitignore(workingDir string) Result {
	r := Result{Name: "gitignore"}

	gitignorePath := filepath.Join(workingDir, ".gitignore")
	data, err := os.ReadFile(gitignorePath)
	if err != nil {
		if os.IsNotExist(err) {
			r.Status = StatusFail
			r.Message = "no .gitignore"
		} else {
			r.Status = StatusSkip
			r.Message = fmt.Sprintf("could not read .gitignore: %v", err)
		}
		return r
	}

	content := string(data)
	// Check for common patterns that should be in gitignore.
	// We check each line (trimmed) against common patterns.
	wantPatterns := []string{
		".build/", "node_modules/", "__pycache__/", "*.pyc", ".env",
	}
	var missing []string
	for _, pat := range wantPatterns {
		// Check if the pattern or a reasonable variant appears.
		if !gitignoreCovers(content, pat) {
			// Only report if relevant to the project.
			if patternRelevant(workingDir, pat) {
				missing = append(missing, pat)
			}
		}
	}

	if len(missing) > 0 {
		r.Status = StatusFail
		r.Message = fmt.Sprintf("missing pattern(s): %s", strings.Join(missing, ", "))
		r.Fixable = true
		r.FixHint = "run `commandem health --apply`"
	} else {
		r.Status = StatusPass
		r.Message = "adequate coverage"
	}
	return r
}

// gitignoreCovers returns true if the gitignore content likely covers
// the given pattern. Checks for exact line match or common variants
// (with/without trailing slash, with leading slash, etc.).
func gitignoreCovers(content, pattern string) bool {
	// Normalize: strip trailing slash for comparison.
	base := strings.TrimSuffix(pattern, "/")
	variants := []string{
		pattern,
		base,
		"/" + pattern,
		"/" + base,
		base + "/",
	}
	for _, line := range strings.Split(content, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		for _, v := range variants {
			if trimmed == v {
				return true
			}
		}
		// Also check if a broader pattern covers it (e.g. "*.pyc"
		// covers "*.pyc").
		if trimmed == pattern {
			return true
		}
	}
	return false
}

// largeFileThreshold is the size above which a git-tracked file is
// flagged if it's not managed by Git LFS. GitHub rejects pushes with
// files over 100 MB; we flag at 50 MB to catch them before they grow.
const largeFileThreshold = 50 * 1024 * 1024 // 50 MB

// knownLargeExts are file extensions commonly associated with large
// binary assets that belong in LFS (or a backup) rather than plain git.
var knownLargeExts = map[string]bool{
	".bin": true, ".pkl": true, ".h5": true, ".hdf5": true,
	".onnx": true, ".pt": true, ".pth": true, ".safetensors": true,
	".weights": true, ".model": true, ".ckpt": true,
	".tar": true, ".tar.gz": true, ".tgz": true, ".zip": true,
	".7z": true, ".rar": true,
	".mp4": true, ".mov": true, ".avi": true, ".mkv": true,
	".wav": true, ".mp3": true, ".flac": true,
	".psd": true, ".ai": true, ".sketch": true, ".fig": true,
	".db": true, ".sqlite": true, ".sqlite3": true,
	".parquet": true, ".arrow": true, ".feather": true,
	".csv": true, ".tsv": true,
}

func checkLargeFiles(workingDir string) Result {
	r := Result{Name: "large_files"}

	// List git-tracked files with their sizes.
	cmd := exec.Command("git", "ls-files", "-z")
	cmd.Dir = workingDir
	out, err := cmd.Output()
	if err != nil {
		r.Status = StatusSkip
		r.Message = "not a git repo or git unavailable"
		return r
	}

	// Check if LFS is set up.
	hasLFS := false
	if _, err := os.Stat(filepath.Join(workingDir, ".gitattributes")); err == nil {
		if data, err := os.ReadFile(filepath.Join(workingDir, ".gitattributes")); err == nil {
			hasLFS = strings.Contains(string(data), "filter=lfs")
		}
	}

	// Build set of LFS-tracked patterns from .gitattributes.
	lfsPatterns := parseLFSPatterns(workingDir)

	var large []string
	var unlfsExts []string
	seenExts := map[string]bool{}

	files := strings.Split(string(out), "\x00")
	for _, f := range files {
		f = strings.TrimSpace(f)
		if f == "" {
			continue
		}
		fullPath := filepath.Join(workingDir, f)
		fi, err := os.Stat(fullPath)
		if err != nil {
			continue
		}

		ext := strings.ToLower(filepath.Ext(f))
		isLargeExt := knownLargeExts[ext]

		if fi.Size() > int64(largeFileThreshold) {
			if !isLFSTracked(f, lfsPatterns) {
				large = append(large, fmt.Sprintf("%s (%dMB)",
					f, fi.Size()/(1024*1024)))
			}
		}

		if isLargeExt && !seenExts[ext] && !isLFSTracked("*."+ext[1:], lfsPatterns) {
			seenExts[ext] = true
			unlfsExts = append(unlfsExts, "*"+ext)
		}
	}

	if len(large) > 0 {
		r.Status = StatusFail
		shown := large
		if len(shown) > 5 {
			shown = shown[:5]
		}
		r.Message = fmt.Sprintf("%d large file(s) not in LFS: %s",
			len(large), strings.Join(shown, ", "))
		if len(large) > 5 {
			r.Message += fmt.Sprintf(" (+%d more)", len(large)-5)
		}
		r.Message += ". These can't reach GitHub; if your disk dies, they're lost."
		if _, err := exec.LookPath("git-lfs"); err == nil {
			r.Fixable = true
			r.FixHint = "run `commandem health --apply` to set up .gitattributes + LFS"
		}
		return r
	}

	if len(unlfsExts) > 0 && !hasLFS {
		r.Status = StatusFail
		sort.Strings(unlfsExts)
		r.Message = fmt.Sprintf("large-file extensions present without LFS: %s",
			strings.Join(unlfsExts, ", "))
		if _, err := exec.LookPath("git-lfs"); err == nil {
			r.Fixable = true
			r.FixHint = "run `commandem health --apply` to set up .gitattributes + LFS"
		}
		return r
	}

	if hasLFS {
		r.Status = StatusPass
		r.Message = "LFS configured"
	} else {
		r.Status = StatusPass
		r.Message = "no large files detected"
	}
	return r
}

// parseLFSPatterns reads .gitattributes and returns the glob patterns
// that have filter=lfs set.
func parseLFSPatterns(workingDir string) []string {
	data, err := os.ReadFile(filepath.Join(workingDir, ".gitattributes"))
	if err != nil {
		return nil
	}
	var patterns []string
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.Contains(line, "filter=lfs") {
			parts := strings.Fields(line)
			if len(parts) > 0 {
				patterns = append(patterns, parts[0])
			}
		}
	}
	return patterns
}

// isLFSTracked returns true if the file path matches any LFS pattern.
func isLFSTracked(file string, patterns []string) bool {
	for _, pat := range patterns {
		if matched, _ := filepath.Match(pat, filepath.Base(file)); matched {
			return true
		}
		if matched, _ := filepath.Match(pat, file); matched {
			return true
		}
	}
	return false
}

func checkBackupStatus(workingDir string) Result {
	r := Result{Name: "backup_status"}

	var covered []string

	// Check cloud storage providers. On modern macOS (Monterey+),
	// providers use the File Provider framework and sync from
	// ~/Library/CloudStorage/<Provider>-<account>/. Legacy paths
	// (~/Dropbox, ~/Box, etc.) are also checked.
	home, _ := os.UserHomeDir()
	if home != "" {
		// iCloud: Mobile Documents (real sync root) or Documents.
		icloudPaths := []string{
			filepath.Join(home, "Library", "Mobile Documents"),
			filepath.Join(home, "Documents"),
		}
		for _, p := range icloudPaths {
			if strings.HasPrefix(workingDir, p) {
				covered = append(covered, "iCloud Drive")
				break
			}
		}

		// Scan ~/Library/CloudStorage/ for all providers.
		cloudStorage := filepath.Join(home, "Library", "CloudStorage")
		if entries, err := os.ReadDir(cloudStorage); err == nil {
			for _, e := range entries {
				dir := filepath.Join(cloudStorage, e.Name())
				if !strings.HasPrefix(workingDir, dir) {
					continue
				}
				name := e.Name()
				switch {
				case strings.HasPrefix(name, "Dropbox"):
					covered = append(covered, "Dropbox")
				case strings.HasPrefix(name, "Box"):
					covered = append(covered, "Box")
				case strings.HasPrefix(name, "GoogleDrive"):
					covered = append(covered, "Google Drive")
				case strings.HasPrefix(name, "OneDrive"):
					covered = append(covered, "OneDrive")
				case strings.HasPrefix(name, "iCloudDrive"):
					if !slices.Contains(covered, "iCloud Drive") {
						covered = append(covered, "iCloud Drive")
					}
				default:
					covered = append(covered, name)
				}
			}
		}

		// Legacy provider paths (pre-File Provider).
		legacyPaths := []struct {
			dir, name string
		}{
			{"Dropbox", "Dropbox"},
			{"Box", "Box"},
			{"Google Drive", "Google Drive"},
			{"OneDrive", "OneDrive"},
		}
		for _, lp := range legacyPaths {
			dir := filepath.Join(home, lp.dir)
			if strings.HasPrefix(workingDir, dir) && !slices.Contains(covered, lp.name) {
				covered = append(covered, lp.name)
			}
		}
	}

	// Check Time Machine: tmutil isexcluded reports whether the path
	// is excluded from Time Machine backups.
	if tmOut, err := exec.Command("tmutil", "isexcluded", workingDir).Output(); err == nil {
		out := string(tmOut)
		if strings.Contains(out, "[Included]") {
			covered = append(covered, "Time Machine")
		}
	}

	// Check git remote: if there's a remote, code at least has an
	// offsite copy (even if large files don't push).
	if gitOut, err := exec.Command("git", "-C", workingDir, "remote").Output(); err == nil {
		if strings.TrimSpace(string(gitOut)) != "" {
			covered = append(covered, "git remote")
		}
	}

	if len(covered) == 0 {
		r.Status = StatusFail
		r.Message = "no backup coverage detected (no iCloud, no Time Machine, no git remote)"
		return r
	}

	r.Status = StatusPass
	r.Message = strings.Join(covered, " + ")
	return r
}

// patternRelevant returns true if the gitignore pattern is relevant
// to the project (i.e. the project has files or dirs that would
// match). This avoids warning about node_modules/ in a Go project.
func patternRelevant(workingDir, pattern string) bool {
	switch pattern {
	case ".build/":
		// Swift projects (Package.swift or *.xcodeproj).
		_, err := os.Stat(filepath.Join(workingDir, "Package.swift"))
		return err == nil
	case "node_modules/":
		_, err := os.Stat(filepath.Join(workingDir, "package.json"))
		return err == nil
	case "__pycache__/", "*.pyc":
		// Python projects.
		for _, marker := range []string{"pyproject.toml", "setup.py", "setup.cfg", "requirements.txt"} {
			if _, err := os.Stat(filepath.Join(workingDir, marker)); err == nil {
				return true
			}
		}
		return false
	case ".env":
		// Relevant for most projects, but only if .env actually
		// exists or could exist (web projects, anything with a
		// package.json, or Python projects).
		for _, marker := range []string{"package.json", "pyproject.toml", "Gemfile", "docker-compose.yml"} {
			if _, err := os.Stat(filepath.Join(workingDir, marker)); err == nil {
				return true
			}
		}
		return false
	}
	return false
}

// ----- command entry ---------------------------------------------------

// RunDriftCheck runs only the directive_drift check for one project: the
// cheap read the app polls (`health --check directive_drift`) instead of the
// whole audit. Workbenches and missing working dirs carry no check.
func RunDriftCheck(c registry.ProjectConfig) Project {
	hp := Project{ProjectName: c.Name, WorkingDir: c.WorkingDir}
	if fi, err := os.Stat(c.WorkingDir); err != nil || !fi.IsDir() || brief.IsAgentWorkbenchConfig(c) {
		return hp
	}
	r := checkDirectiveDrift(c.Name, c.WorkingDir)
	hp.Checks, hp.Total = []Result{r}, 1
	if r.Status == StatusPass {
		hp.Passed = 1
	}
	return hp
}

// RunProjectChecks runs all health checks on a single project.
func RunProjectChecks(c registry.ProjectConfig) Project {
	return RunProjectChecksWithHooks(c, nil)
}

// RunProjectChecksWithHooks also honors a primary repo's explicit request
// for managed-hook checks, including a targeted health --apply.
func RunProjectChecksWithHooks(c registry.ProjectConfig, requestedHooks map[string]bool) Project {
	hp := Project{
		ProjectName: c.Name,
		WorkingDir:  c.WorkingDir,
	}

	// Skip projects whose working dir is missing.
	if fi, err := os.Stat(c.WorkingDir); err != nil || !fi.IsDir() {
		hp.Checks = append(hp.Checks, Result{
			Name: "working_dir", Status: StatusSkip,
			Message: "working directory missing",
		})
		hp.Total = 1
		return hp
	}

	// Branch acks (health.json) feed the trunk_based check: deliberately kept
	// branches are excluded from the stale count. Read-only, best-effort.
	ackedBranches := LoadState().Projects[c.Name].AckedBranches

	gitDir, commonDir, _ := gitguard.ResolveGitDirs(c.WorkingDir)
	workbench := workbenchlane.IsLaneProject(c.Tags, c.WorkingDir) || gitDir != commonDir
	commandem := isCommandemCheckout(c.WorkingDir)
	primaryCommandem := commandem && !workbench

	checks := []Result{
		// Commandem-readiness first: a registered project should carry the
		// committed contract (commandem.toml) and a roadmap. Manifest before
		// roadmap so a single --apply scaffolds the manifest, then seeds
		// phases into it.
		checkPolarisManifest(c.WorkingDir),
		checkRoadmap(c.WorkingDir),
		checkRoadmapCurrency(c.WorkingDir),
		checkPolicyReadable(c.WorkingDir),
	}
	if !workbench {
		checks = append(checks, checkPreCommitHooks(c.WorkingDir))
		checks = append(checks, checkManagedHooks(c.WorkingDir, primaryCommandem, requestedHooks)...)
	}
	checks = append(checks,
		checkTestDirectory(c.WorkingDir),
		checkLinterConfigured(c.WorkingDir),
		checkTrunkBased(c.WorkingDir, ackedBranches),
		checkGitClean(c.WorkingDir),
		checkCLAUDEMDBrief(c.Name, c.WorkingDir),
	)
	// A workbench inherits its guidance from trunk, so it is never an
	// independently stale project (brief skips it the same way).
	if !workbench {
		checks = append(checks, checkDirectiveDrift(c.Name, c.WorkingDir))
	}
	checks = append(checks,
		checkCLAUDEMDQuality(c.WorkingDir),
		checkGitignore(c.WorkingDir),
		checkLargeFiles(c.WorkingDir),
		checkBackupStatus(c.WorkingDir),
	)
	if commandem {
		checks = append(checks, checkCheckoutBinaryShadow(c.WorkingDir))
	}
	if primaryCommandem {
		checks = append(checks, checkFullSuite(c.WorkingDir), checkInstalledLag(c.WorkingDir))
		checks = append(checks, checkResearchReproducibility(c.WorkingDir)...)
	}

	hp.Checks = checks
	hp.Total = len(checks)
	for _, ch := range checks {
		if ch.Status == StatusPass {
			hp.Passed++
		}
	}
	return hp
}

// checkPolicyReadable flags THIS project's own commandem.toml [policy] table
// when it exists but cannot be read or parsed. A missing file is the shipped
// default and passes. The owner-wide policy.toml is a fleet problem, reported
// once by FleetChecks, so one bad file no longer raises an entry per project.
//
// Trigger: Mission m-3926f58e. Evidence: an unreadable source makes dispatch
// refuse (policy.Effective.ReadError), but no health check named the file, so
// the owner saw a refusal with no finding to repair. Mechanism: the read error
// lives only on the dispatch path. Change: surface the same loader's error
// here, deterministically (no model output), naming file and repair.
func checkPolicyReadable(workingDir string) Result {
	r := Result{Name: "policy_readable"}
	// A manifest that no longer parses is named here with its cause (git
	// conflict markers with line spans, or a TOML line and column) whether or
	// not a last-known-good policy is carrying the project meanwhile.
	var cause, fix string
	if raw, err := os.ReadFile(registry.ManifestPath(workingDir)); err == nil {
		if d := manifestfix.Diagnose(raw); d.Kind != manifestfix.KindOK {
			cause = d.Message(registry.ManifestName)
			fix = d.Fix("<project>", manifestfix.MergeInProgress(workingDir))
		}
	}
	if note, ok := policy.ProjectFallback(workingDir); ok {
		r.Status = StatusFail
		r.Message = "running on the last-known-good project policy (Deny and Ask only, saved " + note.SnapshotFrom + "): " + note.Cause
		r.FixHint = "repair commandem.toml; the snapshot refreshes when it parses again. " + fix
		return r
	}
	err := policy.ProjectReadError(workingDir)
	if err == nil {
		r.Status = StatusPass
		r.Message = "project policy readable (a missing file means the shipped default)"
		return r
	}
	r.Status = StatusFail
	r.Message = "policy unavailable, dispatch is refused until repaired: " + err.Error()
	r.FixHint = "repair this project's commandem.toml: open the file named above and fix the invalid or unreadable [policy] table"
	if cause != "" {
		r.Message = "policy unavailable, dispatch is refused until repaired: " + cause
		r.FixHint = fix
	}
	return r
}

// FleetChecks returns checks about owner-wide state, reported once instead of
// once per project.
func FleetChecks() []Result {
	return append(policyFleetChecks(), tempLeftoverChecks()...)
}

// tempcleanEnv and tempcleanLimits are seams so tests never scan the real
// temp folder, Chrome clone folder or Go cache.
var (
	tempcleanEnv    = tempclean.DefaultEnv
	tempcleanLimits = tempclean.Default
)

// tempLeftoverChecks warns when build and test leftovers pile up: too many
// entries in the temp folder, Chrome code_sign_clone folders, or an oversized
// Go build cache. Silent when under every limit (2026-11-30: the data volume
// reached 17 GB free before anything said so). Report only; it never deletes.
func tempLeftoverChecks() []Result {
	findings := tempclean.Scan(tempcleanEnv()).Findings(tempcleanLimits)
	if len(findings) == 0 {
		return nil
	}
	return []Result{{Name: "temp_leftovers", Status: StatusFail, State: "stale",
		Message: strings.Join(findings, "; "),
		FixHint: "preview with `" + strings.TrimSuffix(tempclean.CleanCommand, " --apply") + "`, then run `" + tempclean.CleanCommand + "`; the Go build cache is cleared with `go clean -cache`"}}
}

func policyFleetChecks() []Result {
	r := Result{Name: "policy_readable"}
	if err := policy.GlobalReadError(); err != nil {
		r.Status = StatusFail
		r.Message = "owner policy.toml unavailable, dispatch is refused in every project until repaired: " + err.Error()
		r.FixHint = "repair the owner policy.toml named above, or move it aside to restore the shipped defaults"
		return append([]Result{r}, accountParityChecks()...)
	}
	r.Status = StatusPass
	r.Message = "owner policy.toml readable (a missing file means the shipped default)"
	return append([]Result{r}, accountParityChecks()...)
}

// accountParityChecks reports named Claude account homes that lack what the
// default home has (settings.json, agents/, project memory). Nothing is
// returned when no named account exists, so a machine without accounts keeps
// its fleet list unchanged. Report only: it never copies.
func accountParityChecks() []Result {
	if agentaccount.NamedClaudeAccounts() == 0 {
		return nil
	}
	gaps, err := agentaccount.ClaudeParity()
	if err != nil {
		return []Result{{Name: "account_parity", Status: StatusSkip, Message: "could not compare Claude account homes"}}
	}
	if len(gaps) == 0 {
		return []Result{{Name: "account_parity", Status: StatusPass, State: "current",
			Message: "named Claude account homes match the default home"}}
	}
	var parts []string
	for _, g := range gaps {
		var what []string
		what = append(what, g.Missing...)
		if g.MemoryMissing > 0 {
			what = append(what, fmt.Sprintf("memory for %d of %d projects", g.MemoryMissing, g.MemoryTotal))
		}
		parts = append(parts, g.Account+" lacks "+strings.Join(what, ", "))
	}
	return []Result{{Name: "account_parity", Status: StatusSkip, StatusReason: ReasonStale, State: "stale",
		Message: strings.Join(parts, "; "),
		FixHint: "compare the named account home with the default home (~/.claude) and copy what is missing; nothing is copied automatically"}}
}

func checkResearchReproducibility(workingDir string) []Result {
	manifest := registry.ManifestPath(workingDir)
	if _, err := os.Stat(manifest); err != nil {
		return nil // polaris_manifest already owns this failure
	}
	reports, err := experiment.CheckManifestReproducibility(manifest)
	if err != nil {
		return []Result{{Name: "research_reproducibility", Status: StatusFail, Message: "cannot audit experiment declarations: " + err.Error()}}
	}
	results := make([]Result, 0, len(reports))
	for _, report := range reports {
		result := Result{Name: "research_reproducibility/" + report.Experiment, Status: StatusPass}
		var evidence []string
		for _, check := range report.Checks {
			if check.Status == experiment.ReproFail {
				result.Status = StatusFail
			}
			if check.Status == experiment.ReproFail || check.Status == experiment.ReproSkip {
				evidence = append(evidence, check.Name+": "+strings.Join(check.Evidence, "; "))
			}
		}
		if result.Status == StatusPass {
			result.Message = fmt.Sprintf("reproducible: %d checks satisfied", len(report.Checks))
			if len(evidence) > 0 {
				result.Message += " (" + strings.Join(evidence, " | ") + ")"
			}
		} else {
			result.Message = strings.Join(evidence, " | ")
			result.FixHint = "declare the missing experiment evidence or a reasoned reproducibility_opt_out in commandem.toml"
		}
		results = append(results, result)
	}
	return results
}

// checkPolarisManifest verifies the project carries its committed commandem
// contract (an in-repo commandem.toml). A registered project without one is
// tracked by the registry entry alone; scaffolding the manifest makes the
// contract explicit + version-controlled. Fixable.
func checkPolarisManifest(workingDir string) Result {
	r := Result{Name: "polaris_manifest"}
	if _, err := os.Stat(registry.ManifestPath(workingDir)); err == nil {
		r.Status = StatusPass
		r.Message = "commandem.toml present"
		return r
	}
	r.Status = StatusFail
	r.Message = "no commandem.toml (the committed commandem contract)"
	r.Fixable = true
	r.FixHint = "scaffold it: `commandem init` (or health --apply)"
	return r
}

// checkRoadmap verifies the project has a roadmap the app can surface: either
// structured [[mission]] entries in commandem.toml OR a ROADMAP.md doc (root or
// docs/). Fixable by seeding a starter Mission.
func checkRoadmap(workingDir string) Result {
	r := Result{Name: "roadmap"}
	m, err := registry.LoadManifest(workingDir)
	if err == nil && m.RoadmapErr != nil {
		r.Status = StatusFail
		r.Message = "partial roadmap: " + m.RoadmapErr.Error()
		return r
	}
	hasPhases := err == nil && len(m.Missions) > 0
	hasDoc := false
	for _, name := range []string{"ROADMAP.md", filepath.Join("docs", "ROADMAP.md")} {
		if _, err := os.Stat(filepath.Join(workingDir, name)); err == nil {
			hasDoc = true
			break
		}
	}
	switch {
	case hasPhases && hasDoc:
		r.Status = StatusPass
		r.Message = "roadmap present ([[mission]] + ROADMAP.md)"
	case hasPhases:
		r.Status = StatusPass
		r.Message = "roadmap present ([[mission]] entries)"
	case hasDoc:
		r.Status = StatusPass
		r.Message = "roadmap present (ROADMAP.md)"
	default:
		r.Status = StatusFail
		r.Message = "no roadmap (no [[mission]] entries and no ROADMAP.md)"
		r.Fixable = true
		r.FixHint = "seed one: `commandem roadmap <p> --add ...` (or health --apply)"
	}
	return r
}

// checkRoadmapCurrency flags a [[mission]] roadmap that names NO current work --
// no Mission in `now` or `next`. A maintained roadmap always points at what's
// being done and what's next; an all-`done`/`later` (or status-less) roadmap is
// the signature of one nobody updates as work ships. This is the audit half of
// "keep the roadmap current" (the CLAUDE.md standing directive is the rule).
// Deliberately SKIPS a project with no [[mission]] roadmap -- the presence check
// (checkRoadmap) owns that, and a ROADMAP.md-only project has no machine-
// readable status to judge. Not auto-fixable: which phase is current is a human
// call, so the hint points at the one command to run.
func checkRoadmapCurrency(workingDir string) Result {
	r := Result{Name: "roadmap_current"}
	m, err := registry.LoadManifest(workingDir)
	if err != nil || len(m.Missions) == 0 {
		r.Status = StatusSkip
		r.Message = "no [[mission]] roadmap to check currency of"
		return r
	}
	active := 0
	for _, p := range m.Missions {
		switch strings.ToLower(strings.TrimSpace(p.Status)) {
		case "now", "next":
			active++
		}
	}
	if active > 0 {
		r.Status = StatusPass
		r.Message = fmt.Sprintf("roadmap current (%d Mission(s) marked now/next)", active)
		if pref, err := roadmap.DesignPreference(m); err == nil && pref == "approve" {
			for i, p := range m.Missions {
				if p.Status != "now" {
					continue
				}
				d, err := roadmap.ReadDesign(workingDir, p.Design, i+1)
				if err != nil || d.Status != "approved" {
					r.Message += fmt.Sprintf("; Mission %d design unapproved", i+1)
				}
			}
		}
		return r
	}
	r.Status = StatusFail
	r.Message = "roadmap names no current work (no Mission is now/next) -- update it as you finish and plan Missions"
	r.FixHint = "mark what you're on: `commandem roadmap <p> --set N --status now` (or `--add` the next Mission)"
	return r
}

// detectProjectLang returns "go", "python", "js", or "" based on
// marker files in workingDir.
func detectProjectLang(workingDir string) string {
	markers := map[string]string{
		"go.mod":         "go",
		"pyproject.toml": "python",
		"setup.py":       "python",
		"package.json":   "js",
	}
	for file, lang := range markers {
		if _, err := os.Stat(filepath.Join(workingDir, file)); err == nil {
			return lang
		}
	}
	return ""
}

// ApplyFix attempts to auto-fix a failing check. Returns true if the
// fix was applied successfully. name is the registered project name (the
// brief fix composes per-project group + lessons content from it).
//
// A hook check that was QUIET-SKIPPED by posture (forge off / disabled by
// pref) but still has our marked copy installed comes in as StatusSkip +
// Fixable: the fix is REMOVAL of OUR copy only (never install, never a foreign
// copy). Install fixes are the StatusFail path; the phase-122 skip path routes
// to applyRemoveHook.
func ApplyFix(name, workingDir string, c *Result) bool {
	// Phase 122: a disabled/no-forge hook whose marked copy is still installed
	// is fixed by removing it, not installing it.
	if c.Status == StatusSkip {
		switch c.Name {
		case "linter_configured":
			return applyFixLinter(workingDir, c)
		case "claudemd_brief":
			return applyFixBrief(name, workingDir, c)
		case "roadmap_push_binding", "memory_capture_hook", "ticket_stamp_hook":
			return applyRemoveHook(c.Name, workingDir, c)
		}
		return false
	}
	switch c.Name {
	case "pre_commit_hooks":
		return applyFixPreCommit(workingDir, c)
	case "roadmap_push_binding":
		return applyFixRoadmapPushBinding(workingDir, c)
	case "memory_capture_hook":
		return applyFixMemoryCapture(workingDir, c)
	case "ticket_stamp_hook":
		return applyFixTicketStampHook(workingDir, c)
	case "gitignore":
		return applyFixGitignore(workingDir, c)
	case "claudemd_brief":
		return applyFixBrief(name, workingDir, c)
	case "linter_configured":
		return applyFixLinter(workingDir, c)
	case "large_files":
		return applyFixLargeFiles(workingDir, c)
	case "polaris_manifest":
		return applyFixPolarisManifest(workingDir, c)
	case "roadmap":
		return applyFixRoadmap(workingDir, c)
	}
	return false
}

// scaffoldManifest writes a starter commandem.toml at workingDir if one does not
// already exist, using the directory basename as the project name (the user
// edits + re-runs `commandem add .`). Returns nil if it already exists.
func scaffoldManifest(workingDir string) error {
	release, err := registry.LockRoadmap(workingDir)
	if err != nil {
		return err
	}
	defer release()
	return scaffoldManifestUnlocked(workingDir)
}

func scaffoldManifestUnlocked(workingDir string) error {
	path := registry.ManifestPath(workingDir)
	if _, err := os.Stat(path); err == nil {
		return nil // already present
	}
	name := filepath.Base(workingDir)
	content := fmt.Sprintf(registry.ManifestTemplate, name)
	return os.WriteFile(path, []byte(content), 0o644)
}

// applyFixPolarisManifest scaffolds the committed commandem.toml contract.
func applyFixPolarisManifest(workingDir string, c *Result) bool {
	if err := scaffoldManifest(workingDir); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: scaffold commandem.toml for %s: %v\n", workingDir, err)
		return false
	}
	c.Status = StatusPass
	c.Message = "commandem.toml scaffolded (edit it, then `commandem add .`)"
	fmt.Printf("    (applied) scaffolded commandem.toml in %s\n", workingDir)
	return true
}

// applyFixRoadmap seeds a starter [[mission]] so the project has a roadmap the
// app can surface. It ensures a manifest exists first (WriteMissions edits it in
// place), so it works even when run standalone.
func applyFixRoadmap(workingDir string, c *Result) bool {
	release, err := registry.LockRoadmap(workingDir)
	if err != nil {
		c.Message = "lock roadmap: " + err.Error()
		return false
	}
	defer release()
	if err := scaffoldManifestUnlocked(workingDir); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: seed roadmap for %s: %v\n", workingDir, err)
		return false
	}
	current, err := registry.LoadManifest(workingDir)
	if err != nil {
		c.Message = "read current roadmap: " + err.Error()
		return false
	}
	if current.RoadmapErr != nil {
		c.Message = "read current roadmap: " + current.RoadmapErr.Error()
		return false
	}
	if len(current.Missions) > 0 {
		c.Status = StatusPass
		c.Message = "roadmap already present; preserved current Missions"
		return false
	}
	starter := []registry.Mission{{
		Title:  "Define the roadmap",
		Status: "now",
		Note:   "Replace with real Missions: `commandem roadmap <project> --add ...`",
	}}
	if err := registry.WriteMissions(workingDir, starter); err != nil {
		// Includes the manifest_schema refusal: a manifest written by a newer
		// commandem is never reseeded by this binary.
		c.Message = "seed roadmap: " + err.Error()
		fmt.Fprintf(os.Stderr, "commandem: seed roadmap for %s: %v\n", workingDir, err)
		return false
	}
	c.Status = StatusPass
	c.Message = "seeded a starter [[mission]] (edit via `commandem roadmap`)"
	fmt.Printf("    (applied) seeded a starter roadmap Mission in %s\n", workingDir)
	return true
}

func applyFixPreCommit(workingDir string, c *Result) bool {
	precommitBin, err := exec.LookPath("pre-commit")
	if err != nil {
		fmt.Fprintf(os.Stderr,
			"commandem: cannot fix pre-commit hooks for %s: "+
				"`pre-commit` not on PATH\n", workingDir)
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, precommitBin, "install")
	cmd.Dir = workingDir
	out, err := cmd.CombinedOutput()
	if err != nil {
		fmt.Fprintf(os.Stderr,
			"commandem: `pre-commit install` in %s failed: %v\n%s\n",
			workingDir, err, out)
		return false
	}
	c.Status = StatusPass
	c.Message = "installed (applied)"
	fmt.Printf("    (applied) pre-commit install in %s\n", workingDir)
	return true
}

func applyFixGitignore(workingDir string, c *Result) bool {
	// Parse the missing patterns from the message.
	const prefix = "missing pattern(s): "
	if !strings.HasPrefix(c.Message, prefix) {
		// Unexpected message format (e.g. "no .gitignore").
		// For "no .gitignore" we create the file with relevant patterns.
		if c.Message != "no .gitignore" {
			return false
		}
	}

	var missing []string
	if strings.HasPrefix(c.Message, prefix) {
		raw := c.Message[len(prefix):]
		for _, p := range strings.Split(raw, ", ") {
			p = strings.TrimSpace(p)
			if p != "" {
				missing = append(missing, p)
			}
		}
	}

	gitignorePath := filepath.Join(workingDir, ".gitignore")
	existing, err := os.ReadFile(gitignorePath)
	if err != nil && !os.IsNotExist(err) {
		fmt.Fprintf(os.Stderr,
			"commandem: cannot read .gitignore in %s: %v\n", workingDir, err)
		return false
	}

	var b strings.Builder
	if len(existing) > 0 {
		b.Write(existing)
		// Ensure a blank line separator before our additions.
		content := string(existing)
		if !strings.HasSuffix(content, "\n\n") {
			if !strings.HasSuffix(content, "\n") {
				b.WriteString("\n")
			}
			b.WriteString("\n")
		}
	}

	if len(missing) == 0 {
		// "no .gitignore" case -- re-derive the relevant patterns.
		wantPatterns := []string{
			".build/", "node_modules/", "__pycache__/", "*.pyc", ".env",
		}
		for _, pat := range wantPatterns {
			if patternRelevant(workingDir, pat) {
				missing = append(missing, pat)
			}
		}
		if len(missing) == 0 {
			// Nothing relevant to add.
			return false
		}
	}

	for _, pat := range missing {
		b.WriteString(pat)
		b.WriteString("\n")
	}

	if err := store.WriteAtomic(gitignorePath, []byte(b.String()), 0o644); err != nil {
		fmt.Fprintf(os.Stderr,
			"commandem: write .gitignore in %s: %v\n", workingDir, err)
		return false
	}

	c.Status = StatusPass
	c.Message = "appended missing pattern(s) (applied)"
	fmt.Printf("    (applied) gitignore: appended %s in %s\n",
		strings.Join(missing, ", "), workingDir)
	return true
}

func applyFixLargeFiles(workingDir string, c *Result) bool {
	lfsBin, err := exec.LookPath("git-lfs")
	if err != nil {
		fmt.Fprintf(os.Stderr,
			"commandem: cannot fix large files for %s: `git-lfs` not on PATH\n", workingDir)
		return false
	}

	// Detect extensions of large files in the working tree.
	cmd := exec.Command("git", "ls-files", "-z")
	cmd.Dir = workingDir
	out, _ := cmd.Output()
	lfsPatterns := parseLFSPatterns(workingDir)
	seenExts := map[string]bool{}
	var extsToTrack []string

	files := strings.Split(string(out), "\x00")
	for _, f := range files {
		f = strings.TrimSpace(f)
		if f == "" {
			continue
		}
		ext := strings.ToLower(filepath.Ext(f))
		if seenExts[ext] {
			continue
		}

		fullPath := filepath.Join(workingDir, f)
		fi, err := os.Stat(fullPath)
		if err != nil {
			continue
		}

		shouldTrack := false
		if fi.Size() > int64(largeFileThreshold) {
			shouldTrack = true
		} else if knownLargeExts[ext] {
			shouldTrack = true
		}

		if shouldTrack && !isLFSTracked("*"+ext, lfsPatterns) {
			seenExts[ext] = true
			extsToTrack = append(extsToTrack, "*"+ext)
		}
	}

	if len(extsToTrack) == 0 {
		return false
	}

	// Run git lfs install (idempotent).
	installCmd := exec.Command(lfsBin, "install")
	installCmd.Dir = workingDir
	if installOut, err := installCmd.CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr,
			"commandem: `git lfs install` in %s failed: %v\n%s\n",
			workingDir, err, installOut)
		return false
	}

	// Track each extension.
	sort.Strings(extsToTrack)
	for _, ext := range extsToTrack {
		trackCmd := exec.Command("git", "lfs", "track", ext)
		trackCmd.Dir = workingDir
		if trackOut, err := trackCmd.CombinedOutput(); err != nil {
			fmt.Fprintf(os.Stderr,
				"commandem: `git lfs track %s` in %s failed: %v\n%s\n",
				ext, workingDir, err, trackOut)
			continue
		}
	}

	c.Status = StatusPass
	c.Message = fmt.Sprintf("LFS configured for %s (applied)", strings.Join(extsToTrack, ", "))
	fmt.Printf("    (applied) git lfs track %s in %s\n",
		strings.Join(extsToTrack, " "), workingDir)
	return true
}

// expectedBriefContent composes the standing-directives content the managed
// block SHOULD hold for one project, through the shared internal/brief path
// (group membership resolved here; best-effort -- a groups read error just
// composes group-less, matching what brief would then write too).
func expectedBriefContent(name, workingDir, directives string) string {
	gmap, _ := registry.GroupMap()
	return brief.ComposeForProject(name, workingDir, gmap[name], directives)
}

func expectedBriefContentWithoutLessons(name, workingDir, directives string) string {
	gmap, _ := registry.GroupMap()
	return brief.ComposeForProjectWithoutLessons(name, workingDir, gmap[name], directives)
}

func applyFixBrief(name, workingDir string, c *Result) bool {
	directives, _, err := brief.LoadOrScaffoldDirectives()
	if err != nil {
		return false
	}
	plan, err := brief.PlanGuidance(workingDir,
		expectedBriefContentWithoutLessons(name, workingDir, directives), false, false)
	if err != nil {
		*c = Result{Name: "claudemd_brief", Status: StatusFail, Message: "brief sync deferred: " + err.Error()}
		return false
	}
	written, err := plan.Apply(brief.WriteOrigin{Writer: "health_claudemd_fix", Trigger: "health_fix"})
	if err != nil {
		// Retain the shared fixed refusal instead of recomputing generic
		// stale/fixable state. A later error can follow successful renames;
		// failure is still failure, with its actual write count disclosed.
		*c = Result{Name: "claudemd_brief", Status: StatusFail,
			Message: fmt.Sprintf("brief sync deferred (written=%d): %v", written, err)}
		return false
	}
	*c = checkCLAUDEMDBrief(name, workingDir)
	if written > 0 && c.Status == StatusPass {
		if c.Message == briefLessonsOnlyCurrentMessage {
			c.Message = "brief synced (applied); recorded lessons retained (refresh explicitly with commandem brief --apply)"
		} else {
			c.Message = "brief synced (applied)"
		}
		return true
	}
	return false
}

func applyFixLinter(workingDir string, c *Result) bool {
	lang := detectProjectLang(workingDir)
	switch lang {
	case "python":
		target := filepath.Join(workingDir, "ruff.toml")
		if _, err := os.Stat(target); err == nil {
			// Already exists (shouldn't reach here, but guard).
			return false
		}
		content := "[lint]\nselect = [\"E\", \"F\", \"W\"]\n"
		if err := os.WriteFile(target, []byte(content), 0o644); err != nil {
			fmt.Fprintf(os.Stderr,
				"commandem: write ruff.toml in %s: %v\n", workingDir, err)
			return false
		}
		c.Status, c.StatusReason = StatusPass, ""
		c.Message = "ruff (applied)"
		fmt.Printf("    (applied) created ruff.toml in %s\n", workingDir)
		return true

	case "js":
		target := filepath.Join(workingDir, ".eslintrc.json")
		if _, err := os.Stat(target); err == nil {
			return false
		}
		content := "{\"extends\": [\"eslint:recommended\"]}\n"
		if err := os.WriteFile(target, []byte(content), 0o644); err != nil {
			fmt.Fprintf(os.Stderr,
				"commandem: write .eslintrc.json in %s: %v\n", workingDir, err)
			return false
		}
		c.Status, c.StatusReason = StatusPass, ""
		c.Message = "eslint (applied)"
		fmt.Printf("    (applied) created .eslintrc.json in %s\n", workingDir)
		return true

	default:
		// Go: go vet is built-in, nothing to scaffold.
		return false
	}
}

// isGitRepo reports whether dir is a git working tree (handles both a
// .git directory and the .nosync gitdir pointer file). A small private
// copy so the health checks don't couple to a cmd-layer helper.
func isGitRepo(dir string) bool {
	if dir == "" {
		return false
	}
	st, err := os.Stat(filepath.Join(dir, ".git"))
	if err != nil {
		return false
	}
	return st.Mode().IsRegular() || st.IsDir()
}
