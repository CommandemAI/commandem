package main

// `commandem scan` discovers git repositories under a directory tree and
// registers them in bulk. It is the onboarding flow for new users:
// instead of running `commandem init` + `commandem add` for each project,
// `commandem scan ~/Code` finds every repo and registers them in one pass.
//
// Discovery walks the tree up to --depth levels (default 2), looking
// for entries that contain a `.git` directory or a gitdir pointer file.
// Nested repos (a repo inside another repo) are skipped by not recursing
// into a directory once it is identified as a repo. Repos already
// tracked in commandem's registry are also skipped (matched by working_dir).
//
// For each discovered repo, scan writes a commandem.toml manifest (if one
// does not already exist) and a minimal registry entry (name +
// working_dir). The user can later fill in mode-specific fields
// (check_command / process_pattern) and re-run `commandem add` to re-sync.
//
// `--json` is the review-screen contract: it discovers candidates (git
// repos AND conservatively-detected non-git project folders, "workspace"
// kind) and ALWAYS behaves like a dry-run -- it registers nothing, even
// without --dry-run -- so a caller (the menubar's Import sheet) can render
// a selectable list before anything is written. `--only <path>` (repeatable)
// or `--select-file` (newline paths on stdin) then registers EXACTLY the
// caller's selection, through the same manifest/check-detection path as the
// bulk flow.

import (
	"bufio"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/cache"
	"github.com/CommandemAI/commandem/internal/lowpri"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/store"
)

// scanSchemaVersion is the `commandem scan --json` wire schema. Bump only on
// a breaking change (a renamed/removed field an existing consumer parses);
// an additive field does not bump it.
const scanSchemaVersion = 1

// scanDetected is a candidate's best-guess build tooling, surfaced so a
// review screen can show it without the caller re-deriving it.
type scanDetected struct {
	CheckCommand string `json:"check_command,omitempty"`
	Language     string `json:"language,omitempty"`
}

// scanCandidateOut is one row of the `--json` review list.
type scanCandidateOut struct {
	Path              string       `json:"path"`
	Name              string       `json:"name"`
	Kind              string       `json:"kind"` // "git" | "workspace"
	AlreadyRegistered bool         `json:"already_registered"`
	Detected          scanDetected `json:"detected,omitempty"`
	DefaultSelected   bool         `json:"default_selected"`
	Reason            string       `json:"reason"`
}

// scanJSONOut is the top-level `--json` discovery object.
type scanJSONOut struct {
	SchemaVersion int                `json:"schema_version"`
	Root          string             `json:"root"`
	Candidates    []scanCandidateOut `json:"candidates"`
}

// scanApplyResult is the `--json` object printed after an explicit-selection
// registration (--only / --select-file). All three result arrays are
// ALWAYS present, even when empty (`[]`, never an omitted key or `null`) --
// a strict JSON consumer (the Swift menubar's Import sheet) must never hit
// a missing-key error just because nothing happened to land in one of
// them. nonNilStrings is what guarantees that at every call site.
type scanApplyResult struct {
	SchemaVersion     int      `json:"schema_version"`
	Registered        []string `json:"registered"`
	AlreadyRegistered []string `json:"already_registered"`
	Failed            []string `json:"failed"`
	WithCheckCommand  int      `json:"with_check_command"`
}

