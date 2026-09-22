package main

// cmdPostCommit captures a lesson from the most recent git commit. It is
// designed to run as a .git/hooks/post-commit script (installed via
// --install) so every commit in a tracked project is silently recorded.
//
// When called by git, the working directory is the project root. When
// called by a user, the current directory serves the same purpose.
//
// A captured commit lesson reads like:
//   Text:   "<commit subject>\n\n<body>\n\nFiles changed:\n<stat>"
//   Kind:   note
//   Source: commit:<short-sha>

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/memory"
	"github.com/CommandemAI/commandem/internal/registry"
)

func cmdPostCommit(cmd *cobra.Command, args []string) int {
	install, _ := cmd.Flags().GetBool("install")

	if install {
		return runInstallPostCommitHook(args)
	}

	// Determine the repo root. When run as a git hook, the CWD is already
	// the repo root, but git -C handles both cases correctly.
	cwd, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: post-commit: %v\n", err)
		return 1
	}
	topLevel, err := runGit(cwd, "rev-parse", "--show-toplevel")
	if err != nil {
		return 0 // not a git repo; silently exit (safe for a globally installed hook)
	}
	topLevel = strings.TrimSpace(topLevel)

	// Optional positional arg overrides the registry lookup.
	var projectName string
	if len(args) >= 1 {
		match, code := resolveProject(args[0])
		if match == nil {
			return code
		}
		projectName = match.Name
	} else {
		cfgs, _ := registry.Load()
		for _, c := range cfgs {
			if filepath.Clean(c.WorkingDir) == filepath.Clean(topLevel) {
				projectName = c.Name
				break
			}
		}
	}
	if projectName == "" {
		return 0 // untracked repo; silently exit
	}

	sha, _ := runGit(cwd, "rev-parse", "--short", "HEAD")
	subject, _ := runGit(cwd, "log", "-1", "--format=%s")
	body, _ := runGit(cwd, "log", "-1", "--format=%b")
	stat, _ := runGit(cwd, "show", "--stat", "--no-patch", "HEAD")

	sha = strings.TrimSpace(sha)
	subject = strings.TrimSpace(subject)
	body = strings.TrimSpace(body)
	stat = strings.TrimSpace(stat)

	if subject == "" || isGeneratedBriefSync(subject) {
		return 0
	}

	var sb strings.Builder
	sb.WriteString(subject)
	if body != "" {
		sb.WriteString("\n\n")
		sb.WriteString(body)
	}
	if stat != "" {
		const maxStat = 400
		if len(stat) > maxStat {
			stat = stat[:maxStat] + "..."
		}
		sb.WriteString("\n\nFiles changed:\n")
		sb.WriteString(stat)
	}

	if _, err := memory.Add(memory.Entry{
		Project: projectName,
		Kind:    memory.KindNote,
		Text:    sb.String(),
		Source:  "commit:" + sha,
	}); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: post-commit capture: %v\n", err)
		return 1
	}
	return 0
}

// isGeneratedBriefSync prevents the output of `commandem brief --apply` from
// becoming a new input lesson. Capturing these mechanical commits creates a
// self-referential loop: committing a current brief immediately makes it stale.
func isGeneratedBriefSync(subject string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(subject)), "docs(brief): sync ")
}

// runInstallPostCommitHook writes the commandem invocation into the git
// post-commit hook of the target project (or the current repo if no
// project pattern is given). It appends rather than overwrites so it
// composes with existing hooks.
func runInstallPostCommitHook(args []string) int {
	var topLevel string

	if len(args) >= 1 {
		match, code := resolveProject(args[0])
		if match == nil {
			return code
		}
		topLevel = match.WorkingDir
	} else {
		cwd, _ := os.Getwd()
		top, err := runGit(cwd, "rev-parse", "--show-toplevel")
		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem: post-commit --install: not in a git repo")
			return 1
		}
		topLevel = strings.TrimSpace(top)
	}

	// Use the real git dir so gitdir-pointer repos work correctly.
	gitDirRaw, err := runGit(topLevel, "rev-parse", "--git-dir")
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: post-commit --install: %v\n", err)
		return 1
	}
	gitDir := strings.TrimSpace(gitDirRaw)
	if !filepath.IsAbs(gitDir) {
		gitDir = filepath.Join(topLevel, gitDir)
	}

	hookDir := filepath.Join(gitDir, "hooks")
	hookPath := filepath.Join(hookDir, "post-commit")

	if err := os.MkdirAll(hookDir, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: post-commit --install: mkdir: %v\n", err)
		return 1
	}

	existing, _ := os.ReadFile(hookPath)
	if strings.Contains(string(existing), "commandem post-commit") {
		fmt.Printf("commandem: post-commit hook already present at %s.\n", hookPath)
		return 0
	}

	var script string
	if len(existing) == 0 {
		script = "#!/bin/sh\ncommandem post-commit 2>/dev/null || true\n"
	} else {
		script = "\ncommandem post-commit 2>/dev/null || true\n"
	}

	f, err := os.OpenFile(hookPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o755)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: post-commit --install: %v\n", err)
		return 1
	}
	_, werr := fmt.Fprint(f, script)
	f.Close()
	if werr != nil {
		fmt.Fprintf(os.Stderr, "commandem: post-commit --install: write: %v\n", werr)
		return 1
	}
	if err := os.Chmod(hookPath, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: post-commit --install: chmod: %v\n", err)
		return 1
	}
	fmt.Printf("commandem: post-commit hook installed at %s.\n", hookPath)
	fmt.Println("commandem: lessons will be captured automatically after each commit.")
	return 0
}

// runGit runs a git command under dir and returns stdout as a string.
func runGit(dir string, args ...string) (string, error) {
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).Output()
	return string(out), err
}
