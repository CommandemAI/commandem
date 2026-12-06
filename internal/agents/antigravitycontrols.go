package agents

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/CommandemAI/commandem/internal/policy"
)

// Resolve a new target through its nearest existing parent. Unlike the
// workspace-display compatibility helper, resolution errors stay errors.
func antigravityResolveControlPath(root, target string) (string, error) {
	return policy.ResolveLiteralPath(root, target)
}

func antigravityProtectedControlPath(root, target string) bool {
	return antigravityControlPathMatches(root, target, true)
}

// antigravityHooksConfigPath is the hooks.json-only variant.
func antigravityHooksConfigPath(root, target string) bool {
	return antigravityControlPathMatches(root, target, false)
}

func antigravityControlPathMatches(root, target string, includeExecutable bool) bool {
	if strings.TrimSpace(target) == "" {
		return false
	}
	// Unresolvable targets fail closed for the protected-control question
	// (ask once) but are not asserted to be the hook config.
	failed := includeExecutable
	candidate, err := antigravityResolveControlPath(root, target)
	if err != nil {
		return failed
	}
	hooks := antigravityHooksPath(antigravityGitRoot(root))
	controls := []string{hooks}
	if includeExecutable {
		executable, err := os.Executable()
		if err != nil {
			return failed
		}
		controls = append(controls, executable)
	}
	for _, path := range controls {
		control, err := antigravityResolveControlPath(root, path)
		if err != nil {
			return failed
		}
		candidateInfo, candidateErr := os.Stat(candidate)
		_, controlErr := os.Stat(control)
		if candidateErr == nil && controlErr == nil {
			// Identity catches hard links, case aliases and ancestor aliases.
			for cur := control; ; cur = filepath.Dir(cur) {
				info, statErr := os.Stat(cur)
				if statErr != nil {
					return failed
				}
				if os.SameFile(candidateInfo, info) {
					return true
				}
				if filepath.Dir(cur) == cur {
					break
				}
			}
			continue
		}
		if candidateErr != nil && !os.IsNotExist(candidateErr) || controlErr != nil && !os.IsNotExist(controlErr) {
			return failed
		}
		left, right := candidate, control
		if runtime.GOOS == "darwin" {
			left, right = strings.ToLower(left), strings.ToLower(right)
		}
		rel, err := filepath.Rel(left, right)
		if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return true
		}

	}
	return false
}

// This protects explicit targets and launch-control spellings. It does not
// inspect scripts or arbitrary executable behavior, nor replace an OS sandbox.
func antigravityProtectedControlCall(root string, p hookPayload, shell antigravityShellAnalysis) bool {
	if isEditShapedAntigravityTool(p.ToolName) {
		return antigravityProtectedControlPath(root, toolFilePath(p.ToolName, p.ToolInput))
	}
	if p.ToolName == "Bash" {
		cmd := bashCommand(p.ToolName, p.ToolInput)
		for _, name := range []string{antigravityApprovalSockEnv, "COMMANDEM_AGENT_RUN", "COMMANDEM_ANTIGRAVITY_BIN"} {
			if strings.Contains(cmd, name) {
				return true
			}
		}
		// A leading `cd <path> &&` makes relative operands resolve there.
		cwd := root
		if shell.Cwd != "" {
			resolved, err := antigravityResolveControlPath(root, shell.Cwd)
			if err != nil {
				return true // Cannot establish where the command runs.
			}
			cwd = resolved
		}
		inCwd := func(target string) string {
			if cwd == root || target == "" || filepath.IsAbs(target) {
				return target
			}
			return filepath.Join(cwd, target)
		}
		for _, words := range shell.Commands {
			if len(words) == 0 {
				continue
			}
			name := words[0]
			if name == "agy" || name == "antigravity" {
				return true
			}
			writes := false
			switch filepath.Base(name) {
			case "git":
				command, _, _ := antigravitySeparateRedirects(words)
				if antigravityGitProtectedControlFrom(root, cwd, command[1:]) {
					return true
				}
			case "tee", "sed", "cp", "mv", "rm", "rmdir", "ln", "install", "touch", "truncate", "mkdir", "chmod", "chown", "dd", "curl", "wget":
				writes = true
			}
			for i := 1; i < len(words); i++ {
				word := words[i]
				if antigravityRedirect(word) {
					if i+1 < len(words) {
						if antigravityOutputRedirect(word) && antigravityProtectedControlPath(root, inCwd(words[i+1])) {
							return true
						}
						i++
					}
					continue
				}
				if !writes {
					continue
				}
				if _, value, ok := strings.Cut(word, "="); ok {
					word = value
				} else if strings.HasPrefix(word, "-") {
					continue
				}
				if antigravityProtectedControlPath(root, inCwd(word)) {
					return true
				}
			}
		}
		return false
	}
	// Unknown tools still have no reusable grant. Also recognize explicit
	// file-target keys in their retained native arguments before Full access.
	if strings.HasPrefix(p.ToolName, antigravityOtherToolPrefix) {
		var outer struct {
			Args string `json:"args"`
		}
		_ = json.Unmarshal(p.ToolInput, &outer)
		var args map[string]any
		_ = json.Unmarshal([]byte(outer.Args), &args)
		for _, key := range append([]string{"notebook_path"}, antigravityPathArgKeys...) {
			if target, ok := args[key].(string); ok && antigravityProtectedControlPath(root, target) {
				return true
			}
		}
	}
	return false
}

// antigravityGitProtectedControl handles Git's operands separately from shell
// redirects. Repeated -C flags resolve relative to the directory selected by
// the preceding flag. They never themselves name a write target.
func antigravityGitProtectedControl(root string, args []string) bool {
	return antigravityGitProtectedControlFrom(root, root, args)
}

