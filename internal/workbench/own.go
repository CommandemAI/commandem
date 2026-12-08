package workbench

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/support"
)

// OwnRegisteredDirs returns the directories (as registered, validated by their
// canonical paths) of the registered
// workbenches that belong to the repository checked out at baseDir. It reads
// files only (no git subprocess), so a gate can call it per decision.
//
// A project counts only when it is tagged agent-worktree, its .git is a
// regular file (not a symlink) whose gitdir resolves to
// <baseDir>/.git/worktrees/<name>, and that entry's gitdir back-pointer
// resolves to the workbench's own .git file. A forged pointer, a symlinked
// .git, another repository's worktree or a baseDir that is itself a linked
// worktree yields nothing.
func OwnRegisteredDirs(baseDir string, cfgs []registry.ProjectConfig) []string {
	base := canonical(support.ExpandHome(baseDir))
	if base == "" {
		return nil
	}
	common := filepath.Join(base, ".git")
	if info, err := os.Lstat(common); err != nil || !info.IsDir() {
		return nil
	}
	worktrees := filepath.Join(common, "worktrees")
	var out []string
	for _, c := range cfgs {
		if !hasTag(c.Tags, Tag) {
			continue
		}
		configured, err := filepath.Abs(support.ExpandHome(c.WorkingDir))
		if err != nil {
			continue
		}
		dir := canonical(configured)
		if dir == "" || dir == base {
			continue
		}
		if ownedBy(dir, worktrees) {
			// The path as registered: the classifier adds its resolved form
			// itself, as it does for the project root, so a command that
			// spells either the alias or the real path matches.
			out = append(out, filepath.Clean(configured))
		}
	}
	return out
}

func ownedBy(dir, worktrees string) bool {
	dotGit := filepath.Join(dir, ".git")
	info, err := os.Lstat(dotGit)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	gitDir := readGitdir(dotGit, dir)
	if gitDir == "" || filepath.Dir(gitDir) != worktrees {
		return false
	}
	back := readGitdirFile(filepath.Join(gitDir, "gitdir"), gitDir)
	return back != "" && back == canonical(dotGit)
}

// readGitdir parses a worktree's ".git" file ("gitdir: <path>").
func readGitdir(path, relTo string) string {
	b, err := os.ReadFile(path)
	if err != nil || len(b) > 4096 {
		return ""
	}
	line := strings.TrimSpace(string(b))
	if !strings.HasPrefix(line, "gitdir:") {
		return ""
	}
	p := strings.TrimSpace(strings.TrimPrefix(line, "gitdir:"))
	if !filepath.IsAbs(p) {
		p = filepath.Join(relTo, p)
	}
	return canonical(p)
}

// readGitdirFile parses <common>/worktrees/<name>/gitdir (a bare path).
func readGitdirFile(path, relTo string) string {
	b, err := os.ReadFile(path)
	if err != nil || len(b) > 4096 {
		return ""
	}
	p := strings.TrimSpace(string(b))
	if p == "" {
		return ""
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(relTo, p)
	}
	return canonical(p)
}

func canonical(p string) string {
	if p == "" {
		return ""
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return ""
	}
	r, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return ""
	}
	return filepath.Clean(r)
}

func hasTag(tags []string, want string) bool {
	for _, t := range tags {
		if t == want {
			return true
		}
	}
	return false
}
