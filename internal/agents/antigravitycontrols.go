package agents

import (
	"encoding/json"
	"github.com/CommandemAI/commandem/internal/policy"
	"os"
	"path/filepath"
	"runtime"
	"strings"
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
		for _, words := range shell.Commands {
			if len(words) == 0 {
				continue
			}
			name := words[0]
			if name == "agy" || name == "antigravity" {
				return true
			}
			writes := false
			switch name {
			case "tee", "sed", "cp", "mv", "rm", "rmdir", "ln", "install", "touch", "truncate", "mkdir", "chmod", "chown", "git", "dd", "curl", "wget":
				writes = true
			}
			if antigravityGitStatus(words) || antigravityGitReadOnly(words) {
				writes = false
			}
			for i := 1; i < len(words); i++ {
				word := words[i]
				if antigravityRedirect(word) {
					if i+1 < len(words) {
						if antigravityOutputRedirect(word) && antigravityProtectedControlPath(root, words[i+1]) {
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
				if antigravityProtectedControlPath(root, word) {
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

// antigravityGitReadOnly reports a `git [-C dir]... <sub>` call whose
// subcommand only reads (show, log, diff, status, rev-parse). The -C value is
// the working directory, not a write target, so it must not be matched against
// the hook config as an ancestor path. Anything that can name an output file
// (--output) is not read-only here; redirects are still checked by the caller.
func antigravityGitReadOnly(words []string) bool {
	if len(words) == 0 || words[0] != "git" {
		return false
	}
	i := 1
	for i+1 < len(words) && words[i] == "-C" {
		i += 2
	}
	if i >= len(words) {
		return false
	}
	switch words[i] {
	case "show", "log", "diff", "status", "rev-parse":
	default:
		return false
	}
	for _, word := range words[i+1:] {
		if word == "--output" || strings.HasPrefix(word, "--output=") {
			return false
		}
	}
	return true
}