func cmdScan(cmd *cobra.Command, args []string) int {
	scanPath, _ := cmd.Flags().GetString("path")
	depthStr, _ := cmd.Flags().GetString("depth")
	autoYes, _ := cmd.Flags().GetBool("yes")
	dryRun, _ := cmd.Flags().GetBool("dry-run")
	jsonOut, _ := cmd.Flags().GetBool("json")
	only, _ := cmd.Flags().GetStringSlice("only")
	selectFile, _ := cmd.Flags().GetBool("select-file")

	maxDepth, err := strconv.Atoi(depthStr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: invalid --depth %q: %v\n", depthStr, err)
		return 2
	}

	// The directory may be given as a positional argument or with --path.
	if len(args) > 1 {
		fmt.Fprintln(os.Stderr,
			"commandem: `commandem scan` takes one directory (positional or --path).")
		return 2
	}
	if len(args) == 1 {
		if scanPath != "" && scanPath != args[0] {
			fmt.Fprintf(os.Stderr,
				"commandem: scan got two different directories (%s and --path %s); give one.\n", args[0], scanPath)
			return 2
		}
		scanPath = args[0]
	}

	// A tree scan + bulk registration is BATCH work: self-demote so repo
	// discovery across a whole code tree cannot starve the GUI (the
	// 2026-08-14 saturation wedge class).
	// At a terminal the success line is noise before the y/N prompt; piped
	// output and refusals keep the disclosure.
	if stderrIsTerminal() && !jsonOut {
		lowpri.DemoteQuiet("repo scan")
	} else {
		lowpri.Demote("repo scan")
	}

	// Explicit-selection mode: --only / --select-file register EXACTLY the
	// given paths through the same registration path as the bulk flow,
	// bypassing discovery and the confirmation prompt (the caller -- a
	// review screen the user already confirmed selections on -- IS the
	// confirmation). Checked BEFORE --path is resolved/stat'd: this mode
	// needs no scan root at all (the app already has its selection).
	if selectFile {
		scanner := bufio.NewScanner(os.Stdin)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line != "" {
				only = append(only, line)
			}
		}
	}
	if len(only) > 0 {
		existing, err := registry.Load()
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: load registry: %v\n", err)
			return 1
		}
		return cmdScanApply(only, existing, scanPath, dryRun, jsonOut)
	}

	root := scanPath
	if root == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: resolve home dir: %v\n", err)
			return 1
		}
		root = filepath.Join(home, "Code")
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	root = abs

	info, err := os.Stat(root)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if !info.IsDir() {
		fmt.Fprintf(os.Stderr, "commandem: %s is not a directory\n", root)
		return 1
	}

	// Load existing registry to skip already-tracked projects.
	existing, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: load registry: %v\n", err)
		return 1
	}
	tracked := make(map[string]bool, len(existing))
	for _, c := range existing {
		tracked[c.WorkingDir] = true
	}

	// Discovery mode.
	candidates := discoverCandidates(root, maxDepth)

	if jsonOut {
		out := scanJSONOut{SchemaVersion: scanSchemaVersion, Root: root, Candidates: []scanCandidateOut{}}
		for _, c := range candidates {
			out.Candidates = append(out.Candidates, scanCandidateToOut(c, tracked))
		}
		return emitJSON(out)
	}

	// Existing textual flow stays git-only (backward compatible): workspace
	// (non-git) candidates are a `--json` review-screen concept only.
	var repos []string
	for _, c := range candidates {
		if c.Kind == "git" {
			repos = append(repos, c.Path)
		}
	}
	if len(repos) == 0 {
		fmt.Fprintln(os.Stderr, "commandem: no git repositories found.")
		fmt.Fprintln(os.Stderr, "commandem: try: commandem scan --path <dir> --depth 3")
		return 0
	}

	// Partition into new vs already tracked.
	var newRepos []string
	skipped := 0
	for _, r := range repos {
		if tracked[r] {
			skipped++
			continue
		}
		newRepos = append(newRepos, r)
	}

	if len(newRepos) == 0 {
		fmt.Fprintf(os.Stderr,
			"commandem: found %d repo(s), all already registered.\n", len(repos))
		return 0
	}

	// Detect a sensible check_command per repo (Go/Rust/Node/Python/Make), so
	// scanned projects are CI-aware out of the box instead of bare name+dir.
	detected := make(map[string]string, len(newRepos))
	withCheck := 0
	for _, r := range newRepos {
		if cc := detectCheckCommand(r); cc != "" {
			detected[r] = cc
			withCheck++
		}
	}

	fmt.Fprintf(os.Stderr, "commandem: found %d repo(s), %d new, %d already registered.\n",
		len(repos), len(newRepos), skipped)
	fmt.Fprintln(os.Stderr, "")
	for _, r := range newRepos {
		if cc := detected[r]; cc != "" {
			fmt.Fprintf(os.Stderr, "  %s  (check: %s)\n", r, cc)
		} else {
			fmt.Fprintf(os.Stderr, "  %s\n", r)
		}
	}
	fmt.Fprintln(os.Stderr, "")

	if dryRun {
		fmt.Printf("commandem: dry run -- would register %d project(s) (%d with a detected check_command). Re-run without --dry-run to apply.\n",
			len(newRepos), withCheck)
		return 0
	}

	if !autoYes {
		fmt.Fprintf(os.Stderr, "Register %d project(s)? [y/N] ", len(newRepos))
		scanner := bufio.NewScanner(os.Stdin)
		if !scanner.Scan() {
			return 1
		}
		answer := strings.TrimSpace(strings.ToLower(scanner.Text()))
		if answer != "y" && answer != "yes" {
			fmt.Fprintln(os.Stderr, "commandem: cancelled.")
			return 0
		}
	}

	reserved := newSlugReservations(existing)
	var registeredPaths []string
	for _, repoDir := range newRepos {
		if err := reserveSlug(reserved, repoDir); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: register %s: %v\n", filepath.Base(repoDir), err)
			continue
		}
		if _, err := registerDiscoveredProject(repoDir); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: register %s: %v\n", filepath.Base(repoDir), err)
			continue
		}
		registeredPaths = append(registeredPaths, repoDir)
	}
	registered := len(registeredPaths)

	if registered > 0 {
		cache.Invalidate() // refresh a running stream/sidebar promptly (see cmdAdd)
	}
	fmt.Printf("commandem: registered %d project(s) (%d with a detected check_command), skipped %d (already tracked).\n",
		registered, withCheck, skipped)
	if registered > 0 {
		fmt.Println("commandem: ready -- `commandem status` shows git/PR/claude state now,")
		fmt.Println("  and `commandem open <project>` / `commandem chat <project>` work.")
		fmt.Println("  Detected check_commands are a best guess -- edit commandem.toml to refine,")
		fmt.Println("  then `commandem add <path>` to re-sync.")
	}
	fmt.Println("commandem: already use claude in other repos? `commandem import` registers those too.")
	return 0
}

