// Package stashguard confines an agent process commandem spawns (claude,
// codex, gemini, the local tool executor) so it cannot run `git stash`.
//
// TRIGGER: on 2026-10-13 four separate agents ran `git stash` against an
// explicit standing instruction not to. Instruction did not hold, so this
// is the gate -- the same move the workbench-gate pre-commit hook made for
// the untracked-file race, and the same doctrine agents.RiskyToolDenylist
// already applies to push/history-rewrite/ssh: "tell the agent not to" is
// not enforcement when the agent can still run the command.
//
// WHY STASH SPECIFICALLY: a git stash is one ref PER REPOSITORY, shared
// across every worktree of that repository -- not per worktree. CLAUDE.md
// records a 2026-10-05 incident where a concurrent pop applied one agent's
// pending changes into a DIFFERENT agent's worktree, because two lanes
// raced over the same shared stash. A workbench gives each agent its own
// branch, index, and working files; a stash reaches across all of that and
// mutates shared repo state no single agent owns.
//
// MECHANISM: a `git` wrapper script, generated once per commandem process
// and placed FIRST on a spawned agent's PATH (ahead of the real git),
// refuses every `git stash` subcommand except the read-only `list`/`show`,
// names the reason and the safe alternative, and exits nonzero. Every other
// invocation -- including an allowed stash call -- execs the REAL git,
// resolved to an absolute path and baked into the script at generation
// time, so passthrough is byte-exact and the wrapper can never re-invoke
// itself regardless of what PATH looks like inside the agent's process.
//
// HONEST SCOPE (a best-effort floor, exactly like agents.RiskyToolDenylist
// -- raising the floor, not an airtight wall):
//
//   - `commandem open` launching an interactive claude session in a real
//     Terminal.app window is NOT covered. osascript types a command into
//     the user's OWN login shell; commandem never owns that shell's PATH,
//     and that path is closer to "the owner's own interactive shell" than
//     to an agent spawn anyway.
//   - A global git flag that moves the subcommand off argv[1] bypasses the
//     detector, which only inspects argv[1]: `git -C <dir> stash pop`,
//     `git --git-dir=... stash pop`. The same class of gap the denylist
//     doc already names for `git -C <dir> push`.
//   - Any invocation of git by absolute path (`/usr/bin/git stash pop`),
//     or through a non-CLI git implementation (libgit2, a language git
//     binding) that never execs the `git` binary at all, bypasses a
//     PATH-order trick by construction.
//   - A child whose PATH gets reset rather than extended -- notably
//     `internal/agents.localShell`, which runs `/bin/zsh -lc` as a LOGIN
//     shell: a user dotfile that unconditionally overwrites PATH (rather
//     than prepending/appending to the inherited one) can push the shim
//     dir back off PATH before the command runs.
//
// Each gap is disclosed, not hidden, matching the project's "disclosure,
// not immutability" invariant for every other liftable/best-effort floor.
package stashguard

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// OverrideEnv is the owner's explicit, one-shot escape hatch: when set to
// "1" in the SHIM's runtime environment, a refused stash call runs anyway
// and the attempt is appended to the durable overrides log. Named like the
// agent runtime's other named exceptions (autopilot --allow-web,
// COMMANDEM_CHAT_ALLOW_OVERRIDE): disclosed, logged, never silent.
const OverrideEnv = "COMMANDEM_ALLOW_STASH"

// DisableEnv turns the guard off entirely for this process tree (and every
// child it spawns, since env is inherited). The pref-driven escape hatch
// (see internal/support.Preferences.StashGuardDisabled) seeds this via
// ApplyEnv, mirroring every other pref-backed env toggle in the project.
const DisableEnv = "COMMANDEM_NO_STASH_GUARD"

// realGitEnvOverride pins real-git resolution to an exact path -- the same
// shape as COMMANDEM_CLAUDE_BIN / COMMANDEM_CODEX_BIN, and the seam hermetic
// tests use instead of mutating a package-level var.
const realGitEnvOverride = "COMMANDEM_STASHGUARD_REAL_GIT"

