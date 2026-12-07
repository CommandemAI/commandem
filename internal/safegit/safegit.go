// Package safegit is the one place git is started on a tree an agent wrote.
//
// An agent run may be granted write access to its worktree's own gitdir (a
// commit from inside the sandbox needs index.lock and HEAD.lock there), so
// nothing under the worktree's git plumbing can be trusted once a run starts:
// the run can repoint <gitdir>/commondir or the .git file at a directory it
// controls, and the next unconfined `git status` would execute that
// directory's core.fsmonitor or hooks as the owner (audit C1, S2).
//
// Command therefore (1) refuses a recorded worktree whose plumbing drifted,
// (2) pins GIT_DIR/GIT_COMMON_DIR/GIT_WORK_TREE to the values recorded at
// creation, (3) forces core.fsmonitor off, hooks off and local-file protocol
// off, and (4) for a directory with no record still checks the one structural
// invariant git itself writes (<gitdir>/commondir is exactly "../..").
// TestNoRawGitOnRunTrees keeps new raw exec.Command("git") out of the packages
// that touch run trees.
package safegit

import (
	"context"
	"errors"
	"fmt"
	"github.com/CommandemAI/commandem/internal/sandbox"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

// ErrTampered means a worktree's git plumbing is not what was recorded.
var ErrTampered = errors.New("worktree git plumbing changed during the run")

// Pinned is a recorded worktree: Verify reports drift, PinEnv supplies the
// recorded GIT_DIR/GIT_COMMON_DIR/GIT_WORK_TREE.
type Pinned interface {
	Verify() error
	PinEnv() []string
	// ConfineRoots is non-nil when the run was sandboxed: git then runs inside
	// a seatbelt profile that can write only these roots.
	ConfineRoots() []string
}

var (
	mu       sync.RWMutex
	recorded = map[string]Pinned{}
)

func key(dir string) string {
	if r, err := filepath.EvalSymlinks(dir); err == nil {
		dir = r
	}
	return filepath.Clean(dir)
}

// Register records p for dir (the worktree root). Unregister drops it.
func Register(dir string, p Pinned) {
	mu.Lock()
	defer mu.Unlock()
	recorded[key(dir)] = p
}

// Unregister forgets dir.
func Unregister(dir string) {
	mu.Lock()
	defer mu.Unlock()
	delete(recorded, key(dir))
}

// Lookup returns the record for dir, or nil.
func Lookup(dir string) Pinned {
	mu.RLock()
	defer mu.RUnlock()
	return recorded[key(dir)]
}

// OverrideEnv returns the config overrides as GIT_CONFIG_COUNT/KEY/VALUE
// entries (git 2.31+, command-line precedence like -c) rather than -c
// arguments, so argv stays exactly what the caller wrote (tests and shims key
// on argument positions).
func OverrideEnv(hooks bool) []string {
	pairs := [][2]string{{"core.fsmonitor", "false"}, {"protocol.file.allow", "never"}, {"core.sshCommand", "false"}, {"diff.ignoreSubmodules", "all"}, {"submodule.recurse", "false"}}
	if !hooks {
		pairs = append(pairs, [2]string{"core.hooksPath", "/dev/null"})
	}
	env := []string{fmt.Sprintf("GIT_CONFIG_COUNT=%d", len(pairs))}
	for i, kv := range pairs {
		env = append(env, fmt.Sprintf("GIT_CONFIG_KEY_%d=%s", i, kv[0]), fmt.Sprintf("GIT_CONFIG_VALUE_%d=%s", i, kv[1]))
	}
	return env
}

// CleanEnv is the process environment without the repo-pointing GIT_* vars
// (so -C dir, not an inherited GIT_DIR from a hook, picks the repo).
func CleanEnv() []string {
	var out []string
	for _, e := range os.Environ() {
		switch {
		case strings.HasPrefix(e, "GIT_DIR="), strings.HasPrefix(e, "GIT_INDEX_FILE="),
			strings.HasPrefix(e, "GIT_WORK_TREE="), strings.HasPrefix(e, "GIT_COMMON_DIR="),
			strings.HasPrefix(e, "GIT_OBJECT_DIRECTORY="), strings.HasPrefix(e, "GIT_EXTERNAL_DIFF="),
			strings.HasPrefix(e, "GIT_CONFIG_COUNT="), strings.HasPrefix(e, "GIT_CONFIG_KEY_"), strings.HasPrefix(e, "GIT_CONFIG_VALUE_"):
			continue
		}
		out = append(out, e)
	}
	return append(out, "GIT_TERMINAL_PROMPT=0")
}

// Command returns a hardened `git -C dir args...`. When the tree cannot be
// trusted the returned command's Err is set, so Run/Output/Start fail with the
// reason without ever starting git. ctx may be nil.
func Command(ctx context.Context, dir string, args ...string) *exec.Cmd {
	return build(ctx, dir, false, CleanEnv(), args)
}

// CommandWithHooks is for the few places that INTENDS repository hooks to run
// (the post-merge installer after landing on the owner's trunk). It still
// verifies the tree and pins the dirs; only the hooks override is omitted.
func CommandWithHooks(ctx context.Context, dir string, args ...string) *exec.Cmd {
	return build(ctx, dir, true, CleanEnv(), args)
}

// CommandWithoutInheritedGitEnv hardens a Git command after discarding every
// inherited Git setting. Use it when discovering a worktree's own metadata.
func CommandWithoutInheritedGitEnv(ctx context.Context, dir string, args ...string) *exec.Cmd {
	var env []string
	for _, value := range os.Environ() {
		if !strings.HasPrefix(value, "GIT_") {
			env = append(env, value)
		}
	}
	env = append(env, "GIT_TERMINAL_PROMPT=0")
	return build(ctx, dir, false, env, args)
}

func build(ctx context.Context, dir string, hooks bool, env, args []string) *exec.Cmd {
	full := append([]string{"-C", dir}, args...)
	var cmd *exec.Cmd
	if ctx != nil {
		cmd = exec.CommandContext(ctx, "git", full...)
	} else {
		cmd = exec.Command("git", full...)
	}
	cmd.Env = append(env, OverrideEnv(hooks)...)
	if p := Lookup(dir); p != nil {
		if err := p.Verify(); err != nil {
			cmd.Err = err
			return cmd
		}
		cmd.Env = append(cmd.Env, p.PinEnv()...)
		if roots := p.ConfineRoots(); roots != nil {
			if err := Confine(cmd, roots); err != nil {
				cmd.Err = err
			}
		}
		return cmd
	}
	if err := CheckLinked(dir); err != nil {
		cmd.Err = err
	}
	return cmd
}

// Confine rewrites cmd (a `git ...` command) to run under the seatbelt profile
// that confines writes to roots and network to loopback. On a platform with no
// seatbelt it leaves cmd alone (the remaining hardening applies); on macOS a
// missing wrapper is an error, so the capture is refused rather than run
// unconfined.
func Confine(cmd *exec.Cmd, roots []string) error {
	if runtime.GOOS != "darwin" {
		return nil
	}
	if !sandbox.Available() {
		return errors.New("the run was sandboxed but the seatbelt wrapper is unavailable: refusing to run git on its tree unconfined")
	}
	name, args, ok := sandbox.WrapConfined("git", cmd.Args[1:], roots)
	if !ok {
		return errors.New("could not confine git for a sandboxed run: refusing to run it unconfined")
	}
	cmd.Path, cmd.Args = name, append([]string{name}, args...)
	return nil
}

// Output runs Command and returns stdout.
func Output(ctx context.Context, dir string, args ...string) (string, error) {
	out, err := Command(ctx, dir, args...).Output()
	return string(out), err
}

// CheckLinked enforces the structural invariant of a linked worktree: git
// writes <gitdir>/commondir as exactly "../..". Anything else was written by
// something else. A primary checkout (.git is a directory) or a non-repo has
// nothing to check.
func CheckLinked(dir string) error {
	b, err := os.ReadFile(filepath.Join(dir, ".git"))
	if err != nil {
		return nil
	}
	gd := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(string(b)), "gitdir:"))
	if gd == "" {
		return nil
	}
	if !filepath.IsAbs(gd) {
		gd = filepath.Join(dir, gd)
	}
	cd, err := os.ReadFile(filepath.Join(gd, "commondir"))
	if err != nil {
		return nil
	}
	if strings.TrimSpace(string(cd)) != "../.." {
		return fmt.Errorf("%w: %s/commondir is %q, not the standard ../..; refusing to run git there", ErrTampered, gd, strings.TrimSpace(string(cd)))
	}
	// Shape and back-link: a linked worktree's gitdir is <common>/worktrees/<name>
	// and points back at this tree's .git. This does NOT prove the common dir is
	// the owner's (that needs an owner-trusted anchor, a follow-up): it only
	// rejects the cheap repoints.
	if filepath.Base(filepath.Dir(gd)) != "worktrees" {
		return fmt.Errorf("%w: %s is not under a worktrees/ directory; refusing to run git there", ErrTampered, gd)
	}
	back, berr := os.ReadFile(filepath.Join(gd, "gitdir"))
	if berr != nil || resolve(strings.TrimSpace(string(back))) != resolve(filepath.Join(dir, ".git")) {
		return fmt.Errorf("%w: %s does not point back at %s; refusing to run git there", ErrTampered, gd, filepath.Join(dir, ".git"))
	}
	return nil
}

// VerifyDir reports drift of a recorded worktree. A turn must not start in a
// worktree whose plumbing changed (the sandbox grant and every git call that
// follows would be built from agent-controlled files). Unrecorded dirs pass.
func VerifyDir(dir string) error {
	if p := Lookup(dir); p != nil {
		return p.Verify()
	}
	return nil
}

func resolve(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return filepath.Clean(r)
	}
	return filepath.Clean(p)
}