// cmdScanApply registers exactly the given paths (the explicit-selection
// path, driven by --only / --select-file). It reuses registerDiscoveredProject
// -- the same manifest-write + minimal-registry-entry path the bulk flow
// above uses -- so a project registered via the review screen is
// indistinguishable from one registered via the prompt flow. --dry-run
// previews without writing; --json emits a machine-readable result.
//
// existing is the full registry snapshot (not just a tracked-path set): it
// backs BOTH the already-registered skip AND the slug-collision guard below,
// which needs every registered project's NAME, not only its working_dir.
//
// scanPath is cmdScan's raw --path flag value (possibly ""). --only used to
// ignore --path entirely; now, when --path is non-empty, every --only
// selection is required to live inside it -- a caller that scoped a review
// screen to one directory can no longer have a selection from outside it
// sneak through.
//
// Every input path is CANONICALIZED (filepath.Abs + filepath.EvalSymlinks)
// before anything else: a symlink and its realpath, or a relative and an
// absolute spelling of the same directory, must resolve to the identical
// string so they dedupe against each other and against the registry's
// existing working_dirs (also canonicalized the same way) instead of
// registering the same project twice. A path that does not resolve to an
// existing directory -- the exit-code-lie bug this fixes -- lands in
// `failed` with a named reason instead of silently vanishing from every
// list while the process still exits 0.
func cmdScanApply(paths []string, existing []registry.ProjectConfig, scanPath string, dryRun, jsonOut bool) int {
	tracked := make(map[string]bool, len(existing))
	for _, c := range existing {
		tracked[canonicalizeBestEffort(c.WorkingDir)] = true
	}

	home := ""
	if h, err := os.UserHomeDir(); err == nil {
		home = canonicalizeBestEffort(h)
	}
	var scopeRoot string
	if scanPath != "" {
		scopeRoot = canonicalizeBestEffort(scanPath)
	}

	var toRegister []string
	var alreadyRegistered []string
	var failed []string
	seenThisBatch := make(map[string]bool, len(paths))
	for _, p := range paths {
		canon, err := resolveOnlyPath(p)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %s: %v\n", p, err)
			failed = append(failed, p)
			continue
		}
		if reason := scanOnlyRefusal(canon, home, scopeRoot); reason != "" {
			fmt.Fprintf(os.Stderr, "commandem: %s: refused -- %s\n", canon, reason)
			failed = append(failed, canon)
			continue
		}
		if tracked[canon] || seenThisBatch[canon] {
			alreadyRegistered = append(alreadyRegistered, canon)
			continue
		}
		seenThisBatch[canon] = true
		toRegister = append(toRegister, canon)
	}

	if dryRun {
		if jsonOut {
			return emitJSON(scanApplyResult{
				SchemaVersion:     scanSchemaVersion,
				Registered:        []string{},
				AlreadyRegistered: nonNilStrings(alreadyRegistered),
				Failed:            nonNilStrings(failed),
			})
		}
		fmt.Printf("commandem: dry run -- would register %d project(s), %d already registered, %d refused.\n",
			len(toRegister), len(alreadyRegistered), len(failed))
		return 0
	}

	// reserved seeds the slug-collision guard from every ALREADY-registered
	// project's name, then grows as toRegister is processed -- so two
	// candidates in THIS batch that share a folder basename (teamA/widget,
	// teamB/widget: both slug to "widget.toml") collide with each other too,
	// not just with a pre-existing project. Without this, the second write
	// silently overwrites the first's registry .toml (same output path),
	// which is data loss with no error anywhere -- a real bug a reviewer
	// caught and test TestScanOnly_DistinctFoldersSameBasenameDoNotCollide
	// pins.
	reserved := newSlugReservations(existing)
	// failed already holds any paths refused during validation above (the
	// exit-code-lie fix) -- APPEND to it here, never redeclare it, or a
	// validation-stage refusal would be silently dropped from the final
	// JSON body.
	var registered []string
	withCheck := 0
	for _, p := range toRegister {
		if err := reserveSlug(reserved, p); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: register %s: %v\n", filepath.Base(p), err)
			failed = append(failed, p)
			continue
		}
		checkCmd, err := registerDiscoveredProject(p)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: register %s: %v\n", filepath.Base(p), err)
			failed = append(failed, p)
			continue
		}
		if checkCmd != "" {
			withCheck++
		}
		registered = append(registered, p)
	}

	if len(registered) > 0 {
		cache.Invalidate()
	}

	if jsonOut {
		// The exit code must agree with the JSON body: a caller that checks
		// only the process exit code (the common case) must never read "0"
		// as "every selection was registered" while `failed` is non-empty --
		// a reviewer-caught bug (TestScanOnlyJSON_ExitCodeReflectsPerItemFailures).
		// emitJSON's own return is reserved for an ENCODE failure; a non-empty
		// `failed` always forces exit 1 regardless.
		if code := emitJSON(scanApplyResult{
			SchemaVersion:     scanSchemaVersion,
			Registered:        nonNilStrings(registered),
			AlreadyRegistered: nonNilStrings(alreadyRegistered),
			Failed:            nonNilStrings(failed),
			WithCheckCommand:  withCheck,
		}); code != 0 {
			return code
		}
		if len(failed) > 0 {
			return 1
		}
		return 0
	}

	fmt.Printf("commandem: registered %d project(s) (%d with a detected check_command), %d already registered, %d failed.\n",
		len(registered), withCheck, len(alreadyRegistered), len(failed))
	if len(failed) > 0 {
		return 1
	}
	return 0
}

