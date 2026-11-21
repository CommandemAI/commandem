// Package claudebin resolves the `claude` executable to an absolute
// path.
//
// Why this exists (not bare exec.LookPath("claude")): commandem's
// chat/agent/account dispatch is frequently spawned by the macOS
// menubar app, which - like any Finder/launchd-launched GUI -
// inherits a minimal PATH (/usr/bin:/bin:/usr/sbin:/sbin). The
// `claude` CLI installs to /opt/homebrew/bin or ~/.local/bin,
// NEITHER on that PATH, so exec.LookPath fails and chat never
// starts ("`claude` is not on PATH"). Same lesson already applied to
// locating the `commandem` binary itself (menubar findPolaris()).
//
// Returning an ABSOLUTE path also makes the subsequent exec
// PATH-independent and pins which `claude` runs when several versions
// are installed (e.g. a stale ~/.local/bin alongside a current
// homebrew one) - relevant because the chat proxy + the PreToolUse
// hook contract are version-sensitive.
package claudebin

import (
	"github.com/CommandemAI/commandem/internal/childenv"
	"github.com/CommandemAI/commandem/internal/simulation"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/CommandemAI/commandem/internal/stashguard"
)

// nestedSessionVars are the env markers Claude Code sets to detect a
// genuinely nested interactive session (which would share runtime
// resources). commandem may itself be launched from inside one -- the
// menubar app opened from a dev terminal, `commandem chat`/`ask` run from
// within Claude Code -- but a headless `claude -p` is a separate process
// tree, not a nested session, so the guard is a false positive here.
// Stripping CLAUDECODE is exactly the escape hatch claude's own error
// message documents.
var nestedSessionVars = []string{"CLAUDECODE", "CLAUDE_CODE_SSE_PORT"}

// gitRepoVars point a git command at a SPECIFIC repo, overriding its working
// directory. A headless agent runs in a specific dir (notably a `--worktree`
// throwaway checkout); if commandem was launched with these set (a git hook, a
// git wrapper, an editor task env), the agent's `git add && git commit` would
// land on the INHERITED repo's branch instead of where it is working --
// defeating worktree isolation, the barrier the RiskyToolDenylist relies on to
// permit `git commit`. Stripping them makes git honor the agent's cwd. (Audit
// H2; mirrors internal/worktree's own cleanGitEnv scrub.)
var gitRepoVars = []string{
	"GIT_DIR", "GIT_INDEX_FILE", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_OBJECT_DIRECTORY",
}

// CleanEnv returns the parent environment prepared for spawning a headless
// `claude`: the nested-session markers are stripped (a no-op when unset;
// strictly a false-positive fix that never widens what an agent may do),
// and PathDirs() is prepended to PATH so node/claude resolve even under a
// minimal GUI PATH. This is the SINGLE definition every claude spawn shares
// (agent runs, the chat proxy, the llm providers, auto-triage, brief-me) so
// the load-bearing strip cannot drift between hand-copied versions. It also
// carries internal/stashguard's `git` wrapper ahead of PATH, best-effort and
// a no-op when the guard is disabled or has nothing to wrap.
func CleanEnv() []string { return CleanEnvAt("") }

// CleanEnvAt selects one Claude config root without mutating the parent.
// CLAUDE_CONFIG_DIR is Claude's documented replacement for ~/.claude, so it
// isolates authentication, settings, sessions, memory, and model metadata.
func CleanEnvAt(configDir string) []string { return profileEnvAt(configDir, true) }

// StatusEnvAt prepares the same isolated profile environment without writing
// stashguard shims. It is ONLY for fixed-argv, read-only native status commands,
// not for agent turns or arbitrary commands.
func StatusEnvAt(configDir string) []string { return profileEnvAt(configDir, false) }

func profileEnvAt(configDir string, guard bool) []string {
	env := slices.DeleteFunc(childenv.WithoutServerTokens(os.Environ()), func(kv string) bool {
		if configDir != "" && strings.HasPrefix(kv, "CLAUDE_CONFIG_DIR=") {
			return true
		}
		for _, v := range nestedSessionVars {
			if strings.HasPrefix(kv, v+"=") {
				return true
			}
		}
		for _, v := range gitRepoVars { // Audit H2: keep the agent inside its cwd/worktree
			if strings.HasPrefix(kv, v+"=") {
				return true
			}
		}
		return false
	})
	env = EnsurePATH(env)
	// internal/stashguard: every claude spawn shares this one definition, so
	// the git-stash guard rides along for free on RunTurn's autonomous
	// family AND the interactive chat proxy's main turn, best-effort and
	// disabled/no-op when stashguard has nothing to guard (see its doc
	// comment for the honest scope).
	if guard {
		env = stashguard.PrependPATH(childenv.WithCommandemPath(env))
	}
	if configDir != "" {
		env = append(env, "CLAUDE_CONFIG_DIR="+configDir)
	}
	return env
}

