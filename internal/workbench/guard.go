package workbench

// The roadmap/manifest-write footgun (trigger, 2026-10-20 23:10-23:35):
// three coordinator-dispatched lanes, each working in its own `commandem
// workbench` (a linked git worktree registered as a DISTINCT project,
// Commandem-claude-<agent>), ran `commandem roadmap Commandem --add/--set/
// --add-comment ...`. resolveProject resolved "Commandem" to the PRIMARY
// checkout's registered working_dir -- correctly, by name -- and the verb
// wrote THAT directory's commandem.toml, leaving uncommitted Mission
// edits in the integration lane while the lane's own cwd sat in a
// completely different worktree. Each lane had to revert by hand.
//
// The mechanism is general, not roadmap-specific: ANY write verb that
// resolves a <pattern> to a working_dir and writes a file there can be
// invoked from a cwd that is a DIFFERENT worktree of the exact same git
// repository. That mismatch is never intentional in the steady state (an
// agent types a project NAME, not a path, so it has no way to notice its
// own cwd disagrees) and is cheap to detect: every worktree of one repo
// shares a single "common" .git directory, so comparing that shared
// identifier catches the drift regardless of which direction it runs --
// primary writing into a workbench, or a workbench writing into primary,
// or two sibling workbenches crossing into each other.
//
// DetectCrossWorktreeWrite is the one shared check; callers decide what to
// do with a non-nil result (refuse, or honor an explicit override flag).
// It is fail-open by design: any git failure (not a repo, git missing,
// a path that doesn't exist yet) resolves to "no violation detected"
// rather than blocking a write this guard was never meant to govern --
// the existing write-time errors in each verb still apply underneath.

import (
	"fmt"
	"path/filepath"

	"github.com/CommandemAI/commandem/internal/registry"
)

// CrossWorktreeWrite is returned by DetectCrossWorktreeWrite when a write
// aimed at TargetDir, invoked from a process whose cwd is CallerDir, would
// land in a DIFFERENT worktree of the SAME git repository than the one the
// process is actually running in.
type CrossWorktreeWrite struct {
	// CallerDir is the toplevel of the git worktree the process's cwd is
	// actually inside (e.g. a workbench's worktree dir, or the primary
	// checkout).
	CallerDir string
	// TargetDir is the resolved project's working_dir -- the file(s) a
	// write verb is about to touch.
	TargetDir string
	// CallerProject is the name of the REGISTERED project whose working_dir
	// exactly equals CallerDir, so a refusal can name the exact pattern the
	// caller should have typed instead. Empty when CallerDir isn't itself a
	// registered project (e.g. an ad hoc worktree nobody registered).
	CallerProject string
}

// Error satisfies the error interface so a caller that wants a plain
// message (logging, a generic error path) can use one directly; the CLI
// layer composes its own richer, actionable stderr output instead of
// relying on this string.
func (c CrossWorktreeWrite) Error() string {
	return fmt.Sprintf(
		"cwd is inside worktree %s but this write targets a different worktree of the same repository, %s",
		c.CallerDir, c.TargetDir)
}

// DetectCrossWorktreeWrite inspects callerCwd and targetWorkingDir and
// reports whether a write to targetWorkingDir, performed by a process whose
// current directory is callerCwd, would silently land in a DIFFERENT
// worktree than the one the process is actually running in. It returns nil
// when the write is safe to proceed as far as this guard is concerned:
//
//   - callerCwd is not inside any git worktree (nothing to compare against;
//     a plain directory outside any repo is not this guard's problem), or
//   - targetWorkingDir is not inside any git worktree, or
//   - the two belong to DIFFERENT repositories entirely (an unrelated
//     project resolved correctly; no footgun), or
//   - the two are the SAME worktree (the overwhelmingly common, correct
//     case: a human or agent working where they meant to).
//
// Every git failure degrades to "no violation detected" rather than an
// error: this guard adds a NEW safety net on top of existing write paths,
// and it must never itself break a write it wasn't designed to govern
// (e.g. a target directory that doesn't exist yet, or a machine without
// git on PATH in some exotic embedding). Callers that need an authoritative
// git failure still get one from the write operation itself.
func DetectCrossWorktreeWrite(callerCwd, targetWorkingDir string) *CrossWorktreeWrite {
	callerCommon, ok := commonDir(callerCwd)
	if !ok {
		return nil
	}
	targetCommon, ok := commonDir(targetWorkingDir)
	if !ok {
		return nil
	}
	if callerCommon != targetCommon {
		return nil // different repositories -- unrelated, not a violation
	}
	callerTop, err := gitToplevel(callerCwd)
	if err != nil {
		return nil
	}
	targetTop, err := gitToplevel(targetWorkingDir)
	if err != nil {
		return nil
	}
	if callerTop == targetTop {
		return nil // same worktree
	}
	return &CrossWorktreeWrite{
		CallerDir:     callerTop,
		TargetDir:     targetTop,
		CallerProject: registeredProjectAt(callerTop),
	}
}