// newSlugReservations seeds a slug->working_dir reservation map from every
// already-registered project, so a newly discovered folder that happens to
// share a basename with an EXISTING project (not just another candidate in
// the same batch) is also caught as a collision rather than silently
// overwriting that unrelated project's registry entry.
func newSlugReservations(existing []registry.ProjectConfig) map[string]string {
	reserved := make(map[string]string, len(existing))
	for _, c := range existing {
		// slugFromName (not registry.Slug) -- it's the function
		// registerMinimal actually uses to name the output .toml, and the
		// two algorithms, while equivalent today, are kept independently
		// editable (doctor.go's own comment says to keep them in sync
		// manually); matching THIS file's writer is what matters here.
		reserved[slugFromName(c.Name)] = c.WorkingDir
	}
	return reserved
}

// reserveSlug claims path's registry slug (derived from its folder
// basename, the same name registerDiscoveredProject will register under) in
// reserved, or returns an error naming the collision if another working_dir
// already holds that slug. Reserving BEFORE registerDiscoveredProject runs
// means a later path in the same batch that collides with an EARLIER one
// (not just a pre-existing registered project) is caught too -- two
// candidates that share a folder basename slug to the identical
// "<slug>.toml" registry file, and without this check the second
// registration would silently clobber the first's entry.
func reserveSlug(reserved map[string]string, path string) error {
	name := filepath.Base(path)
	slug := slugFromName(name)
	if slug == "" {
		return fmt.Errorf("project name %q (from %s) has an empty registry slug", name, path)
	}
	if wd, ok := reserved[slug]; ok && wd != path {
		return fmt.Errorf("registry slug collision: %s and %s both map to %s.toml (same folder name) -- "+
			"rename one of the folders, or register it manually with a distinct name via `commandem init` + `commandem add`",
			wd, path, slug)
	}
	reserved[slug] = path
	return nil
}

