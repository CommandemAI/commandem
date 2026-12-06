package agents

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// grokGitRoots returns the write roots a Grok lane needs to run `git commit`
// from a linked worktree (a workbench), and nothing more. A linked worktree
// keeps its index, HEAD, logs and lock files in <common>/worktrees/<bench>,
// and shares objects and branch refs with the common directory, all outside
// the lane's workspace. Granted, and why each is needed (measured with a real
// commit in a linked worktree):
//
//	<common>/worktrees/<bench>   index, index.lock, HEAD, ORIG_HEAD, COMMIT_EDITMSG, logs/HEAD
//	<common>/objects             new loose objects (and tmp_obj_*)
//	<common>/refs/heads          the branch ref and its <ref>.lock
//	<common>/logs/refs/heads     the branch reflog
//
// Never granted: the common directory itself (hooks/ and config are code
// execution and policy), packed-refs, refs/tags, HEAD, info/, or any other
// bench's worktrees/<name>. Anything that is not a linked worktree of a
// repository whose back-pointer names this very working tree yields none.
// Granting refs/heads lets the lane move any local branch: that is inherent
// to committing and is bounded by the objects it can create.
func grokGitRoots(workDir string) []string {
	gitDir, common, ok := grokLinkedWorktree(workDir)
	if !ok {
		return nil
	}
	roots := []string{gitDir}
	for _, rel := range []string{"objects", filepath.Join("refs", "heads"), filepath.Join("logs", "refs", "heads")} {
		path := filepath.Join(common, rel)
		// git creates these on demand; the sandbox needs them to exist to
		// name them as a root. refs/heads and logs/refs/heads only.
		if rel != "objects" {
			_ = os.MkdirAll(path, 0o755)
		}
		dir := grokWorkspaceDirectory(path)
		if dir == "" || dir != path {
			return nil
		}
		roots = append(roots, dir)
	}
	return roots
}

// grokLinkedWorktree resolves, symlinks included, the per-worktree git
// directory and the common directory of workDir, and accepts only a
// <common>/worktrees/<name> layout whose gitdir back-pointer names workDir's
// own .git file.
func grokLinkedWorktree(workDir string) (gitDir, common string, ok bool) {
	top := grokWorkspaceDirectory(workDir)
	if top == "" {
		return "", "", false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	query := func(flag string) string {
		cmd := exec.CommandContext(ctx, "git", "rev-parse", flag)
		cmd.Dir = top
		cmd.Env = grokGitQueryEnv()
		out, err := cmd.Output()
		if err != nil {
			return ""
		}
		p := strings.TrimSpace(string(out))
		if p == "" {
			return ""
		}
		if !filepath.IsAbs(p) {
			p = filepath.Join(top, p)
		}
		return grokWorkspaceDirectory(p)
	}
	gitDir, common = query("--git-dir"), query("--git-common-dir")
	if gitDir == "" || common == "" || gitDir == common {
		return "", "", false
	}
	if filepath.Dir(gitDir) != filepath.Join(common, "worktrees") || !grokBenchName.MatchString(filepath.Base(gitDir)) {
		return "", "", false
	}
	// The worktree's .git is a file naming gitDir, and gitDir/gitdir names
	// that .git file back: both directions must agree on this working tree.
	dotGit := filepath.Join(top, ".git")
	if info, err := os.Lstat(dotGit); err != nil || !info.Mode().IsRegular() {
		return "", "", false
	}
	raw, err := os.ReadFile(filepath.Join(gitDir, "gitdir"))
	if err != nil {
		return "", "", false
	}
	back := strings.TrimSpace(string(raw))
	if real, err := filepath.EvalSymlinks(filepath.Dir(back)); err != nil || filepath.Join(real, filepath.Base(back)) != dotGit {
		return "", "", false
	}
	return gitDir, common, true
}

// grokBenchName is the shape of a linked worktree's directory name; it also
// becomes part of the sandbox profile name.
var grokBenchName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)

// grokGitQueryEnv drops git variables that would redirect the query away
// from the lane's working directory.
func grokGitQueryEnv() []string {
	var env []string
	for _, e := range os.Environ() {
		if strings.HasPrefix(e, "GIT_") {
			continue
		}
		env = append(env, e)
	}
	return env
}

// grokBenchProfile names the sandbox profile for a lane that holds git roots.
// One profile per bench, because the roots differ per bench and a shared
// GROK_HOME refuses a profile whose definition changed.
func grokBenchProfile(roots []string) string {
	for _, r := range roots {
		if filepath.Base(filepath.Dir(r)) == "worktrees" {
			return grokSandboxProfile + "-" + filepath.Base(r)
		}
	}
	return grokSandboxProfile
}
