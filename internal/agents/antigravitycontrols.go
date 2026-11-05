package agents

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// Resolve a new target through its nearest existing parent. Unlike the
// workspace-display compatibility helper, resolution errors stay errors.
func antigravityResolveControlPath(root, target string) (string, error) {
	if !filepath.IsAbs(target) {
		target = filepath.Join(root, target)
	}
	target, err := filepath.Abs(target)
	if err != nil {
		return "", err
	}
	var tail []string
	for {
		resolved, err := filepath.EvalSymlinks(target)
		if err == nil {
			for i := len(tail) - 1; i >= 0; i-- {
				resolved = filepath.Join(resolved, tail[i])
			}
			return resolved, nil
		}
		if !os.IsNotExist(err) {
			return "", err
		}
		parent := filepath.Dir(target)
		if parent == target {
			return "", err
		}
		tail = append(tail, filepath.Base(target))
		target = parent
	}
}

func antigravityProtectedControlPath(root, target string) bool {
	if strings.TrimSpace(target) == "" {
		return false
	}
	candidate, err := antigravityResolveControlPath(root, target)
	if err != nil {
		return true
	}
	hooks := antigravityHooksPath(antigravityGitRoot(root))
	executable, err := os.Executable()
	if err != nil {
		return true
	}
	for _, path := range []string{hooks, executable} {
		control, err := antigravityResolveControlPath(root, path)
		if err != nil {
			return true
		}
		// Replacing/removing an ancestor can remove the control file too.
		rel, err := filepath.Rel(candidate, control)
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
			for _, word := range words {
				if word == ">" || word == ">>" {
					writes = true
				}
			}
			if !writes {
				continue
			}
			for _, word := range words[1:] {
				if word == ">" || word == ">>" || word == "<" {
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