func nonNilStrings(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// resolveOnlyPath canonicalizes one --only argument: absolute, with every
// symlink resolved (filepath.Abs + filepath.EvalSymlinks), and REQUIRED to
// exist as a directory. EvalSymlinks itself fails on a nonexistent path, so
// that case -- and a path that resolves to a regular file -- both return an
// error here rather than silently falling back to the unresolved string.
// This is the fix for the exit-code lie: the caller puts the error into
// `failed` with a named reason instead of dropping the path from every list
// while the process still exits 0.
func resolveOnlyPath(p string) (string, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	canon, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(canon)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%s: not a directory", canon)
	}
	return canon, nil
}

// canonicalizeBestEffort resolves p the same way resolveOnlyPath does
// (Abs + EvalSymlinks), but for paths that are NOT themselves subject to
// --only's existence/directory validation -- an existing registry entry's
// working_dir, or the --path scope root -- so it degrades to Abs+Clean
// rather than erroring when EvalSymlinks fails (e.g. a registry entry whose
// directory was since deleted must still participate in dedupe by plain
// path comparison, not disappear from the tracked set).
func canonicalizeBestEffort(p string) string {
	abs, err := filepath.Abs(p)
	if err != nil {
		return filepath.Clean(p)
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		return real
	}
	return filepath.Clean(abs)
}

