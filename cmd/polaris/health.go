package main

// `polaris health` audits engineering hygiene across registered
// projects. Where `polaris doctor` checks registry health (stale
// working_dirs, toml drift), `polaris health` checks each project for
// best practices: pre-commit hooks, test coverage, linter config,
// trunk-based development, git hygiene, CLAUDE.md brief currency,
// and gitignore coverage.
//
// Default is dry-run (read-only). `--apply` auto-fixes what's fixable
// (currently: running `pre-commit install` when the tool is on PATH
// and the config exists). `--json` emits machine-readable output.
// An optional positional pattern narrows to one project.
//
// Findings are tracked in health.json (in the support dir) so
// first-seen / resolved-at timestamps survive across runs.

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/example-org/private-repo/internal/brief"
	"github.com/example-org/private-repo/internal/registry"
	"github.com/example-org/private-repo/internal/store"
	"github.com/example-org/private-repo/internal/support"
)

// healthResult is the outcome of a single check on a single project.
type healthResult struct {
	Name    string `json:"name"`
	Status  string `json:"status"` // "pass", "fail", "skip"
	Message string `json:"message"`
	Fixable bool   `json:"fixable,omitempty"`
	FixHint string `json:"fix_hint,omitempty"`
}

// healthProject collects all check results for one project.
type healthProject struct {
	ProjectName string         `json:"name"`
	WorkingDir  string         `json:"working_dir"`
	Passed      int            `json:"passed"`
	Total       int            `json:"total"`
	Checks      []healthResult `json:"checks"`
}

// ----- persistence (health.json) --------------------------------------

type healthFinding struct {
	Check      string     `json:"check"`
	Status     string     `json:"status"`
	Message    string     `json:"message"`
	Hash       string     `json:"hash"`
	FirstSeen  time.Time  `json:"first_seen"`
	ResolvedAt *time.Time `json:"resolved_at"`
}

type healthProjectState struct {
	LastAudit time.Time       `json:"last_audit"`
	Findings  []healthFinding `json:"findings"`
}

type healthState struct {
	SchemaVersion int                           `json:"schema_version"`
	Projects      map[string]healthProjectState `json:"projects"`
}

func healthStatePath() string { return support.Path("health.json") }

func loadHealthState() healthState {
	p := healthStatePath()
	if p == "" {
		return healthState{SchemaVersion: 1, Projects: map[string]healthProjectState{}}
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return healthState{SchemaVersion: 1, Projects: map[string]healthProjectState{}}
	}
	var hs healthState
	if err := json.Unmarshal(data, &hs); err != nil {
		return healthState{SchemaVersion: 1, Projects: map[string]healthProjectState{}}
	}
	if hs.Projects == nil {
		hs.Projects = map[string]healthProjectState{}
	}
	return hs
}

func saveHealthState(hs healthState) error {
	p := healthStatePath()
	if p == "" {
		return errors.New("could not resolve support dir")
	}
	data, err := json.MarshalIndent(hs, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal health state: %w", err)
	}
	return store.WriteAtomic(p, data, 0o644)
}

func findingHash(name, status, message string) string {
	h := sha256.Sum256([]byte(name + "\x00" + status + "\x00" + message))
	return fmt.Sprintf("%x", h[:8])
}

// updateFindings merges current check results into the persisted
// findings for a project. New failures get first_seen stamped; old
// failures that disappeared get resolved_at stamped.
func updateFindings(prev healthProjectState, checks []healthResult, now time.Time) healthProjectState {
	next := healthProjectState{
		LastAudit: now,
	}
	// Index previous findings by hash for lookup.
	prevByHash := map[string]*healthFinding{}
	for i := range prev.Findings {
		prevByHash[prev.Findings[i].Hash] = &prev.Findings[i]
	}
	// Current findings: carry forward first_seen or stamp new.
	currentHashes := map[string]bool{}
	for _, c := range checks {
		if c.Status == "pass" {
			continue
		}
		h := findingHash(c.Name, c.Status, c.Message)
		currentHashes[h] = true
		f := healthFinding{
			Check:   c.Name,
			Status:  c.Status,
			Message: c.Message,
			Hash:    h,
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

func checkPreCommitHooks(workingDir string) healthResult {
	r := healthResult{Name: "pre_commit_hooks"}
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
		r.Status = "skip"
		r.Message = "no .pre-commit-config.yaml"
		return r
	case configErr == nil && hookErr != nil:
		r.Status = "fail"
		r.Message = "config exists but hooks not installed"
		r.Fixable = true
		r.FixHint = "run `pre-commit install` in " + workingDir
		return r
	case configErr == nil && hookErr == nil:
		r.Status = "pass"
		r.Message = "installed"
		return r
	default:
		// Hook exists without config -- unusual but not a failure.
		r.Status = "pass"
		r.Message = "hook present (no config file)"
		return r
	}
}

func checkTestDirectory(workingDir string) healthResult {
	r := healthResult{Name: "test_files"}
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
				case ".go", ".py", ".js", ".ts", ".tsx", ".swift", ".rb":
					count++
				}
				return nil
			})
		}
	}

	if count == 0 {
		r.Status = "fail"
		r.Message = "no test files found"
	} else {
		r.Status = "pass"
		r.Message = fmt.Sprintf("%d test file(s) found", count)
	}
	return r
}

