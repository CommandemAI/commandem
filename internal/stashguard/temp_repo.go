package stashguard

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/CommandemAI/commandem/internal/gitbin"
	"github.com/CommandemAI/commandem/internal/registry"
)

// temporaryFixtureCall only exempts an ordinary, standalone repository.
// Ambiguous repository selectors, linked worktrees, and writes to config
// outside that repository keep the normal hook guard.
func temporaryFixtureCall(args []string) bool {
	for _, key := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_CONFIG", "GIT_CONFIG_PARAMETERS"} {
		if os.Getenv(key) != "" {
			return false
		}
	}
	if raw := os.Getenv("GIT_CONFIG_COUNT"); raw != "" {
		count, err := strconv.Atoi(raw)
		if err != nil || count < 0 || count > 128 {
			return false
		}
		for i := 0; i < count; i++ {
			if !fixtureConfigKey(os.Getenv("GIT_CONFIG_KEY_" + strconv.Itoa(i))) {
				return false
			}
		}
	}
	dir, err := os.Getwd()
	if err != nil {
		return false
	}
	for len(args) > 0 {
		switch args[0] {
		case "-C":
			if len(args) < 2 {
				return false
			}
			if filepath.IsAbs(args[1]) {
				dir = args[1]
			} else if args[1] != "" {
				dir += string(filepath.Separator) + args[1]
			}
			dir, err = filepath.EvalSymlinks(dir)
			if err != nil {
				return false
			}
			args = args[2:]
		case "-c":
			if len(args) < 2 {
				return false
			}
			key, _, _ := strings.Cut(args[1], "=")
			if !fixtureConfigKey(key) {
				return false
			}
			args = args[2:]
		case "--no-pager", "--no-optional-locks", "--literal-pathspecs":
			args = args[1:]
		default:
			return temporaryFixtureAt(dir, args)
		}
	}
	return false
}

func fixtureConfigKey(key string) bool {
	switch strings.ToLower(key) {
	case "core.hookspath", "commit.gpgsign", "tag.gpgsign", "user.name", "user.email",
		"safe.barerepository", "protocol.file.allow", "protocol.ext.allow", "protocol.allow", "core.fsmonitor",
		"core.autocrlf", "core.untrackedcache", "core.preloadindex", "credential.helper",
		"core.sshcommand", "diff.ignoresubmodules", "submodule.recurse":
		return true
	}
	return false
}

func temporaryFixtureAt(dir string, args []string) bool {
	switch args[0] {
	case "init":
		if !fixtureInitHere(args[1:]) {
			return false
		}
	case "commit", "push", "merge", "rebase", "am", "cherry-pick", "revert", "pull",
		"add", "status", "rev-parse", "rev-list", "show", "log", "diff",
		"checkout", "switch", "branch", "tag", "remote", "symbolic-ref", "update-ref",
		"ls-tree", "ls-files", "cat-file", "for-each-ref", "merge-base", "diff-tree", "write-tree",
		"check-ref-format", "show-ref", "check-ignore", "hash-object", "update-index",
		"commit-tree", "fetch", "archive", "ls-remote", "read-tree", "reset", "clean", "rm":
	case "worktree":
		if len(args) < 2 || args[1] != "list" {
			return false
		}
	case "config":
		values := args[1:]
		if len(values) > 0 && values[0] == "--local" {
			values = values[1:]
		}
		if len(values) == 0 {
			return false
		}
		switch values[0] {
		case "--get", "--get-all", "--get-regexp", "--name-only", "--list":
			// Command-local configuration also applies to config reads. Git
			// checks the rest of the options and their operands.
			for _, value := range values[1:] {
				if strings.HasPrefix(value, "-") && value != "--get-regexp" && value != "--name-only" {
					return false
				}
			}
		default:
			if len(values) != 2 || strings.HasPrefix(values[0], "-") {
				return false
			}
		}
	default:
		return false
	}
	dir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return false
	}
	// On macOS os.TempDir normally resolves under /private/var/folders;
	// Unix fixtures also use /tmp. A caller can set TMPDIR arbitrarily,
	// so the environment alone cannot make a checkout temporary.
	roots := []string{"/tmp", "/private/tmp", "/private/var/folders"}
	inTemp := func(path string) bool {
		for _, root := range roots {
			real, err := filepath.EvalSymlinks(root)
			if err == nil && path != real && withinDir(real, path) {
				return true
			}
		}
		return false
	}
	if !inTemp(dir) {
		return false
	}
	git, err := gitbin.Path()
	if err != nil {
		return false
	}
	top, metadata, ok := fixtureRepository(git, dir, args[0] == "init")
	if !ok || !inTemp(top) || !withinDir(top, dir) {
		return false
	}
	if metadata != "" {
		info, err := os.Lstat(metadata)
		if err != nil || !info.IsDir() {
			return false
		}
		if _, err := os.Lstat(filepath.Join(metadata, "commondir")); !os.IsNotExist(err) {
			return false
		}
		config, err := os.Lstat(filepath.Join(metadata, "config"))
		if err != nil || !config.Mode().IsRegular() {
			return false
		}
	}
	projects, invalid, err := registry.LoadFromCollect(registry.Dir())
	if err != nil || len(invalid) != 0 {
		return false
	}
	for _, project := range projects {
		protected, err := filepath.EvalSymlinks(project.WorkingDir)
		if err == nil && withinDir(protected, top) {
			return false
		}
	}
	return true
}

func fixtureRepository(git, dir string, initializing bool) (root, metadata string, ok bool) {
	probe := func(options ...string) (string, error) {
		cmd := exec.Command(git, append([]string{"rev-parse"}, options...)...)
		cmd.Dir = dir
		out, err := cmd.Output()
		return strings.TrimSpace(string(out)), err
	}
	if top, err := probe("--show-toplevel"); err == nil {
		real, err := filepath.EvalSymlinks(top)
		return real, filepath.Join(real, ".git"), err == nil
	}
	if bare, err := probe("--is-bare-repository"); err == nil && bare == "true" {
		raw, err := probe("--absolute-git-dir")
		if err != nil {
			return "", "", false
		}
		real, err := filepath.EvalSymlinks(raw)
		return real, real, err == nil
	}
	if !initializing {
		return "", "", false
	}
	if _, err := os.Lstat(filepath.Join(dir, ".git")); !os.IsNotExist(err) {
		return "", "", false
	}
	return dir, "", true
}

// A fixture may apply the same command-local config to init before .git
// exists. Allow only init options that do not select another directory.
func fixtureInitHere(args []string) bool {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "-q" || arg == "--quiet" || arg == "--bare":
		case arg == "-b" || arg == "--initial-branch":
			i++
			if i == len(args) || strings.HasPrefix(args[i], "-") {
				return false
			}
		case strings.HasPrefix(arg, "--initial-branch="), strings.HasPrefix(arg, "--object-format="):
		default:
			return false
		}
	}
	return true
}

func withinDir(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