const binName = "git"

// Enabled reports whether the guard applies to this process. DisableEnv is
// the single source of truth at request time; internal/support's ApplyEnv
// seeds it from the persisted pref so both agree.
func Enabled() bool {
	return strings.TrimSpace(os.Getenv(DisableEnv)) == ""
}

// supported reports whether this platform can run the generated shim at
// all. The script is POSIX sh; Windows has no /bin/sh and no PATH-ordered
// executable-extension-less resolution, so this degrades to a no-op there,
// like the iCloud/VS Code checks already do on non-macOS.
func supported() bool { return runtime.GOOS != "windows" }

// binDir is where the shim's `git` wrapper lives.
func binDir() string { return support.Path("stashguard", "bin") }

// logPath is the durable, append-only record of every logged override.
func logPath() string { return support.Path("stashguard", "overrides.log") }

func isExecutableFile(p string) bool {
	fi, err := os.Stat(p)
	if err != nil || fi.IsDir() {
		return false
	}
	return fi.Mode()&0o111 != 0
}

// realGitCandidates mirrors codexbin/geminibin's own search order: the
// common install locations, checked before falling back to a PATH lookup.
// A package var so a future platform addition is one line, not a rewrite.
var realGitCandidates = func() []string {
	return []string{"/opt/homebrew/bin/git", "/usr/bin/git", "/usr/local/bin/git"}
}

// resolveRealGit returns an absolute path to the REAL git binary, never the
// shim's own path -- the recursion guard. shimDir is excluded from every
// candidate so a contaminated PATH at generation time (commandem itself
// somehow launched with the shim dir already first) can't resolve to
// itself. Returns "" when git can't be found at all; callers must treat
// that as "nothing to guard," never fail the spawn over it.
func resolveRealGit(shimDir string) string {
	cands := append([]string{}, realGitCandidates()...)
	if p := strings.TrimSpace(os.Getenv(realGitEnvOverride)); p != "" {
		cands = append([]string{p}, cands...)
	}
	for _, c := range cands {
		if filepath.IsAbs(c) && isExecutableFile(c) && filepath.Dir(c) != shimDir {
			return c
		}
	}
	if p, err := exec.LookPath("git"); err == nil {
		if abs, aerr := filepath.Abs(p); aerr == nil {
			p = abs
		}
		if isExecutableFile(p) && filepath.Dir(p) != shimDir {
			return p
		}
	}
	return ""
}

// shQuote single-quote-wraps s for a POSIX sh literal. Mirrors
// internal/agents.shellQuote / internal/actions.shellQuote -- each spawn
// surface that generates shell carries its own tiny copy rather than a
// shared dependency for four lines.
func shQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// scriptTemplate is the generated `git` wrapper. real_git is an ABSOLUTE
// path baked in at generation time and always exec'd directly (never via
// PATH), so the wrapper cannot recurse into itself no matter what PATH
// holds inside the child. Everything except a non-list/non-show `git
// stash ...` passes through unchanged, byte-for-byte, via "$@".
const scriptTemplate = `#!/bin/sh
# Generated by commandem (internal/stashguard). Do not edit by hand --
# every commandem invocation regenerates this file.
#
# Refuses "git stash" (push/pop/apply/drop/branch/clear/create/store/save,
# and a bare "git stash") for any process commandem put this directory
# first on PATH for. "git stash list" / "git stash show" are read-only and
# pass through like every other git subcommand.
#
# WHY: a stash is one ref PER REPOSITORY, shared across every worktree of
# that repo, not per worktree -- so a concurrent stash/pop between two
# agents in different worktrees of the SAME repo can silently apply one
# agent's pending changes into another agent's tree. See CLAUDE.md, "Git
# stashes are shared across worktrees".
set -eu

real_git=%s
log_file=%s

if [ "${1:-}" = "stash" ]; then
  case "${2:-}" in
    list|show)
      ;;
    *)
      if [ "${COMMANDEM_ALLOW_STASH:-}" = "1" ]; then
        ts=$(date -u +%%Y-%%m-%%dT%%H:%%M:%%SZ 2>/dev/null || echo unknown)
        {
          printf '%%s allow cwd=%%s argv=git' "$ts" "$(pwd 2>/dev/null || echo unknown)"
          for a in "$@"; do printf ' %%s' "$a"; done
          printf '\n'
        } >> "$log_file" 2>/dev/null || true
        exec "$real_git" "$@"
      fi
      echo "commandem: refused -- git stash is guarded for agent-spawned git." >&2
      echo "commandem: stashes are shared across every worktree of this repo; a concurrent pop can apply ANOTHER agent's changes (see CLAUDE.md, \"Git stashes are shared across worktrees\")." >&2
      echo "commandem: safe alternative -- commit your work in progress on your own branch (git commit -m wip). git stash list / git stash show still work to inspect without mutating." >&2
      echo "commandem: the owner can override once with COMMANDEM_ALLOW_STASH=1 (every override is logged)." >&2
      exit 1
      ;;
  esac
fi
exec "$real_git" "$@"
`