// candidates is the ordered search list, mirroring a typical login
// shell's precedence: Apple-silicon homebrew first (the user's
// interactive `claude`), then the official installer locations, then
// Intel/usr-local. A package var so tests can substitute it.
var candidates = func() []string {
	c := []string{"/opt/homebrew/bin/claude"}
	if home, err := os.UserHomeDir(); err == nil {
		c = append(c,
			filepath.Join(home, ".local", "bin", "claude"),
			filepath.Join(home, ".claude", "local", "claude"))
	}
	return append(c, "/usr/local/bin/claude")
}

// Path returns the absolute path to `claude`, or "" if none is found
// (the caller emits a precise error). First existing executable in
// the candidate list wins; `exec.LookPath` (inherited PATH) is the
// last resort so a non-standard install still works from a normal
// shell.
//
// COMMANDEM_CLAUDE_BIN, when it names an executable, PINS `claude` ahead of
// the search below. Two uses: forcing a non-standard install (the proxy +
// PreToolUse hook are version-sensitive, so pinning which `claude` runs is a
// real need), and hermetic tests that must NEVER reach the real,
// quota-spending binary -- the /api/chat live-turn e2e points this at a fake.
// A set-but-nonexistent value falls THROUGH to the normal search rather than
// hard-failing, so a stale override can't silently break chat.
func Path() string {
	if path, enabled, err := simulation.Resolve("claude"); enabled {
		if err != nil {
			return ""
		}
		return path
	}
	if p := strings.TrimSpace(os.Getenv("COMMANDEM_CLAUDE_BIN")); p != "" && isExecutable(p) {
		return p
	}
	for _, c := range candidates() {
		if isExecutable(c) {
			return c
		}
	}
	if p, err := exec.LookPath("claude"); err == nil {
		return p
	}
	return ""
}

// NotFoundMsg is the shared, precise error text (lists where we
// looked) so every call site reports the same actionable message.
const NotFoundMsg = "`claude` not found (looked in /opt/homebrew/bin, " +
	"~/.local/bin, ~/.claude/local, /usr/local/bin, and $PATH)"

// InstalledVersion returns the bare semver of the resolved `claude`
// (e.g. "2.1.165" from "2.1.165 (Claude Code)"), or "" if claude isn't
// found or doesn't report a version. Used by the version watcher.
func InstalledVersion() string {
	p := Path()
	if p == "" {
		return ""
	}
	out, err := exec.Command(p, "--version").Output()
	if err != nil {
		return ""
	}
	fields := strings.Fields(strings.TrimSpace(string(out)))
	if len(fields) == 0 {
		return ""
	}
	return fields[0]
}

// PathDirs are the directories that must be on a child `claude`'s
// PATH for it to run when commandem is spawned with a minimal GUI PATH.
// Resolving the claude BINARY isn't enough: `claude` is a Node
// script (`#!/usr/bin/env node`), so its own PATH must also find
// `node` (and any tool it shells). Includes the resolved claude's
// own dir (node is normally installed beside it) plus the standard
// locations.
func PathDirs() []string {
	var dirs []string
	if p := Path(); p != "" {
		dirs = append(dirs, filepath.Dir(p))
	}
	dirs = append(dirs, "/opt/homebrew/bin", "/usr/local/bin")
	if home, err := os.UserHomeDir(); err == nil {
		dirs = append(dirs, filepath.Join(home, ".local", "bin"))
	}
	return dirs
}

// EnsurePATH returns env with PathDirs() PREPENDED to its PATH (the
// existing PATH is preserved after, so a richer inherited PATH still
// wins for anything we didn't add). Use for every `claude` exec so a
// GUI-minimal PATH still resolves node/claude and its tools.
func EnsurePATH(env []string) []string {
	pre := strings.Join(PathDirs(), ":")
	out := make([]string, 0, len(env)+1)
	found := false
	for _, kv := range env {
		if strings.HasPrefix(kv, "PATH=") {
			out = append(out, "PATH="+pre+":"+strings.TrimPrefix(kv, "PATH="))
			found = true
		} else {
			out = append(out, kv)
		}
	}
	if !found {
		out = append(out, "PATH="+pre)
	}
	return out
}

func isExecutable(path string) bool {
	fi, err := os.Stat(path)
	if err != nil || fi.IsDir() {
		return false
	}
	return fi.Mode()&0o111 != 0
}
