package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/CommandemAI/commandem/internal/managedhook"
	"github.com/CommandemAI/commandem/internal/registry"
)

const noCoAuthorMarker = "commandem no-co-author commit-msg"

const noCoAuthorHook = `#!/bin/sh
# commandem no-co-author commit-msg
if [ ! -r "$1" ]; then
    echo "commit-msg: cannot read the commit message." >&2
    exit 1
fi
if grep -qiE '^[[:space:]]*co-authored-by:' "$1"; then
    echo "commit-msg: remove the Co-Authored-By trailer and commit as the configured identity." >&2
    exit 1
else
    result=$?
    [ "$result" -eq 1 ] || exit "$result"
fi
`

type commitMsgHookResult struct {
	Project string `json:"project"`
	Status  string `json:"status"`
	Detail  string `json:"detail,omitempty"`
}

func installCommitMessageHooks(jsonOut, apply bool) int {
	projects, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: hooks: %v\n", err)
		return 1
	}
	results := make([]commitMsgHookResult, 0, len(projects))
	seen := make(map[string]commitMsgHookResult)
	exit := 0
	for _, project := range projects {
		if isAgentWorkbenchConfig(project) {
			continue
		}
		// Dry run unless --apply (CLI convention for a multi-repo write); the
		// dry run runs every check, so it predicts blocked repos too.
		result := installCommitMessageHook(project, seen, apply)
		if result.Status == "blocked" {
			exit = 1
		}
		results = append(results, result)
	}
	if jsonOut {
		if err := json.NewEncoder(os.Stdout).Encode(map[string]any{"commit_msg_hooks": results, "applied": apply}); err != nil {
			return 1
		}
	} else {
		for _, r := range results {
			fmt.Printf("%-10s %s %s\n", r.Status, r.Project, r.Detail)
		}
		if !apply {
			fmt.Println("dry run: nothing was written; rerun with --apply to install.")
		}
	}
	return exit
}

func installCommitMessageHook(project registry.ProjectConfig, seen map[string]commitMsgHookResult, apply bool) commitMsgHookResult {
	result := commitMsgHookResult{Project: project.Name}
	dir := project.WorkingDir
	root, err := runGit(dir, "rev-parse", "--show-toplevel")
	if err != nil {
		result.Status, result.Detail = "skipped", "working directory has no accessible Git repository"
		return result
	}
	actual, dirErr := filepath.EvalSymlinks(dir)
	top, rootErr := filepath.EvalSymlinks(strings.TrimSuffix(root, "\n"))
	if dirErr != nil || rootErr != nil || actual != top {
		result.Status, result.Detail = "skipped", "project is not the Git repository root"
		return result
	}
	raw, err := runGit(dir, "rev-parse", "--path-format=absolute", "--git-path", "hooks")
	if err != nil {
		result.Status, result.Detail = "blocked", "could not resolve the effective Git hooks directory"
		return result
	}
	hooksDir := strings.TrimSuffix(raw, "\n")
	common, err := runGit(dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil || filepath.Clean(hooksDir) != filepath.Join(strings.TrimSuffix(common, "\n"), "hooks") {
		result.Status, result.Detail = "blocked", "custom Git hooks directory preserved; integrate the check there"
		return result
	}
	if info, err := os.Lstat(hooksDir); err == nil && !info.IsDir() {
		result.Status, result.Detail = "blocked", "Git hooks directory is not a regular directory"
		return result
	}
	if previous, ok := seen[hooksDir]; ok {
		result.Status, result.Detail = previous.Status, "shares hooks with "+previous.Project
		return result
	}
	result.Status, result.Detail = writeCommitMessageHook(hooksDir, apply)
	seen[hooksDir] = result
	return result
}

func writeCommitMessageHook(hooksDir string, apply bool) (string, string) {
	const file = "commit-msg"
	path := filepath.Join(hooksDir, file)
	info, err := os.Lstat(path)
	if err == nil && !info.Mode().IsRegular() {
		return "blocked", "existing commit-msg is not a regular file; preserved it"
	}
	if err != nil && !os.IsNotExist(err) {
		return "blocked", err.Error()
	}
	switch managedhook.Inspect(hooksDir, file, noCoAuthorMarker, noCoAuthorHook) {
	case managedhook.Current:
		if info != nil && info.Mode().Perm()&0o100 != 0 {
			return "current", ""
		}
	case managedhook.Foreign:
		// Commandem's own hook already enforces this rule alongside its
		// repository-specific checks. Preserve the full hook.
		data, err := os.ReadFile(path)
		if err == nil && info != nil && info.Mode().Perm()&0o100 != 0 &&
			strings.Contains(string(data), "# commandem commit-msg: enforce the commit conventions in CLAUDE.md") &&
			strings.Contains(string(data), "grep -iE '^[[:space:]]*co-authored-by:'") {
			return "current", "existing Commandem commit conventions hook"
		}
		return "blocked", "existing commit-msg hook preserved; integrate the check there"
	}
	if !apply {
		// Dry run: every check above ran, so blocked and current repos are
		// reported as they would be; only the write is skipped.
		return "would_install", ""
	}
	if err := managedhook.Install(hooksDir, file, noCoAuthorMarker, noCoAuthorHook); err != nil {
		return "blocked", err.Error()
	}
	if err := os.Chmod(path, 0o755); err != nil {
		return "blocked", err.Error()
	}
	return "installed", ""
}
