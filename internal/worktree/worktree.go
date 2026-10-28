// Package worktree isolates an agent run in a throwaway git worktree on a
// fresh branch, so an unattended agent (autopilot / runner) never mutates the
// user's live working tree. The caller runs the agent in Dir, then reviews the
// diff and merges or discards the branch. This is P2 of the conductor roadmap
// -- the local-first sandbox, the right-sized answer vs container sandboxes:
// the agent gets a real, writable checkout, but its blast radius is one branch
// you review before anything touches your working copy.
package worktree

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// Worktree is an isolated git worktree on a new branch off the repo's HEAD.
type Worktree struct {
	Repo   string // the source repo working dir
	Dir    string // the isolated worktree dir (under os.TempDir)
	Branch string // the new branch the agent works on
	base   string // the commit HEAD pointed at when created (the diff base)
}

// Base is the immutable commit from which this isolated branch was created.
func (w *Worktree) Base() string { return w.base }

// Create makes a worktree on a new branch off the repo's current HEAD. repoDir
// must be inside a git work tree with at least one commit. label seeds the
// branch name (sanitized); uniq disambiguates concurrent runs.
func Create(repoDir, label, uniq string) (*Worktree, error) {
	if !isGitRepo(repoDir) {
		return nil, fmt.Errorf("not a git repository: %s", repoDir)
	}
	base, err := git(repoDir, "rev-parse", "HEAD")
	if err != nil {
		return nil, fmt.Errorf("repo has no commits (worktree isolation needs a HEAD): %w", err)
	}
	// A short random suffix makes the branch collision-resistant: two runs in
	// the same wall-clock second (a second-resolution uniq) or a reused
	// timestamp would otherwise collide and the second `worktree add` would
	// fail before doing work. Create runs before the single-flight lock, so it
	// can't rely on serialization. (Audit L1.)
	branch := "polaris/" + sanitize(label) + "-" + sanitize(uniq) + "-" + randSuffix()
	dir, err := os.MkdirTemp("", "polaris-wt-")
	if err != nil {
		return nil, err
	}
	if _, err := git(repoDir, "worktree", "add", "-b", branch, dir, "HEAD"); err != nil {
		_ = os.RemoveAll(dir)
		return nil, fmt.Errorf("git worktree add: %w", err)
	}
	return &Worktree{Repo: repoDir, Dir: dir, Branch: branch, base: strings.TrimSpace(base)}, nil
}

// CreateAt makes a worktree on a new (unnamed-branch-less, detached) checkout
// of a SPECIFIC PAST commit -- unlike Create, which always isolates the
// repo's CURRENT HEAD. This is `deploy --rollback`'s primitive (owner
// decision 2026-10-28 §5): re-deploying an old commit when the primary
// checkout's HEAD has since moved on, without ever touching the primary
// checkout's own HEAD (the design's "Commandem never runs git checkout for
// you" invariant -- it isolates the OLD commit in a throwaway dir instead).
// commit must resolve to a real commit in repoDir; label/uniq are the same
// branch-naming inputs Create takes.
func CreateAt(repoDir, label, uniq, commit string) (*Worktree, error) {
	if !isGitRepo(repoDir) {
		return nil, fmt.Errorf("not a git repository: %s", repoDir)
	}
	resolved, err := git(repoDir, "rev-parse", "--verify", strings.TrimSpace(commit)+"^{commit}")
	if err != nil {
		return nil, fmt.Errorf("commit %q does not exist in %s: %w", commit, repoDir, err)
	}
	resolved = strings.TrimSpace(resolved)
	branch := "polaris/" + sanitize(label) + "-" + sanitize(uniq) + "-" + randSuffix()
	dir, err := os.MkdirTemp("", "polaris-wt-")
	if err != nil {
		return nil, err
	}
	if _, err := git(repoDir, "worktree", "add", "-b", branch, dir, resolved); err != nil {
		_ = os.RemoveAll(dir)
		return nil, fmt.Errorf("git worktree add: %w", err)
	}
	return &Worktree{Repo: repoDir, Dir: dir, Branch: branch, base: resolved}, nil
}

// Resume checks out an existing isolated run branch into a fresh temporary
// worktree. A context-review pause commits and removes its first checkout so
// the branch survives app relaunches without leaving a temp directory as the
// authority. The merge base remains the diff baseline for final review.
func Resume(repoDir, branch string) (*Worktree, error) {
	branch = strings.TrimSpace(branch)
	if !isGitRepo(repoDir) || branch == "" {
		return nil, errors.New("resume worktree requires a repository and branch")
	}
	if _, err := git(repoDir, "check-ref-format", "--branch", branch); err != nil {
		return nil, fmt.Errorf("invalid worktree branch: %w", err)
	}
	if _, err := git(repoDir, "rev-parse", "--verify", "refs/heads/"+branch); err != nil {
		return nil, fmt.Errorf("worktree branch no longer exists: %w", err)
	}
	base, err := git(repoDir, "merge-base", "HEAD", branch)
	if err != nil {
		return nil, fmt.Errorf("worktree branch has no merge base: %w", err)
	}
	dir, err := os.MkdirTemp("", "polaris-wt-")
	if err != nil {
		return nil, err
	}
	if _, err := git(repoDir, "worktree", "add", dir, branch); err != nil {
		_ = os.RemoveAll(dir)
		return nil, fmt.Errorf("git worktree add existing branch: %w", err)
	}
	return &Worktree{Repo: repoDir, Dir: dir, Branch: branch, base: strings.TrimSpace(base)}, nil
}