// pathWithin reports whether candidate is root itself or nested under it.
// Both arguments are expected to already be canonicalized (Abs +
// EvalSymlinks), so this is a pure filepath.Rel check with no further
// filesystem access, and it agrees regardless of trailing separators or
// symlink indirection on either side.
func pathWithin(root, candidate string) bool {
	if root == candidate {
		return true
	}
	rel, err := filepath.Rel(root, candidate)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// scanOnlyRefusal returns a non-empty, human-readable reason canon must be
// refused as an --only target, or "" if it is acceptable. canon is expected
// to already be resolveOnlyPath's canonical form (existing directory,
// symlinks resolved). home is the canonicalized $HOME (or "" if it could
// not be resolved, in which case the guard is skipped); scopeRoot is the
// canonicalized --path scope, or "" when --path was not given (no scope
// restriction).
//
// Checked in priority order: the $HOME/ancestor-of-$HOME safety guard
// outranks everything (even a directory that happens to look like a real
// project must never be registered if it IS or CONTAINS the user's whole
// home directory), then the candidate predicate (the same strict
// isGitRepoStrict / isLikelyWorkspace rule discoverCandidates uses -- a
// plain folder a caller merely NAMED is not a discovery candidate just
// because they named it), then the --path scope.
func scanOnlyRefusal(canon, home, scopeRoot string) string {
	if home != "" && pathWithin(canon, home) {
		switch {
		case canon == home:
			return "refusing to register $HOME itself"
		case canon == string(filepath.Separator):
			return "refusing to register the filesystem root"
		default:
			return "refusing to register an ancestor of $HOME"
		}
	}
	if !isGitRepoStrict(canon) && !isLikelyWorkspace(canon) {
		return "not a git repository or recognized project folder (no .git, no go.mod/package.json/etc.)"
	}
	if scopeRoot != "" && !pathWithin(scopeRoot, canon) {
		return fmt.Sprintf("outside --path %s", scopeRoot)
	}
	return ""
}

// scanCandidateToOut computes the review-screen fields for one discovered
// candidate: already-registered status, detected tooling, the conservative
// default-selection rule (git + not yet registered only), and a short
// human-readable reason.
func scanCandidateToOut(c scanCandidate, tracked map[string]bool) scanCandidateOut {
	already := tracked[c.Path]
	out := scanCandidateOut{
		Path:              c.Path,
		Name:              c.Name,
		Kind:              c.Kind,
		AlreadyRegistered: already,
	}
	if cc := detectCheckCommand(c.Path); cc != "" {
		out.Detected.CheckCommand = cc
	}
	if lang := detectLanguage(c.Path); lang != "" {
		out.Detected.Language = lang
	}
	switch {
	case already:
		out.DefaultSelected = false
		out.Reason = "already registered"
	case c.Kind == "git":
		out.DefaultSelected = true
		out.Reason = "git repository"
	default: // workspace
		out.DefaultSelected = false
		if out.Detected.Language != "" {
			out.Reason = fmt.Sprintf("possible %s project (no .git) -- review before adding", out.Detected.Language)
		} else {
			out.Reason = "possible project folder (no .git) -- review before adding"
		}
	}
	return out
}

// detectLanguage is the companion to detectCheckCommand: a short label for
// the review screen, independent of whether a check_command was inferred
// (a Swift package has no detected check_command today but is still worth
// labelling).
func detectLanguage(dir string) string {
	has := func(f string) bool { _, err := os.Stat(filepath.Join(dir, f)); return err == nil }
	switch {
	case has("go.mod"):
		return "go"
	case has("Cargo.toml"):
		return "rust"
	case has("package.json"):
		return "node"
	case has("pyproject.toml"), has("setup.py"), has("setup.cfg"):
		return "python"
	case has("Package.swift"):
		return "swift"
	case has("commandem.toml"):
		return "commandem"
	}
	return ""
}

// detectCheckCommand inspects a repo for its build/test tooling and returns a
// sensible default check_command, or "" if none is obvious. Best-effort -- the
// user refines it in commandem.toml. A non-JSON command's exit code becomes one
// pass/fail check (see the manifest template's "Check output").
func detectCheckCommand(dir string) string {
	has := func(f string) bool { _, err := os.Stat(filepath.Join(dir, f)); return err == nil }
	switch {
	case has("go.mod"):
		return "go test ./..."
	case has("Cargo.toml"):
		return "cargo test"
	case has("package.json"):
		return "npm test"
	case has("pyproject.toml") || has("setup.py") || has("setup.cfg"):
		return "pytest"
	}
	// A Makefile with an explicit `test:` target.
	for _, mf := range []string{"Makefile", "makefile", "GNUmakefile"} {
		if data, err := os.ReadFile(filepath.Join(dir, mf)); err == nil {
			s := string(data)
			if strings.HasPrefix(s, "test:") || strings.Contains(s, "\ntest:") {
				return "make test"
			}
		}
	}
	return ""
}

// scanSkipDirNames never get descended into during discovery (vendored /
// build-output / dependency trees -- never a project candidate in their own
// right, and never worth paying the walk cost to search inside). A
// dot-prefixed name (hidden dir, including .git itself) is skipped by a
// separate check in the walk, not this list.
var scanSkipDirNames = map[string]bool{
	"node_modules":  true,
	"vendor":        true,
	"dist":          true,
	"target":        true,
	"__pycache__":   true,
	"venv":          true,
	"site-packages": true,
}

// scanWorkspaceMarkers are files whose presence (directly inside a
// candidate, not a subdirectory) conservatively signals "this folder is a
// project", even without a `.git`. Deliberately narrow: a language manifest
// or commandem's own manifest, nothing looser (a stray README is not enough).
var scanWorkspaceMarkers = []string{
	"commandem.toml", "go.mod", "package.json", "pyproject.toml", "Cargo.toml", "Package.swift",
}

// scanCandidate is one discovered project folder, before review-screen
// enrichment (registration status / detected tooling / selection default).
type scanCandidate struct {
	Path string
	Name string
	Kind string // "git" | "workspace"
}

// discoverCandidates walks root up to maxDepth levels and returns every git
// repo AND conservatively-detected non-git "workspace" folder, honoring the
// SAME nesting rule discoverRepos always has (once a candidate is found, its
// subtree is not recursed into) plus a new one: it never descends into a
// vendored/build/dependency directory (node_modules, vendor, dist, target,
// __pycache__, venv, site-packages) or any hidden directory (dot-prefixed,
// which also naturally excludes .git's own contents) -- so a package's
// vendored copy of an unrelated repo, or its own node_modules, is never
// mistaken for a project of yours. Results are sorted by path for a stable
// review-screen order.
func discoverCandidates(root string, maxDepth int) []scanCandidate {
	var candidates []scanCandidate
	foundSet := make(map[string]bool)

	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // skip unreadable dirs
		}
		if !d.IsDir() {
			return nil
		}
		if path == root {
			return nil
		}

		base := filepath.Base(path)
		if strings.HasPrefix(base, ".") || scanSkipDirNames[base] {
			return fs.SkipDir
		}

		rel, rerr := filepath.Rel(root, path)
		if rerr != nil {
			return nil // skip paths that can't be made relative
		}
		depth := strings.Count(rel, string(filepath.Separator)) + 1
		if depth > maxDepth {
			return fs.SkipDir
		}

		// Skip subdirectories of an already-found candidate.
		for fp := range foundSet {
			if strings.HasPrefix(path, fp+string(filepath.Separator)) {
				return fs.SkipDir
			}
		}

		if isGitRepoStrict(path) {
			candidates = append(candidates, scanCandidate{Path: path, Name: base, Kind: "git"})
			foundSet[path] = true
			return fs.SkipDir
		}
		if isLikelyWorkspace(path) {
			candidates = append(candidates, scanCandidate{Path: path, Name: base, Kind: "workspace"})
			foundSet[path] = true
			return fs.SkipDir
		}
		return nil
	})
	sort.Slice(candidates, func(i, j int) bool { return candidates[i].Path < candidates[j].Path })
	return candidates
}