func checkLinterConfigured(workingDir string) healthResult {
	r := healthResult{Name: "linter_configured"}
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
		r.Status = "fail"
		r.Message = "no linter configuration found"
		// Fixable for Python and JS/TS projects (Go has go vet built-in).
		lang := detectProjectLang(workingDir)
		if lang == "python" || lang == "js" {
			r.Fixable = true
			r.FixHint = "run `polaris health --apply`"
		}
	} else {
		r.Status = "pass"
		r.Message = strings.Join(deduped, ", ")
	}
	return r
}

func checkTrunkBased(workingDir string) healthResult {
	r := healthResult{Name: "trunk_based"}

	if !isGitRepo(workingDir) {
		r.Status = "skip"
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
		r.Status = "skip"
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
		r.Status = "skip"
		r.Message = "could not list branches"
		return r
	}

	cutoff := time.Now().Add(-30 * 24 * time.Hour).Unix()
	var stale int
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
			stale++
		}
	}

	r.Status = "pass"
	r.Message = fmt.Sprintf("%s, %d stale branch(es)", primary, stale)
	if stale > 0 {
		r.Status = "fail"
		r.Message = fmt.Sprintf("%s, %d stale branch(es) (>30 days)", primary, stale)
	}
	return r
}

func checkGitClean(workingDir string) healthResult {
	r := healthResult{Name: "git_clean"}

	if !isGitRepo(workingDir) {
		r.Status = "skip"
		r.Message = "not a git repo"
		return r
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, "git", "-C", workingDir,
		"status", "--porcelain")
	out, err := cmd.Output()
	if err != nil {
		r.Status = "skip"
		r.Message = "could not run git status"
		return r
	}

	if strings.TrimSpace(string(out)) == "" {
		r.Status = "pass"
		r.Message = "clean"
	} else {
		lines := strings.Split(strings.TrimSpace(string(out)), "\n")
		r.Status = "fail"
		r.Message = fmt.Sprintf("%d uncommitted change(s)", len(lines))
	}
	return r
}

func checkCLAUDEMDBrief(workingDir string) healthResult {
	r := healthResult{Name: "claudemd_brief"}

	claudemd := filepath.Join(workingDir, "CLAUDE.md")
	existing, err := os.ReadFile(claudemd)
	if err != nil {
		if os.IsNotExist(err) {
			r.Status = "skip"
			r.Message = "no CLAUDE.md"
		} else {
			r.Status = "skip"
			r.Message = fmt.Sprintf("could not read CLAUDE.md: %v", err)
		}
		return r
	}

	// Load directives to render what the block should be.
	directives, _, loadErr := loadOrScaffoldDirectives()
	if loadErr != nil {
		r.Status = "skip"
		r.Message = "could not load directives"
		return r
	}
	block := brief.RenderBlock(directives)
	_, action := brief.Merge(string(existing), block)

	switch action {
	case brief.ActionInSync:
		r.Status = "pass"
		r.Message = "brief current"
	case brief.ActionSkip:
		r.Status = "fail"
		r.Message = "managed block has malformed markers"
		r.FixHint = "fix the markers manually, then run `polaris brief --apply`"
	default:
		r.Status = "fail"
		r.Message = fmt.Sprintf("brief out of date (would %s)", action)
		r.Fixable = true
		r.FixHint = "run `polaris health --apply`"
	}
	return r
}