func renderScript(realGit, logFile string) string {
	return fmt.Sprintf(scriptTemplate, shQuote(realGit), shQuote(logFile))
}

// Dir ensures the shim directory and its `git` wrapper are present and
// current, returning the directory to prepend to a child's PATH. Returns
// ("", nil) -- never an error a caller must act on -- when the guard is
// disabled, the platform can't run the shim (Windows), the support dir
// can't be resolved (a home-less environment), or git itself can't be
// found: in every case there is nothing to guard, and a spawn must never
// fail because this best-effort floor couldn't set up. A non-nil error is
// reserved for "the guard WANTS to apply but couldn't write its shim,"
// which callers are still expected to treat as non-fatal (see PrependPATH).
func Dir() (string, error) {
	if !Enabled() || !supported() {
		return "", nil
	}
	dir := binDir()
	if dir == "" {
		return "", nil
	}
	realGit := resolveRealGit(dir)
	if realGit == "" {
		return "", nil
	}
	script := renderScript(realGit, logPath())
	path := filepath.Join(dir, binName)
	if cur, err := os.ReadFile(path); err != nil || string(cur) != script {
		if err := store.WriteAtomic(path, []byte(script), 0o755); err != nil {
			return "", fmt.Errorf("stashguard: write shim: %w", err)
		}
	}
	return dir, nil
}

// PrependPATH returns env with the shim directory PREPENDED to PATH (ahead
// of everything already there), so a spawned agent's `git` resolves to the
// wrapper before the real binary. Best-effort by construction: any failure
// to set up the shim (Dir returning an error, or "" because there's
// nothing to guard) returns env UNCHANGED rather than blocking the spawn --
// this floor must never be the reason an agent fails to start.
func PrependPATH(env []string) []string {
	dir, err := Dir()
	if err != nil || dir == "" {
		return env
	}
	out := make([]string, 0, len(env)+1)
	found := false
	for _, kv := range env {
		if strings.HasPrefix(kv, "PATH=") {
			out = append(out, "PATH="+dir+string(os.PathListSeparator)+strings.TrimPrefix(kv, "PATH="))
			found = true
		} else {
			out = append(out, kv)
		}
	}
	if !found {
		out = append(out, "PATH="+dir)
	}
	return out
}

// DisclosureLine is the one-line stderr notice printed at every agent
// spawn when the guard is active, matching the project's existing
// disclosure doctrine (policy.EffectiveFor(...).DisclosureLines(), the
// --allow-web notice): a lift or a guard is named on stderr every time, no
// silent posture. "" when the guard does not apply here at all.
func DisclosureLine() string {
	if !Enabled() || !supported() {
		return ""
	}
	return "commandem: git stash guarded for this agent run (list/show allowed; " +
		OverrideEnv + "=1 overrides once and is logged; " + DisableEnv + "=1 disables the guard)"
}