// antigravityGitProtectedControlFrom starts Git's -C chain at cwd, the
// directory a leading `cd` selected, while root stays the protected tree.
func antigravityGitProtectedControlFrom(root, start string, args []string) bool {
	if _, bypass := policy.GitArgvHookBypass(args); bypass {
		return true
	}
	cwd := start
	for len(args) > 0 && strings.HasPrefix(args[0], "-") {
		option := args[0]
		args = args[1:]
		name, value, attached := strings.Cut(option, "=")
		switch name {
		case "--git-dir", "--work-tree":
			return true
		case "-C", "-c", "--config-env", "--namespace", "--super-prefix", "--attr-source":
			if !attached {
				if len(args) == 0 {
					return true // Cannot establish the command's target.
				}
				value, args = args[0], args[1:]
			}
			if name != "-C" || value == "" {
				continue
			}
			absolute, err := antigravityResolveControlPath(cwd, value)
			if err != nil {
				return true
			}
			cwd = absolute
		case "--bare", "--exec-path":
			return true
		case "-p", "-P", "--paginate", "--no-pager", "--no-optional-locks", "--no-replace-objects",
			"--no-lazy-fetch", "--literal-pathspecs", "--glob-pathspecs", "--noglob-pathspecs", "--icase-pathspecs":
			continue
		default:
			return true // Do not interpret an unknown global option's operand as a subcommand.
		}
	}
	if len(args) == 0 {
		return false
	}
	subcommand, args := args[0], args[1:]
	for i, arg := range args {
		if arg == "--" {
			break
		}
		if arg == "--output" && i+1 < len(args) && antigravityGitControlPath(root, cwd, args[i+1]) {
			return true
		}
		if value, ok := strings.CutPrefix(arg, "--output="); ok && antigravityGitControlPath(root, cwd, value) {
			return true
		}
	}
	if antigravityGitBranchCreateOnly(subcommand, args) {
		// Creates a branch at HEAD; the tree is not written.
		return false
	}
	switch subcommand {
	case "checkout", "restore", "reset", "clean", "stash", "apply", "mv", "rm":
		return antigravityGitTreeWrite(root, cwd, subcommand, args)
	case "switch":
		// Any other switch moves the tree to another revision.
		return antigravityGitControlPath(root, cwd, antigravityGitRoot(cwd))
	default:
		return false
	}
}

func antigravityGitControlPath(root, cwd, path string) bool {
	if !filepath.IsAbs(path) {
		path = filepath.Join(cwd, path)
	}
	// The original gate config stays protected even when Git runs elsewhere.
	return antigravityProtectedControlPath(root, path)
}

func antigravityGitTreeWrite(root, cwd, subcommand string, args []string) bool {
	repo := antigravityGitRoot(cwd)
	// Patch destinations come from the patch itself, not its file name.
	if subcommand == "apply" {
		for _, arg := range args {
			if arg == "--" {
				break
			}
			if arg == "--unsafe-paths" {
				return true
			}
		}
		return antigravityGitControlPath(root, cwd, repo)
	}
	separated, pathCount := false, 0
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !separated {
			if arg == "--" {
				separated = true
				continue
			}
			if arg == "--pathspec-from-file" || strings.HasPrefix(arg, "--pathspec-from-file=") {
				return antigravityGitControlPath(root, cwd, repo)
			}
			// A clean exclusion is not a pathspec. A clean with only
			// exclusions can still remove the hook.
			short, hasDash := strings.CutPrefix(arg, "-")
			shortExclude := hasDash && short != "" && !strings.HasPrefix(short, "-") &&
				strings.IndexByte(short, 'e') == len(short)-1
			if subcommand == "clean" && (arg == "--exclude" || shortExclude) {
				i++
				continue
			}
			if strings.HasPrefix(arg, "-") {
				continue
			}
		}
		pathCount++
		if strings.HasPrefix(arg, ":") || strings.ContainsAny(arg, "*?[") {
			return antigravityGitControlPath(root, cwd, repo)
		}
		if antigravityGitControlPath(root, cwd, arg) {
			return true
		}
	}
	switch subcommand {
	case "checkout", "reset", "stash":
		// Without an explicit pathspec separator, an operand may instead
		// select another revision or stash and write the entire worktree.
		return !separated && antigravityGitControlPath(root, cwd, repo)
	case "clean":
		return pathCount == 0 && antigravityGitControlPath(root, cwd, cwd)
	default:
		return false
	}
}

// antigravityGitBranchCreateOnly reports `git checkout -b|-B <new>` and
// `git switch -c|-C|--create|--force-create <new>` with no start point,
// pathspec or other operand: they create a branch at HEAD and leave the
// tree as it is. Only quiet and tracking flags may accompany them.
func antigravityGitBranchCreateOnly(subcommand string, args []string) bool {
	create := map[string]bool{}
	switch subcommand {
	case "checkout":
		create = map[string]bool{"-b": true, "-B": true}
	case "switch":
		create = map[string]bool{"-c": true, "-C": true, "--create": true, "--force-create": true}
	default:
		return false
	}
	name, sawCreate := "", false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case create[arg]:
			if sawCreate || i+1 >= len(args) || strings.HasPrefix(args[i+1], "-") {
				return false
			}
			sawCreate, name = true, args[i+1]
			i++
		case arg == "-q" || arg == "--quiet" || arg == "--no-track" || arg == "--track" || arg == "-t":
		default:
			return false // a start point, pathspec, "--" or any other flag
		}
	}
	return sawCreate && name != ""
}