func checkGitignore(workingDir string) healthResult {
	r := healthResult{Name: "gitignore"}

	gitignorePath := filepath.Join(workingDir, ".gitignore")
	data, err := os.ReadFile(gitignorePath)
	if err != nil {
		if os.IsNotExist(err) {
			r.Status = "fail"
			r.Message = "no .gitignore"
		} else {
			r.Status = "skip"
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
		r.Status = "fail"
		r.Message = fmt.Sprintf("missing pattern(s): %s", strings.Join(missing, ", "))
		r.Fixable = true
		r.FixHint = "run `polaris health --apply`"
	} else {
		r.Status = "pass"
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

func checkLargeFiles(workingDir string) healthResult {
	r := healthResult{Name: "large_files"}

	// List git-tracked files with their sizes.
	cmd := exec.Command("git", "ls-files", "-z")
	cmd.Dir = workingDir
	out, err := cmd.Output()
	if err != nil {
		r.Status = "skip"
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
		r.Status = "fail"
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
			r.FixHint = "run `polaris health --apply` to set up .gitattributes + LFS"
		}
		return r
	}

	if len(unlfsExts) > 0 && !hasLFS {
		r.Status = "fail"
		sort.Strings(unlfsExts)
		r.Message = fmt.Sprintf("large-file extensions present without LFS: %s",
			strings.Join(unlfsExts, ", "))
		if _, err := exec.LookPath("git-lfs"); err == nil {
			r.Fixable = true
			r.FixHint = "run `polaris health --apply` to set up .gitattributes + LFS"
		}
		return r
	}

	if hasLFS {
		r.Status = "pass"
		r.Message = "LFS configured"
	} else {
		r.Status = "pass"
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

func checkBackupStatus(workingDir string) healthResult {
	r := healthResult{Name: "backup_status"}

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
		r.Status = "fail"
		r.Message = "no backup coverage detected (no iCloud, no Time Machine, no git remote)"
		return r
	}

	r.Status = "pass"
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

func cmdHealth(args []string) int {
	flagSet := flag.NewFlagSet("health", flag.ContinueOnError)
	flagSet.Usage = func() {
		fmt.Fprintln(flagSet.Output(),
			"Usage: polaris health [pattern] [--json] [--apply]")
		fmt.Fprintln(flagSet.Output(),
			"  Audits engineering hygiene across registered projects.")
		fmt.Fprintln(flagSet.Output(),
			"  Default: dry-run. --apply auto-fixes what's fixable.")
		flagSet.PrintDefaults()
	}
	asJSON := flagSet.Bool("json", false,
		"Machine-readable JSON output.")
	apply := flagSet.Bool("apply", false,
		"Auto-fix what's fixable (e.g. install pre-commit hooks).")
	tag := flagSet.String("tag", "", "Filter to projects with this tag.")
	group := flagSet.String("group", "", "Filter to projects in this group.")
	if err := flagSet.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	configs, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: load registry: %v\n", err)
		return 1
	}
	configs = filterConfigsByGroup(filterConfigsByTag(configs, *tag), *group)
	if len(configs) == 0 {
		fmt.Println("polaris: no registered projects (`polaris add <path>`).")
		return 0
	}

	// Optional pattern filter.
	positional := flagSet.Args()
	if len(positional) > 1 {
		fmt.Fprintln(os.Stderr,
			"polaris: `polaris health` takes at most one pattern argument.")
		return 2
	}
	if len(positional) == 1 {
		pattern := strings.ToLower(positional[0])
		var filtered []registry.ProjectConfig
		for _, c := range configs {
			lower := strings.ToLower(c.Name)
			if lower == pattern || strings.Contains(lower, pattern) {
				filtered = append(filtered, c)
			}
		}
		if len(filtered) == 0 {
			fmt.Fprintf(os.Stderr,
				"polaris: no project matching %q.\n", positional[0])
			return 1
		}
		configs = filtered
	}

	// Run checks in parallel per project.
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	type indexedResult struct {
		idx int
		hp  healthProject
	}
	var (
		mu      sync.Mutex
		results []indexedResult
	)
	g, _ := errgroup.WithContext(ctx)
	g.SetLimit(8)
	for i, c := range configs {
		i, c := i, c
		g.Go(func() error {
			hp := runProjectChecks(c)
			mu.Lock()
			results = append(results, indexedResult{idx: i, hp: hp})
			mu.Unlock()
			return nil
		})
	}
	_ = g.Wait()

	// Sort by original registry order.
	sort.Slice(results, func(a, b int) bool {
		return results[a].idx < results[b].idx
	})
	projectResults := make([]healthProject, len(results))
	for i, r := range results {
		projectResults[i] = r.hp
	}

	// Apply fixes if requested.
	fixCount := 0
	if *apply {
		for i := range projectResults {
			for j := range projectResults[i].Checks {
				c := &projectResults[i].Checks[j]
				if c.Fixable && c.Status == "fail" {
					if applyFix(projectResults[i].WorkingDir, c) {
						fixCount++
					}
				}
			}
		}
	}

	// Update persisted state under a cross-process lock. The menubar
	// shells `polaris health --json` (which writes here) concurrently
	// with any CLI run, so an unlocked load-merge-save would lose
	// first_seen/resolved_at stamps (last-writer-wins). Load inside the
	// lock so the merge sees fresh state.
	now := time.Now()
	if err := store.WithLock(healthStatePath(), func() error {
		hs := loadHealthState()
		for _, hp := range projectResults {
			prev := hs.Projects[hp.ProjectName]
			hs.Projects[hp.ProjectName] = updateFindings(prev, hp.Checks, now)
		}
		return saveHealthState(hs)
	}); err != nil {
		fmt.Fprintf(os.Stderr, "polaris: save health state: %v\n", err)
		// Non-fatal; continue to print results.
	}

	// Count totals.
	totalChecks := 0
	anyFail := false
	for _, hp := range projectResults {
		totalChecks += hp.Total
		if hp.Passed < hp.Total {
			anyFail = true
		}
	}

	// Output.
	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(map[string]any{
			"projects": projectResults,
		}); err != nil {
			fmt.Fprintf(os.Stderr, "polaris: encode json: %v\n", err)
			return 1
		}
		if anyFail {
			return 1
		}
		return 0
	}

	fmt.Printf("polaris: health audit -- %d project(s), %d checks\n\n",
		len(projectResults), totalChecks)
	for _, hp := range projectResults {
		fmt.Printf("  %-28s %d/%d pass\n", hp.ProjectName, hp.Passed, hp.Total)
		for _, c := range hp.Checks {
			glyph := glyphFor(c.Status)
			fmt.Printf("    %s %s\n", glyph, checkLabel(c))
		}
		fmt.Println()
	}

	if fixCount > 0 {
		fmt.Printf("polaris: applied %d fix(es). Re-run `polaris health` to confirm.\n", fixCount)
	} else if *apply {
		fmt.Println("polaris: --apply: nothing fixable to apply.")
	}

	if anyFail {
		return 1
	}
	return 0
}

// runProjectChecks runs all health checks on a single project.
func runProjectChecks(c registry.ProjectConfig) healthProject {
	hp := healthProject{
		ProjectName: c.Name,
		WorkingDir:  c.WorkingDir,
	}

	// Skip projects whose working dir is missing.
	if fi, err := os.Stat(c.WorkingDir); err != nil || !fi.IsDir() {
		hp.Checks = append(hp.Checks, healthResult{
			Name: "working_dir", Status: "skip",
			Message: "working directory missing",
		})
		hp.Total = 1
		return hp
	}

	checks := []healthResult{
		checkPreCommitHooks(c.WorkingDir),
		checkTestDirectory(c.WorkingDir),
		checkLinterConfigured(c.WorkingDir),
		checkTrunkBased(c.WorkingDir),
		checkGitClean(c.WorkingDir),
		checkCLAUDEMDBrief(c.WorkingDir),
		checkGitignore(c.WorkingDir),
		checkLargeFiles(c.WorkingDir),
		checkBackupStatus(c.WorkingDir),
	}

	hp.Checks = checks
	hp.Total = len(checks)
	for _, ch := range checks {
		if ch.Status == "pass" {
			hp.Passed++
		}
	}
	return hp
}

func glyphFor(status string) string {
	switch status {
	case "pass":
		return "[ok]"
	case "fail":
		return "[!]"
	case "skip":
		return "[-]"
	default:
		return "[?]"
	}
}

// checkLabel formats a check result for human display.
func checkLabel(c healthResult) string {
	// Map internal check names to human-readable labels.
	labels := map[string]string{
		"pre_commit_hooks":  "pre-commit hooks",
		"test_files":        "test files",
		"linter_configured": "linter configured",
		"trunk_based":       "trunk-based",
		"git_clean":         "git",
		"claudemd_brief":    "CLAUDE.md brief",
		"gitignore":         "gitignore",
		"large_files":       "large files",
		"backup_status":     "backup",
		"working_dir":       "working directory",
	}
	label := labels[c.Name]
	if label == "" {
		label = c.Name
	}
	return fmt.Sprintf("%s: %s", label, c.Message)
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

// applyFix attempts to auto-fix a failing check. Returns true if the
// fix was applied successfully.
func applyFix(workingDir string, c *healthResult) bool {
	switch c.Name {
	case "pre_commit_hooks":
		return applyFixPreCommit(workingDir, c)
	case "gitignore":
		return applyFixGitignore(workingDir, c)
	case "claudemd_brief":
		return applyFixBrief(workingDir, c)
	case "linter_configured":
		return applyFixLinter(workingDir, c)
	case "large_files":
		return applyFixLargeFiles(workingDir, c)
	}
	return false
}

func applyFixPreCommit(workingDir string, c *healthResult) bool {
	precommitBin, err := exec.LookPath("pre-commit")
	if err != nil {
		fmt.Fprintf(os.Stderr,
			"polaris: cannot fix pre-commit hooks for %s: "+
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
			"polaris: `pre-commit install` in %s failed: %v\n%s\n",
			workingDir, err, out)
		return false
	}
	c.Status = "pass"
	c.Message = "installed (applied)"
	fmt.Printf("    (applied) pre-commit install in %s\n", workingDir)
	return true
}

func applyFixGitignore(workingDir string, c *healthResult) bool {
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
			"polaris: cannot read .gitignore in %s: %v\n", workingDir, err)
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
			"polaris: write .gitignore in %s: %v\n", workingDir, err)
		return false
	}

	c.Status = "pass"
	c.Message = "appended missing pattern(s) (applied)"
	fmt.Printf("    (applied) gitignore: appended %s in %s\n",
		strings.Join(missing, ", "), workingDir)
	return true
}