// commonDir resolves the shared ".git" directory of the repository dir
// belongs to -- identical across every worktree of one repository, which
// is exactly why it's the right comparison (unlike a path prefix check,
// it needs no assumption about where worktrees live on disk). ok is false
// when dir is not inside a git working tree at all (or git could not be
// run), which this guard treats as "nothing to compare", not an error.
func commonDir(dir string) (string, bool) {
	out, err := git(dir, "rev-parse", "--git-common-dir")
	if err != nil {
		return "", false
	}
	// `git rev-parse --git-common-dir` prints a path RELATIVE TO dir when
	// the common dir and the per-worktree git dir are the same (the primary
	// checkout, where it's typically just ".git"), but an ABSOLUTE path when
	// invoked from a linked worktree (whose own git dir lives elsewhere).
	// Normalize both shapes against dir so the two sides of a comparison
	// are always the same kind of path.
	if !filepath.IsAbs(out) {
		out = filepath.Join(dir, out)
	}
	return resolvePath(out), true
}

// gitToplevel is the worktree ROOT dir belongs to (distinct per worktree,
// unlike commonDir).
func gitToplevel(dir string) (string, error) {
	out, err := git(dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", err
	}
	return resolvePath(out), nil
}

// resolvePath normalizes a path for comparison. git's OWN output is
// inconsistently resolved across these two calls: --show-toplevel and an
// ABSOLUTE --git-common-dir both resolve symlinks (observed: a macOS
// /var/... temp path comes back /private/var/...), while a RELATIVE
// --git-common-dir joined onto the caller's own (unresolved) dir argument
// above does not. Left alone, the exact same repository can compare
// unequal purely because of which git subcommand happened to resolve the
// symlink -- which is precisely what macOS's /tmp -> /private/tmp alias
// triggers for every test (and any real caller whose cwd is reached through
// a symlinked path). Route every comparison through EvalSymlinks so the
// two sides are always the same kind of path; fall back to Clean alone
// when the path doesn't exist to resolve (should not happen for a path git
// itself just reported, but failing open here matches the rest of this
// guard's fail-open posture).
func resolvePath(p string) string {
	if resolved, err := filepath.EvalSymlinks(p); err == nil {
		return filepath.Clean(resolved)
	}
	return filepath.Clean(p)
}

// registeredProjectAt returns the name of the registered project whose
// working_dir exactly equals dir, or "" when none is registered there (an
// unregistered worktree, or a registry load failure -- either way, the
// refusal message just omits the "use this pattern instead" suggestion
// rather than failing the whole check).
func registeredProjectAt(dir string) string {
	configs, err := registry.Load()
	if err != nil {
		return ""
	}
	// dir (the caller's git toplevel) is already symlink-resolved by
	// gitToplevel; a registry entry's working_dir may or may not be,
	// depending on how it was typed/added, so resolve it the same way
	// before comparing rather than assuming either form.
	want := resolvePath(dir)
	for _, c := range configs {
		if c.WorkingDir != "" && resolvePath(c.WorkingDir) == want {
			return c.Name
		}
	}
	return ""
}