// Commit stages everything the agent changed and commits it on the branch, so
// the branch is a self-contained, reviewable unit. Returns false (no error) if
// the agent changed nothing. Uses an explicit commandem identity so it works even
// in a repo with no configured user.
func (w *Worktree) Commit(message string) (changed bool, err error) {
	if _, err := git(w.Dir, "add", "-A"); err != nil {
		return false, err
	}
	// `diff --cached --quiet` exits non-zero (err != nil) when something is
	// staged; exits 0 (err == nil) when the index matches HEAD == no change.
	if _, e := git(w.Dir, "diff", "--cached", "--quiet"); e == nil {
		return false, nil
	}
	if _, err := git(w.Dir,
		"-c", "user.name=polaris", "-c", "user.email=polaris@localhost",
		"commit", "-m", message); err != nil {
		return false, fmt.Errorf("commit: %w", err)
	}
	return true, nil
}

// HasCommits reports whether the branch has moved past its base -- work the
// agent committed ITSELF, which Commit's clean-index check cannot see (a clean
// index after `add -A` means "nothing uncommitted", not "nothing done").
func (w *Worktree) HasCommits() (bool, error) {
	head, err := git(w.Dir, "rev-parse", "HEAD")
	if err != nil {
		return false, err
	}
	return strings.TrimSpace(head) != w.base, nil
}

// Diff returns the unified diff of the branch vs its base (what the agent did).
func (w *Worktree) Diff() (string, error) {
	return git(w.Dir, "diff", w.base, "HEAD")
}

// Stat returns a short diffstat summary (files changed, +ins, -dels), trimmed.
func (w *Worktree) Stat() (string, error) {
	out, err := git(w.Dir, "diff", "--shortstat", w.base, "HEAD")
	return strings.TrimSpace(out), err
}

// Remove deletes the worktree DIR but keeps the branch (for later review/merge).
func (w *Worktree) Remove() error {
	_, err := git(w.Repo, "worktree", "remove", "--force", w.Dir)
	return err
}

// Discard removes the worktree dir AND deletes the branch (a throwaway run).
func (w *Worktree) Discard() error {
	_ = w.Remove()
	_, err := git(w.Repo, "branch", "-D", w.Branch)
	return err
}

func isGitRepo(dir string) bool {
	out, err := git(dir, "rev-parse", "--is-inside-work-tree")
	return err == nil && strings.TrimSpace(out) == "true"
}

// git runs `git -C dir <args...>` and returns stdout (stderr folded into errs).
// It runs with the inherited GIT_* repo-pointing vars stripped (see
// cleanGitEnv): otherwise, when commandem runs inside a git hook (e.g.
// pre-commit sets GIT_DIR / GIT_INDEX_FILE), those env vars override `-C dir`
// and the command targets the wrong repo ("index file open failed").
func git(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = cleanGitEnv()
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("%v: %s", err, strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), nil
}

// cleanGitEnv is the process environment with the repo-pointing GIT_* vars
// removed, so each git command targets the repo named by `-C dir` rather than
// an inherited one. Other GIT_* vars (e.g. GIT_AUTHOR_NAME) are kept.
func cleanGitEnv() []string {
	env := os.Environ()
	out := make([]string, 0, len(env))
	for _, e := range env {
		switch {
		case strings.HasPrefix(e, "GIT_DIR="),
			strings.HasPrefix(e, "GIT_INDEX_FILE="),
			strings.HasPrefix(e, "GIT_WORK_TREE="),
			strings.HasPrefix(e, "GIT_COMMON_DIR="),
			strings.HasPrefix(e, "GIT_OBJECT_DIRECTORY="):
			continue
		}
		out = append(out, e)
	}
	return out
}

// randSuffix is 4 hex chars of crypto randomness for branch uniqueness;
// falls back to a fixed token if the RNG fails (Create then relies on the
// timestamp uniq, the prior behavior).
func randSuffix() string {
	b := make([]byte, 2)
	if _, err := rand.Read(b); err != nil {
		return "x"
	}
	return hex.EncodeToString(b)
}

// sanitize reduces a label to a safe branch-name fragment.
func sanitize(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			b.WriteRune(r)
		case r == ' ':
			b.WriteRune('-')
		}
	}
	out := b.String()
	if out == "" {
		out = "run"
	}
	if len(out) > 40 {
		out = out[:40]
	}
	return out
}