// isLikelyWorkspace reports whether dir directly contains one of
// scanWorkspaceMarkers. Deliberately shallow (os.Stat, not a sub-walk): a
// marker nested further down belongs to ITS OWN candidate folder, not this
// one.
func isLikelyWorkspace(dir string) bool {
	for _, m := range scanWorkspaceMarkers {
		if _, err := os.Stat(filepath.Join(dir, m)); err == nil {
			return true
		}
	}
	return false
}

// discoverRepos is the git-only discovery used by the existing (pre-`--json`)
// textual flow, kept byte-for-byte so that flow's behavior (and its tests)
// stay backward compatible. It is now a thin filter over discoverCandidates,
// so the node_modules/vendor/hidden-dir skip rule applies here too -- a repo
// nested inside a dependency tree was never a real find, only previously
// unguarded against.
func discoverRepos(root string, maxDepth int) []string {
	var repos []string
	for _, c := range discoverCandidates(root, maxDepth) {
		if c.Kind == "git" {
			repos = append(repos, c.Path)
		}
	}
	return repos
}

// isGitRepoStrict returns true if dir contains a .git entry that is
// either a directory (standard repo) or a regular file whose content
// starts with "gitdir: " (gitdir pointer file, as used by `git
// worktree` or the iCloud .nosync trick). Stricter than the package-
// level isGitRepo (search.go) because scan can encounter arbitrary
// directories where a stray `.git` file is not necessarily a repo.
func isGitRepoStrict(dir string) bool {
	gitPath := filepath.Join(dir, ".git")
	info, err := os.Lstat(gitPath)
	if err != nil {
		return false
	}
	// Standard: .git is a directory.
	if info.IsDir() {
		return true
	}
	// Gitdir pointer: .git is a regular file starting with "gitdir: ".
	if info.Mode().IsRegular() {
		data, err := os.ReadFile(gitPath)
		if err != nil {
			return false
		}
		return strings.HasPrefix(string(data), "gitdir: ")
	}
	return false
}

