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
// For each discovered repo, scan writes a polaris.toml manifest (if one
// does not already exist) and a minimal registry entry (name +
// working_dir). The user can later fill in mode-specific fields
// (check_command / process_pattern) and re-run `commandem add` to re-sync.

import (
	"bufio"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/cache"
	"github.com/CommandemAI/commandem/internal/lowpri"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/store"
)

func cmdScan(cmd *cobra.Command, args []string) int {
	scanPath, _ := cmd.Flags().GetString("path")
	depthStr, _ := cmd.Flags().GetString("depth")
	autoYes, _ := cmd.Flags().GetBool("yes")
	dryRun, _ := cmd.Flags().GetBool("dry-run")

	maxDepth, err := strconv.Atoi(depthStr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: invalid --depth %q: %v\n", depthStr, err)
		return 2
	}

	if len(args) > 0 {
		fmt.Fprintln(os.Stderr,
			"commandem: `commandem scan` takes no positional arguments (use --path).")
		return 2
	}

	// A tree scan + bulk registration is BATCH work: self-demote so repo
	// discovery across a whole code tree cannot starve the GUI (the
	// 2026-08-14 saturation wedge class).
	lowpri.Demote("repo scan")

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

	// Discover repos.
	fmt.Fprintf(os.Stderr, "commandem: scanning %s (depth %d)...\n", root, maxDepth)
	repos := discoverRepos(root, maxDepth)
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

	registered := 0
	for _, repoDir := range newRepos {
		name := filepath.Base(repoDir)
		checkCmd := detected[repoDir]

		// Write polaris.toml manifest if it does not already exist. The manifest
		// is the source of truth (survives a later `commandem add`), so the detected
		// check_command goes here ACTIVE, not just in the registry entry.
		manifestPath := registry.ManifestPath(repoDir)
		if _, err := os.Stat(manifestPath); err != nil {
			content := fmt.Sprintf(registry.ManifestTemplate, name, repoDir)
			if checkCmd != "" {
				content = strings.Replace(content,
					fmt.Sprintf("working_dir = %q", repoDir),
					fmt.Sprintf("working_dir = %q\ncheck_command = %q", repoDir, checkCmd),
					1)
			}
			if err := os.WriteFile(manifestPath, []byte(content), 0o644); err != nil {
				fmt.Fprintf(os.Stderr,
					"commandem: write manifest %s: %v\n", manifestPath, err)
				continue
			}
		}

		// Registry entry: name + working_dir + the detected check_command, so the
		// project appears in `commandem status` (as periodic when detected)
		// immediately. Bypasses registry.Register's mode requirement.
		if err := registerMinimal(name, repoDir, checkCmd); err != nil {
			fmt.Fprintf(os.Stderr,
				"commandem: register %s: %v\n", name, err)
			continue
		}
		registered++
	}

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

// detectCheckCommand inspects a repo for its build/test tooling and returns a
// sensible default check_command, or "" if none is obvious. Best-effort -- the
// user refines it in polaris.toml. A non-JSON command's exit code becomes one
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

// discoverRepos walks root up to maxDepth levels and returns absolute
// paths of directories that are git repositories. A directory is a git
// repo if it contains a `.git` subdirectory OR a `.git` file (gitdir
// pointer, used by iCloud-safe repos and git worktrees). Once a repo
// is found, its subtree is not recursed into (skips nested repos).
func discoverRepos(root string, maxDepth int) []string {
	var repos []string
	// Track repo dirs so we can skip their subtrees.
	repoSet := make(map[string]bool)

	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // skip unreadable dirs
		}
		if !d.IsDir() {
			return nil
		}
		// Skip the root itself as a candidate (it is the scan dir).
		if path == root {
			return nil
		}

		// Check depth: count separators relative to root.
		rel, rerr := filepath.Rel(root, path)
		if rerr != nil {
			return nil // skip paths that can't be made relative
		}
		depth := strings.Count(rel, string(filepath.Separator)) + 1
		if depth > maxDepth {
			return fs.SkipDir
		}

		// Skip subdirectories of already-found repos.
		for rp := range repoSet {
			if strings.HasPrefix(path, rp+string(filepath.Separator)) {
				return fs.SkipDir
			}
		}

		if isGitRepoStrict(path) {
			repos = append(repos, path)
			repoSet[path] = true
			return fs.SkipDir // don't recurse into a repo
		}
		return nil
	})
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
