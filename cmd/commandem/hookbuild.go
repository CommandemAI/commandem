package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/CommandemAI/commandem/internal/registry"
)

// hookBuildFailure is the durable failure record the post-commit hook writes
// (<git-common-dir>/commandem-hook/menubar-build.failed) when a background
// app build dies. A transient notification was the only signal before, and
// it was missed for hours twice on 2026-09-27; doctor surfaces this so a
// stuck install is a finding, not a mystery.
type hookBuildFailure struct {
	Project string `json:"project"`
	Path    string `json:"path"`
	SHA     string `json:"sha"`
	At      string `json:"at"`
	Reason  string `json:"reason"`
	Log     string `json:"log"`
}

// parseHookBuildFailure reads the hook's key=value header (up to the "---"
// line; the build-log tail below it is for humans). Pure, unit-tested.
func parseHookBuildFailure(data string) hookBuildFailure {
	var f hookBuildFailure
	for _, line := range strings.Split(data, "\n") {
		if strings.TrimSpace(line) == "---" {
			break
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		v = strings.TrimSpace(v)
		switch strings.TrimSpace(k) {
		case "sha":
			f.SHA = v
		case "at":
			f.At = v
		case "reason":
			f.Reason = v
		case "log":
			f.Log = v
		}
	}
	return f
}

// hookBuildFailurePath resolves the marker for a project's repo (the common
// git dir, so it is found from any linked worktree). "" when not a git repo.
func hookBuildFailurePath(wd string) string {
	out, err := exec.Command("git", "-C", wd, "rev-parse", "--git-common-dir").Output()
	if err != nil {
		return ""
	}
	d := strings.TrimSpace(string(out))
	if d == "" {
		return ""
	}
	if !filepath.IsAbs(d) {
		d = filepath.Join(wd, d)
	}
	return filepath.Join(d, "commandem-hook", "menubar-build.failed")
}

// sweepHookBuildFailures reports every registered project whose post-commit
// hook recorded a failed background app build. Read-only. One finding per
// MARKER, not per project: every workbench of a repo shares its common git
// dir, so 19 registered Commandem worktrees would otherwise report the same
// failure 19 times (first run, 2026-09-27); the first project wins.
func sweepHookBuildFailures(projects []registry.ProjectConfig) []hookBuildFailure {
	return sweepHookBuildFailuresWith(projects, hookBuildFailurePath)
}

func sweepHookBuildFailuresWith(projects []registry.ProjectConfig, pathFor func(wd string) string) []hookBuildFailure {
	var out []hookBuildFailure
	seen := map[string]bool{}
	for _, p := range projects {
		path := pathFor(p.WorkingDir)
		if path == "" || seen[path] {
			continue
		}
		seen[path] = true
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		f := parseHookBuildFailure(string(data))
		f.Project, f.Path = p.Name, path
		out = append(out, f)
	}
	return out
}