// registerDiscoveredProject writes a commandem.toml manifest (if one does not
// already exist) and a minimal registry entry for path, returning the
// detected check_command (possibly ""). Shared by the bulk prompt flow and
// the explicit-selection (--only/--select-file) flow, so a project
// registered either way goes through the identical manifest/check-detection
// path.
func registerDiscoveredProject(path string) (checkCmd string, err error) {
	name := filepath.Base(path)
	checkCmd = detectCheckCommand(path)

	// Write commandem.toml manifest if it does not already exist. The manifest
	// is the source of truth (survives a later `commandem add`), so the detected
	// check_command goes here ACTIVE, not just in the registry entry.
	manifestPath := registry.ManifestPath(path)
	if _, statErr := os.Stat(manifestPath); statErr != nil {
		content := fmt.Sprintf(registry.ManifestTemplate, name)
		if checkCmd != "" {
			content = strings.Replace(content,
				fmt.Sprintf("working_dir = %q", path),
				fmt.Sprintf("working_dir = %q\ncheck_command = %q", path, checkCmd),
				1)
		}
		if writeErr := os.WriteFile(manifestPath, []byte(content), 0o644); writeErr != nil {
			return checkCmd, fmt.Errorf("write manifest %s: %w", manifestPath, writeErr)
		}
	}

	// Registry entry: name + working_dir + the detected check_command, so the
	// project appears in `commandem status` (as periodic when detected)
	// immediately. Bypasses registry.Register's mode requirement.
	if regErr := registerMinimal(name, path, checkCmd); regErr != nil {
		return checkCmd, regErr
	}
	return checkCmd, nil
}

// registerMinimal writes a name + working_dir-only TOML into the
// central registry. It does not require a mode (check_command /
// process_pattern), so scan-onboarded projects appear in status
// immediately. The user later fills in mode fields and runs
// `commandem add` to re-sync the full schema through Register().
func registerMinimal(name, workingDir, checkCommand string) error {
	dir := registry.Dir()
	if dir == "" {
		return fmt.Errorf("could not resolve registry directory")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create registry dir: %w", err)
	}
	content := fmt.Sprintf("name = %q\nworking_dir = %q\n", name, workingDir)
	if checkCommand != "" {
		content += fmt.Sprintf("check_command = %q\n", checkCommand)
	}
	outPath := filepath.Join(dir, slugFromName(name)+".toml")
	return store.WriteAtomic(outPath, []byte(content), 0o644)
}

// stderrIsTerminal reports whether stderr is an interactive terminal.
func stderrIsTerminal() bool {
	info, err := os.Stderr.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}
