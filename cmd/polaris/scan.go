package main

// `polaris scan` discovers git repositories under a directory tree and
// registers them in bulk. It is the onboarding flow for new users:
// instead of running `polaris init` + `polaris add` for each project,
// `polaris scan ~/Code` finds every repo and registers them in one pass.
//
// Discovery walks the tree up to --depth levels (default 2), looking
// for entries that contain a `.git` directory or a gitdir pointer file.
// Nested repos (a repo inside another repo) are skipped by not recursing
// into a directory once it is identified as a repo. Repos already
// tracked in polaris's registry are also skipped (matched by working_dir).
//
// For each discovered repo, scan writes a polaris.toml manifest (if one
// does not already exist) and a minimal registry entry (name +
// working_dir). The user can later fill in mode-specific fields
// (check_command / process_pattern) and re-run `polaris add` to re-sync.

import (
	"bufio"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/example-org/private-repo/internal/registry"
	"github.com/example-org/private-repo/internal/store"
)

func cmdScan(args []string) int {
	flagSet := flag.NewFlagSet("scan", flag.ContinueOnError)
	flagSet.Usage = func() {
		fmt.Fprintln(flagSet.Output(),
			"Usage: polaris scan [--path DIR] [--depth N] [--yes]")
		fmt.Fprintln(flagSet.Output(),
			"  Scans a directory tree for git repos and registers them.")
		fmt.Fprintln(flagSet.Output(),
			"  Default scan root: ~/Code")
		flagSet.PrintDefaults()
	}
	scanPath := flagSet.String("path", "", "Root directory to scan (default: ~/Code).")
	maxDepth := flagSet.Int("depth", 2, "Maximum recursion depth.")
	autoYes := flagSet.Bool("yes", false, "Register all discovered repos without prompting.")
	if err := flagSet.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if rest := flagSet.Args(); len(rest) > 0 {
		fmt.Fprintln(os.Stderr,
			"polaris: `polaris scan` takes no positional arguments (use --path).")
		return 2
	}

	root := *scanPath
	if root == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			fmt.Fprintf(os.Stderr, "polaris: resolve home dir: %v\n", err)
			return 1
		}
		root = filepath.Join(home, "Code")
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return 1
	}
	root = abs

	info, err := os.Stat(root)
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return 1
	}
	if !info.IsDir() {
		fmt.Fprintf(os.Stderr, "polaris: %s is not a directory\n", root)
		return 1
	}

	// Load existing registry to skip already-tracked projects.
	existing, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: load registry: %v\n", err)
		return 1
	}
	tracked := make(map[string]bool, len(existing))
	for _, c := range existing {
		tracked[c.WorkingDir] = true
	}

	// Discover repos.
	fmt.Fprintf(os.Stderr, "polaris: scanning %s (depth %d)...\n", root, *maxDepth)
	repos := discoverRepos(root, *maxDepth)
	if len(repos) == 0 {
		fmt.Fprintln(os.Stderr, "polaris: no git repositories found.")
		fmt.Fprintln(os.Stderr, "polaris: try: polaris scan --path <dir> --depth 3")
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
			"polaris: found %d repo(s), all already registered.\n", len(repos))
		return 0
	}

	fmt.Fprintf(os.Stderr, "polaris: found %d repo(s), %d new, %d already registered.\n",
		len(repos), len(newRepos), skipped)
	fmt.Fprintln(os.Stderr, "")
	for _, r := range newRepos {
		fmt.Fprintf(os.Stderr, "  %s\n", r)
	}
	fmt.Fprintln(os.Stderr, "")

	if !*autoYes {
		fmt.Fprintf(os.Stderr, "Register %d project(s)? [y/N] ", len(newRepos))
		scanner := bufio.NewScanner(os.Stdin)
		if !scanner.Scan() {
			return 1
		}
		answer := strings.TrimSpace(strings.ToLower(scanner.Text()))
		if answer != "y" && answer != "yes" {
			fmt.Fprintln(os.Stderr, "polaris: cancelled.")
			return 0
		}
	}

	registered := 0
	for _, repoDir := range newRepos {
		name := filepath.Base(repoDir)

		// Write polaris.toml manifest if it does not already exist.
		manifestPath := registry.ManifestPath(repoDir)
		if _, err := os.Stat(manifestPath); err != nil {
			content := fmt.Sprintf(registry.ManifestTemplate, name, repoDir)
			if err := os.WriteFile(manifestPath, []byte(content), 0o644); err != nil {
				fmt.Fprintf(os.Stderr,
					"polaris: write manifest %s: %v\n", manifestPath, err)
				continue
			}
		}

		// Write a minimal registry entry (name + working_dir only).
		// This bypasses registry.Register (which requires a mode) so
		// scan-onboarded projects appear in `polaris status` immediately.
		// The user configures a mode later, then runs `polaris add` to
		// re-sync with the full schema.
		if err := registerMinimal(name, repoDir); err != nil {
			fmt.Fprintf(os.Stderr,
				"polaris: register %s: %v\n", name, err)
			continue
		}
		registered++
	}

	fmt.Printf("polaris: registered %d project(s), skipped %d (already tracked).\n",
		registered, skipped)
	if registered > 0 {
		fmt.Println("polaris: next steps:")
		fmt.Println("  1. Edit each project's polaris.toml to set a mode:")
		fmt.Println("     Periodic:     check_command = \"go test ./...\"")
		fmt.Println("     Long-running: process_pattern = \"server\"")
		fmt.Println("  2. Re-sync: polaris add <path>")
		fmt.Println("  3. Check status: polaris status")
	}
	return 0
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
// `polaris add` to re-sync the full schema through Register().
func registerMinimal(name, workingDir string) error {
	dir := registry.Dir()
	if dir == "" {
		return fmt.Errorf("could not resolve registry directory")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create registry dir: %w", err)
	}
	content := fmt.Sprintf("name = %q\nworking_dir = %q\n", name, workingDir)
	outPath := filepath.Join(dir, slugFromName(name)+".toml")
	return store.WriteAtomic(outPath, []byte(content), 0o644)
}