func applyFixLargeFiles(workingDir string, c *healthResult) bool {
	lfsBin, err := exec.LookPath("git-lfs")
	if err != nil {
		fmt.Fprintf(os.Stderr,
			"polaris: cannot fix large files for %s: `git-lfs` not on PATH\n", workingDir)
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
			"polaris: `git lfs install` in %s failed: %v\n%s\n",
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
				"polaris: `git lfs track %s` in %s failed: %v\n%s\n",
				ext, workingDir, err, trackOut)
			continue
		}
	}

	c.Status = "pass"
	c.Message = fmt.Sprintf("LFS configured for %s (applied)", strings.Join(extsToTrack, ", "))
	fmt.Printf("    (applied) git lfs track %s in %s\n",
		strings.Join(extsToTrack, " "), workingDir)
	return true
}

func applyFixBrief(workingDir string, c *healthResult) bool {
	directives, _, loadErr := loadOrScaffoldDirectives()
	if loadErr != nil {
		fmt.Fprintf(os.Stderr,
			"polaris: cannot load directives for brief fix: %v\n", loadErr)
		return false
	}

	claudemd := filepath.Join(workingDir, "CLAUDE.md")
	existing := ""
	if b, err := os.ReadFile(claudemd); err == nil {
		existing = string(b)
	} else if !os.IsNotExist(err) {
		fmt.Fprintf(os.Stderr,
			"polaris: cannot read CLAUDE.md in %s: %v\n", workingDir, err)
		return false
	}

	block := brief.RenderBlock(directives)
	next, action := brief.Merge(existing, block)

	if action == brief.ActionInSync || action == brief.ActionSkip {
		return false
	}

	if err := atomicWrite(claudemd, []byte(next)); err != nil {
		fmt.Fprintf(os.Stderr,
			"polaris: write CLAUDE.md in %s: %v\n", workingDir, err)
		return false
	}

	c.Status = "pass"
	c.Message = "brief synced (applied)"
	fmt.Printf("    (applied) CLAUDE.md brief %s in %s\n", action, workingDir)
	return true
}

func applyFixLinter(workingDir string, c *healthResult) bool {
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
				"polaris: write ruff.toml in %s: %v\n", workingDir, err)
			return false
		}
		c.Status = "pass"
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
				"polaris: write .eslintrc.json in %s: %v\n", workingDir, err)
			return false
		}
		c.Status = "pass"
		c.Message = "eslint (applied)"
		fmt.Printf("    (applied) created .eslintrc.json in %s\n", workingDir)
		return true

	default:
		// Go: go vet is built-in, nothing to scaffold.
		return false
	}
}
