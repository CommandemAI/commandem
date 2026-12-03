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
// SUBCOMMAND DETECTION follows git's OWN global-option grammar, not just
// argv[1]: `git -C <dir> stash pop` is the DOMINANT form this repo's
// agents actually use (they constantly scope a command at a worktree), so
// a detector that only looked at argv[1] would miss most real traffic.
// The shim walks argv skipping every documented global option that can
// precede the subcommand (-C, -c, --git-dir, --work-tree, --namespace,
// --exec-path, --config-env, and the pathspec/pager/bare/no-replace-
// objects/no-optional-locks/*-path booleans -- see git(1)'s own SYNOPSIS)
// before deciding what the subcommand is, and does the same for `git
// stash`'s ACTION token (push/pop/.../list/show), so `-C dir stash pop`,
// `--git-dir=x stash`, and `--no-pager stash apply` are all caught exactly
// like a bare `git stash pop` would be. It also resolves ONE level of
// alias: a `-c alias.X=stash...` on the same command line, or a
// repo/global-configured `alias.X` (looked up once via a read-only `git
// config --get`, the real git, never the shim) whose value starts with
// "stash", makes invoking X equivalent to invoking stash directly; an
// alias whose value is a shell snippet (`!...stash...`) is refused
// UNCONDITIONALLY rather than parsed further (a conservative
// over-refusal, not a bypass -- see "known conservative behavior" below).
// The config lookup itself is skipped entirely when the subcommand is a
// RECOGNIZED GIT BUILTIN (gitBuiltinSubcommands): git itself always
// prefers a builtin over a same-named alias, so an alias named e.g.
// "status" can never actually run, and checking for one anyway doubled
// real git process counts for every agent-spawned call -- the common
// case, since nearly every git invocation is a builtin.
//
// HOOK BYPASS (owner decision, Mission m-1d38092f): the same shim also
// refuses a git call that skips or redirects hooks (the long bypass flag on
// a hook-running subcommand, `commit -n`, setting core.hooksPath by `git
// config` or `git -c`). Unregistered standalone fixtures may use local
// hooks settings. The judgment is NOT in the shell: the script asks
// the commandem binary (GuardArg, baked in at generation) which runs
// policy.GitArgvHookBypass, the one matcher the policy gate shares, so there
// is no second copy of the rules. A missing guard binary fails open (a
// best-effort floor never blocks git); COMMANDEM_ALLOW_HOOK_BYPASS=1 runs one
// refused command and logs it, like the stash override. Known conflict to
// watch: commandem's own helpers that call `git -c core.hooksPath=/dev/null`
// through PATH (swarmmerge, collabsync) would hit this shim if an agent runs
// them; they should resolve git through internal/gitbin.
//
// HONEST SCOPE (a best-effort floor, exactly like agents.RiskyToolDenylist
// -- raising the floor, not an airtight wall):
//
//   - `commandem open` launching an interactive claude session in a real
//     Terminal.app window is NOT covered. osascript types a command into
//     the user's OWN login shell; commandem never owns that shell's PATH,
//     and that path is closer to "the owner's own interactive shell" than
//     to an agent spawn anyway.
//   - A global option NOT in the recognized set makes the scanner GIVE UP
//     rather than guess: it stops looking for a subcommand at the first
//     unrecognized `-*` token and the call passes through unguarded. The
//     recognized set is git's full documented global-option grammar as of
//     this writing; a future git release adding a new one is a gap until
//     this list is updated (disclosed, not hidden).
//   - Alias resolution is ONE level only: an alias whose value invokes
//     ANOTHER alias that eventually reaches stash is not resolved
//     transitively (real git's alias expansion can chain; this shim does
//     not). Multiple `-c alias.X=` flags on one command line: the last
//     one matching the final subcommand name wins.
//   - Known conservative behavior, not a bypass: a `!`-prefixed (shell)
//     alias body containing "stash" anywhere is ALWAYS refused, even for
//     an alias that would only ever run `stash list`/`stash show` --
//     reliably parsing an arbitrary shell snippet is out of scope, so the
//     shim fails toward refusing rather than toward guessing it's safe.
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

	"github.com/CommandemAI/commandem/internal/policy"
	"github.com/CommandemAI/commandem/internal/refusals"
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

// scriptTemplate is the generated `git` wrapper. {{REAL_GIT}} is an
// ABSOLUTE path baked in at generation time and always exec'd directly
// (never via PATH), so the wrapper cannot recurse into itself no matter
// what PATH holds inside the child. Everything except a non-list/non-show
// `git stash ...` -- found anywhere git's own grammar would find it, not
// just at argv[1] -- passes through unchanged, byte-for-byte, via "$@".
//
// Placeholder substitution (strings.ReplaceAll in renderScript), not
// fmt.Sprintf: the script is full of literal "%" (shell parameter
// expansion operators %/%%, printf format strings) that would otherwise
// all need %%-escaping against Sprintf verbs -- a drift trap. Plain
// string replacement sidesteps that class of bug entirely.
const scriptTemplate = `#!/bin/sh
# Generated by commandem (internal/stashguard). Do not edit by hand --
# every commandem invocation regenerates this file.
#
# Refuses "git stash" (push/pop/apply/drop/branch/clear/create/store/save,
# and a bare "git stash") for any process commandem put this directory
# first on PATH for -- including when the subcommand is reached through a
# global option before it (git's own grammar: -C/-c/--git-dir/--work-tree/
# --namespace/--exec-path/--config-env and the pathspec/pager/bare/
# no-replace-objects/no-optional-locks/*-path booleans), or through a
# command-line (-c alias.X=...) or repo-configured (git config alias.X)
# alias whose expansion is itself "stash". "git stash list" / "git stash
# show" -- reached any of those ways -- are read-only and pass through.
#
# WHY: a stash is one ref PER REPOSITORY, shared across every worktree of
# that repo, not per worktree -- so a concurrent stash/pop between two
# agents in different worktrees of the SAME repo can silently apply one
# agent's pending changes into another agent's tree. See CLAUDE.md, "Git
# stashes are shared across worktrees". "git -C <dir> ..." is the
# DOMINANT form agents use to target a worktree, so this parses git's own
# global-option grammar instead of only checking argv[1].
set -euf

real_git={{REAL_GIT}}
log_file={{LOG_FILE}}
guard_bin={{GUARD_BIN}}
saw_cfg=0

# note_refusal counts one refusal in the content-free refusal log
# (internal/refusals) through the commandem binary: a rule id and the
# executable name only, never argv. Best-effort: it can never change the
# refusal's exit status.
note_refusal() {
  if [ -x "$guard_bin" ]; then
    "$guard_bin" --internal-refusal-note git_shim "$1" git >/dev/null 2>&1 || true
  fi
  return 0
}

# second_word prints the second IFS-split word of $1 (its own argument, a
# config/alias value), or "" when there's no second word. "set -f" above
# keeps this deliberate unquoted split from also pathname-expanding.
second_word() {
  set -- $1
  if [ "$#" -lt 2 ]; then
    printf ''
    return
  fi
  shift
  printf '%s' "$1"
}

subcommand=""
action=""
after_count=0
c_dirs=""
pending_alias_name=""
pending_alias_kind=""
pending_alias_value=""

# find_subcommand walks its OWN "$@" (a function has a separate positional
# parameter scope, so shifting here never touches the real script argv)
# skipping every git global option that can precede the subcommand, then
# records the first real positional as "subcommand" and the token right
# after it as "action" -- exactly the tokens git itself would use. A
# "-c alias.NAME=VALUE" whose VALUE looks like a stash alias is remembered
# (pending_alias_*) for the match below; -c itself is otherwise just
# skipped like any other global option. An option NOT in this list ends
# the scan (best-effort: see the package doc comment).
find_subcommand() {
  while [ "$#" -gt 0 ]; do
    case "$1" in
      -C)
        c_dirs="$c_dirs
${2:-}"
        shift 2 2>/dev/null || shift "$#"
        ;;
      -c)
        saw_cfg=1
        shift
        kv="${1:-}"
        shift 2>/dev/null || true
        case "$kv" in
          alias.*=*)
            aliasname="${kv#alias.}"
            aliasname="${aliasname%%=*}"
            aliasvalue="${kv#*=}"
            case "$aliasvalue" in
              stash*)
                pending_alias_name="$aliasname"
                pending_alias_kind=direct
                pending_alias_value="$aliasvalue"
                ;;
              '!'*stash*)
                pending_alias_name="$aliasname"
                pending_alias_kind=shell
                pending_alias_value="$aliasvalue"
                ;;
            esac
            ;;
        esac
        ;;
      --config-env)
        saw_cfg=1
        shift 2 2>/dev/null || shift "$#"
        ;;
      --git-dir|--work-tree|--namespace)
        shift 2 2>/dev/null || shift "$#"
        ;;
      --config-env=*)
        saw_cfg=1
        shift
        ;;
      --git-dir=*|--work-tree=*|--namespace=*|--exec-path=*|--exec-path)
        shift
        ;;
      --no-pager|-P|-p|--paginate|--bare|--no-replace-objects|--literal-pathspecs|--glob-pathspecs|--noglob-pathspecs|--icase-pathspecs|--no-optional-locks|--html-path|--man-path|--info-path)
        shift
        ;;
      -*)
        return
        ;;
      *)
        subcommand="$1"
        shift
        action="${1:-}"
        after_count="$#"
        return
        ;;
    esac
  done
}
find_subcommand "$@"

is_stash=0
alias_action=""
force_refuse=0
case "$subcommand" in
  stash)
    is_stash=1
    ;;
  "")
    ;;
  *)
    if [ -n "$pending_alias_kind" ] && [ "$subcommand" = "$pending_alias_name" ]; then
      is_stash=1
      if [ "$pending_alias_kind" = shell ]; then
        force_refuse=1
      else
        alias_action=$(second_word "$pending_alias_value")
      fi
    else
      # A subcommand git itself would resolve as a builtin can never
      # actually be a user alias (see below); everything else gets the
      # one-time config lookup to check.
      case "$subcommand" in
        {{GIT_BUILTINS}})
          # Git itself always prefers a builtin over a same-named
          # configured alias (an "alias.status = stash" can never
          # actually run -- the builtin always wins), so there is nothing
          # stash-shaped to resolve. Skip the config lookup entirely
          # instead of spawning a second real git process for every
          # single non-stash call this shim sees.
          ;;
        *)
          # One read-only config lookup through the REAL git (never the
          # shim) to resolve a repo/global-configured alias, e.g.
          # [alias] s = stash. Only reached for a subcommand git itself
          # could actually treat as an alias (i.e. not a recognized
          # builtin, per the case above).
          cfgval=$("$real_git" config --get "alias.$subcommand" 2>/dev/null) || cfgval=""
          case "$cfgval" in
            stash*)
              is_stash=1
              alias_action=$(second_word "$cfgval")
              ;;
            '!'*stash*)
              is_stash=1
              force_refuse=1
              ;;
          esac
          ;;
      esac
    fi
    ;;
esac

if [ "$is_stash" = "1" ]; then
  effective_action="$action"
  if [ -n "$alias_action" ]; then
    effective_action="$alias_action"
  fi
  if [ "$force_refuse" = "1" ]; then
    effective_action="__commandem_shell_alias__"
  fi
  case "$effective_action" in
    list|show)
      ;;
    *)
      if [ "${COMMANDEM_ALLOW_STASH:-}" = "1" ]; then
        ts=$(date -u +%Y-%m-%dT%H:%M:%SZ 2>/dev/null || echo unknown)
        {
          printf '%s allow cwd=%s argv=git' "$ts" "$(pwd 2>/dev/null || echo unknown)"
          for a in "$@"; do printf ' %s' "$a"; done
          printf '\n'
        } >> "$log_file" 2>/dev/null || true
        exec "$real_git" "$@"
      fi
      note_refusal stash
      echo "commandem: refused -- git stash is guarded for agent-spawned git." >&2
      echo "commandem: stashes are shared across every worktree of this repo; a concurrent pop can apply ANOTHER agent's changes (see CLAUDE.md, \"Git stashes are shared across worktrees\")." >&2
      echo "commandem: safe alternative -- commit your work in progress on your own branch (git commit -m wip). git stash list / git stash show still work to inspect without mutating." >&2
      echo "commandem: the owner can override once with COMMANDEM_ALLOW_STASH=1 (every override is logged)." >&2
      exit 1
      ;;
  esac
fi

# Hook-bypass rule (owner rule: no hook-bypass flag, no core.hooksPath
# redirect). The judgment is the SAME Go matcher the policy gate uses
# (policy.GitArgvHookBypass), reached through the commandem binary baked in
# at generation time; the shell only decides whether it is worth asking. A
# missing or failing guard binary never blocks git (best-effort floor): only
# the matcher's own refusal (exit 1) does.
need_guard=0
case "$subcommand" in
  commit|push|merge|rebase|am|cherry-pick|revert|pull|config)
    need_guard=1
    ;;
esac
if [ "$saw_cfg" = "1" ]; then
  need_guard=1
fi
if [ "$need_guard" = "1" ] && [ -x "$guard_bin" ]; then
  guard_rc=0
  guard_msg=$("$guard_bin" --internal-git-hook-guard "$@" 2>&1) || guard_rc=$?
  if [ "$guard_rc" = "1" ]; then
    if [ "${COMMANDEM_ALLOW_HOOK_BYPASS:-}" = "1" ]; then
      ts=$(date -u +%Y-%m-%dT%H:%M:%SZ 2>/dev/null || echo unknown)
      {
        printf '%s allow-hook-bypass cwd=%s argv=git' "$ts" "$(pwd 2>/dev/null || echo unknown)"
        for a in "$@"; do printf ' %s' "$a"; done
        printf '\n'
      } >> "$log_file" 2>/dev/null || true
    else
      echo "commandem: $guard_msg" >&2
      exit 1
    fi
  fi
fi

# ---- workbench ownership + push evidence --------------------------------
#
# WHY: the owner rule is "Do not change files in another lane's workbench";
# prose did not hold (agents switched branches in busy slots), so a switch,
# checkout, reset --hard/--merge, clean -f or a worktree restore in a slot
# another lane holds is refused, naming the holder. The identity decision is
# NOT made here: it is "commandem workbench owns", the one resolver that
# take and squadron membership also use (a shell comparison of session env
# vars diverged from them). Only that verb's exit status 1 refuses; exit 0,
# bad usage, a missing or older binary (unknown verb), or a signal all pass.
# Best-effort floor like the stash guard: a git invoked by absolute path,
# or --git-dir/--work-tree/alias forms, bypass it.

# target_dir prints the directory git would operate in (cwd plus -C chain).
target_dir() {
  (
    old_ifs="$IFS"
    IFS='
'
    for d in $c_dirs; do
      if [ -n "$d" ]; then cd "$d" 2>/dev/null || exit 1; fi
    done
    IFS="$old_ifs"
    pwd -P
  )
}

# check_lane refuses (exit 1) when the target worktree is another lane's.
check_lane() {
  tdir=$(target_dir) || return 0
  cm=$(command -v commandem 2>/dev/null) || return 0
  [ -n "$cm" ] || return 0
  if holder_msg=$("$cm" workbench owns --dir "$tdir" 2>&1 >/dev/null); then
    return 0
  else
    rc=$?
  fi
  [ "$rc" -eq 1 ] || return 0
  holder_line=$(printf '%s\n' "$holder_msg" | sed -n 1p)
  if [ "${COMMANDEM_WORKBENCH_OVERRIDE:-}" = "1" ]; then
    echo "commandem: WORKBENCH OVERRIDE -- git $subcommand in $tdir. ${holder_line:-another lane holds it}. Logged." >&2
    ts=$(date -u +%Y-%m-%dT%H:%M:%SZ 2>/dev/null || echo unknown)
    {
      printf '%s workbench-override dir=%s argv=git' "$ts" "$tdir"
      for a in "$@"; do printf ' %s' "$a"; done
      printf '\n'
    } >> "$log_file" 2>/dev/null || true
    return 0
  fi
  note_refusal other_lane_workbench
  echo "commandem: refused -- Do not change files in another lane's workbench." >&2
  [ -z "$holder_line" ] || echo "$holder_line" >&2
  echo "commandem: git $subcommand would change that tree's files." >&2
  echo "commandem: take your own slot: commandem workbench take <provider> <project>" >&2
  echo "commandem: the owner can override once with COMMANDEM_WORKBENCH_OVERRIDE=1 (disclosed on stderr and logged)." >&2
  exit 1
}

# changes_tree succeeds when this invocation can rewrite working-tree files.
changes_tree() {
  case "$subcommand" in
    switch|checkout) return 0 ;;
    reset)
      for a in "$@"; do
        case "$a" in --hard|--merge) return 0 ;; esac
      done
      return 1
      ;;
    clean)
      for a in "$@"; do
        case "$a" in
          --force) return 0 ;;
          --*) ;;
          -*f*) return 0 ;;
        esac
      done
      return 1
      ;;
    restore)
      staged=0
      for a in "$@"; do
        case "$a" in
          --staged) staged=1 ;;
          --worktree) return 0 ;;
          --*) ;;
          -*W*) return 0 ;;
          -*S*) staged=1 ;;
        esac
      done
      [ "$staged" = 1 ] && return 1
      return 0
      ;;
  esac
  return 1
}

case "$subcommand" in
  switch|checkout|reset|clean|restore)
    if changes_tree "$@"; then
      check_lane "$@"
    fi
    ;;
esac

# push: run the pre-push hook's Mission-trailer check BEFORE contacting the
# remote (fail fast with the hook's own message), then run the real push and
# print one machine-checkable result line.
zero_sha=0000000000000000000000000000000000000000

short_sha() {
  case "$1" in
    ""|"$zero_sha") printf 'none' ;;
    *) printf '%.9s' "$1" ;;
  esac
}

# push_parse sets remote, refspecs (newline separated) and skip_check from
# the arguments after "push" (its $1 is how many there are).
push_parse() {
  want="$1"
  shift
  shift $(( $# - want ))
  remote=""
  refspecs=""
  skip_check=0
  while [ "$#" -gt 0 ]; do
    case "$1" in
      --repo|-o|--push-option|--receive-pack|--exec)
        shift 2 2>/dev/null || shift "$#"
        ;;
      --delete|-d|--all|--mirror|--tags|--prune)
        skip_check=1
        shift
        ;;
      -*)
        shift
        ;;
      *)
        if [ -z "$remote" ]; then
          remote="$1"
        else
          refspecs="$refspecs
$1"
        fi
        shift
        ;;
    esac
  done
}

# push_lines prints pre-push stdin lines (local_ref local_sha remote_ref
# remote_sha) for the pushed refs, and sets result_ref to the first
# destination for the final line.
push_lines() {
  g() { "$real_git" -C "$tdir" "$@"; }
  if [ -z "$refspecs" ]; then
    br=$(g symbolic-ref -q --short HEAD 2>/dev/null) || return 0
    [ -n "$br" ] || return 0
    merge=$(g config --get "branch.$br.merge" 2>/dev/null || true)
    dst="${merge#refs/heads/}"
    [ -n "$dst" ] || dst="$br"
    lsha=$(g rev-parse -q --verify HEAD 2>/dev/null) || return 0
    rsha=$(g rev-parse -q --verify "refs/remotes/$remote/$dst" 2>/dev/null || echo "$zero_sha")
    printf '%s %s %s %s\n' "refs/heads/$br" "$lsha" "refs/heads/$dst" "$rsha"
    return 0
  fi
  old_ifs="$IFS"
  IFS='
'
  for spec in $refspecs; do
    IFS="$old_ifs"
    spec="${spec#+}"
    src="${spec%%:*}"
    case "$spec" in *:*) dst="${spec#*:}" ;; *) dst="$src" ;; esac
    [ -n "$src" ] || continue
    lsha=$(g rev-parse -q --verify "$src^{commit}" 2>/dev/null) || continue
    dst="${dst#refs/heads/}"
    rsha=$(g rev-parse -q --verify "refs/remotes/$remote/$dst" 2>/dev/null || echo "$zero_sha")
    printf '%s %s %s %s\n' "$src" "$lsha" "refs/heads/$dst" "$rsha"
  done
  IFS="$old_ifs"
}

if [ "$subcommand" = push ]; then
  push_parse "$after_count" "$@"
  tdir=$(target_dir) || tdir=.
  top=$("$real_git" -C "$tdir" rev-parse --show-toplevel 2>/dev/null || true)
  old_sha=$zero_sha
  result_ref="-"
  lines=""
  if [ -z "$remote" ]; then
    cur=$("$real_git" -C "$tdir" symbolic-ref -q --short HEAD 2>/dev/null || true)
    if [ -n "$cur" ]; then
      remote=$("$real_git" -C "$tdir" config --get "branch.$cur.remote" 2>/dev/null || true)
    fi
    [ -n "$remote" ] || remote=origin
  fi
  if [ "$skip_check" = 0 ] && [ -n "$top" ]; then
    lines=$(push_lines)
    result_ref=$(printf '%s\n' "$lines" | sed -n '1s/^[^ ]* [^ ]* refs\/heads\/\([^ ]*\) .*/\1/p')
    [ -n "$result_ref" ] || result_ref="-"
    hook=$(cd "$top" && "$real_git" rev-parse --git-path hooks/pre-push 2>/dev/null || true)
    case "$hook" in /*) ;; *) hook="$top/$hook" ;; esac
    if [ -n "$lines" ] && [ -x "$hook" ] && grep -q COMMANDEM_TRAILERS_ONLY "$hook" 2>/dev/null; then
      # Only the trailer check runs here; the full hook still runs in the real push.
      if ! (cd "$top" && printf '%s\n' "$lines" | COMMANDEM_TRAILERS_ONLY=1 "$hook" "$remote" "$remote"); then
        note_refusal mission_trailer
        echo "commandem: push refused before contacting the remote (Mission trailer check)." >&2
        old_sha=$(printf '%s\n' "$lines" | sed -n '1s/^[^ ]* [^ ]* [^ ]* //p')
        echo "commandem: push result: $remote $result_ref $(short_sha "$old_sha")..$(short_sha "$old_sha") exit=1" >&2
        exit 1
      fi
    fi
  fi
  if [ -n "$lines" ]; then
    old_sha=$(printf '%s\n' "$lines" | sed -n '1s/^[^ ]* [^ ]* [^ ]* //p')
  fi
  rc=0
  "$real_git" "$@" || rc=$?
  new_sha=$zero_sha
  if [ -n "$lines" ] && [ "$result_ref" != "-" ]; then
    new_sha=$("$real_git" -C "$tdir" rev-parse -q --verify "refs/remotes/$remote/$result_ref" 2>/dev/null || echo "$zero_sha")
  fi
  echo "commandem: push result: $remote $result_ref $(short_sha "$old_sha")..$(short_sha "$new_sha") exit=$rc" >&2
  # A landing on main from any worktree refreshes the install (decision and
  # disclosure live in the binary; a stale binary ignores the flag).
  if [ "$rc" = 0 ] && [ "$result_ref" = main ] && [ -n "$lines" ] && [ -x "$guard_bin" ]; then
    pushed_sha=$(printf '%s\n' "$lines" | sed -n '1s/^[^ ]* \([^ ]*\) .*/\1/p')
    # An older binary does not know the flag and exits non-zero: stay silent.
    if pp_out=$("$guard_bin" --internal-post-push-install "$tdir" "$remote" "$result_ref" "$pushed_sha" 2>&1); then
      [ -z "$pp_out" ] || printf '%s\n' "$pp_out" >&2
    fi
  fi
  exit "$rc"
fi

exec "$real_git" "$@"
`

// gitBuiltinSubcommands lists git's own built-in subcommand names (`git
// --list-cmds=builtins`, limited to the oldest supported Git: 2.43). Newer names
// backfill, diff-pairs, refs and replay deliberately retain alias lookup so
// Git 2.43 cannot execute same-named stash aliases past the guard. On newer
// Git, no-alias calls cost one lookup; same-named stash aliases are
// conservatively refused even when builtin precedence would ignore them.
// It exists ONLY to let
// the generated shim skip its alias-resolution config lookup for a name
// git would never treat as a configurable alias in the first place: git
// always prefers a builtin over a same-named alias, so "alias.status =
// stash" can never actually run, and checking for one before EVERY single
// non-stash call was a wasted `git config --get` subprocess -- doubling
// real git process counts for every agent-spawned git invocation
// (orchestration plan.md follow-up, 2026-10-14).
//
// This list only needs to be a SUBSET of the real git's builtins, never a
// superset: TestGitBuiltinsAreRealBuiltins asserts every entry here is
// still reported by the installed git, so a stale/wrong entry would be
// caught rather than silently skipping a lookup that should have run. An
// entry we're MISSING (a newer git version added a builtin after this list
// was captured) just costs one extra, harmless lookup for that
// subcommand -- exactly today's pre-fix behavior for everything -- never a
// false "this must be a builtin" that bypasses a real alias check.
var gitBuiltinSubcommands = []string{
	"add", "am", "annotate", "apply", "archive", "bisect",
	"blame", "branch", "bugreport", "bundle", "cat-file", "check-attr",
	"check-ignore", "check-mailmap", "check-ref-format", "checkout",
	"checkout--worker", "checkout-index", "cherry", "cherry-pick", "clean",
	"clone", "column", "commit", "commit-graph", "commit-tree", "config",
	"count-objects", "credential", "credential-cache",
	"credential-cache--daemon", "credential-store", "describe", "diagnose",
	"diff", "diff-files", "diff-index", "diff-tree",
	"difftool", "fast-export", "fast-import", "fetch", "fetch-pack",
	"fmt-merge-msg", "for-each-ref", "for-each-repo", "format-patch",
	"fsck", "fsck-objects", "fsmonitor--daemon", "gc", "get-tar-commit-id",
	"grep", "hash-object", "help", "hook", "index-pack", "init", "init-db",
	"interpret-trailers", "log", "ls-files", "ls-remote", "ls-tree",
	"mailinfo", "mailsplit", "maintenance", "merge", "merge-base",
	"merge-file", "merge-index", "merge-ours", "merge-recursive",
	"merge-recursive-ours", "merge-recursive-theirs", "merge-subtree",
	"merge-tree", "mktag", "mktree", "multi-pack-index", "mv", "name-rev",
	"notes", "pack-objects", "pack-redundant", "pack-refs", "patch-id",
	"pickaxe", "prune", "prune-packed", "pull", "push", "range-diff",
	"read-tree", "rebase", "receive-pack", "reflog", "remote",
	"remote-ext", "remote-fd", "repack", "replace", "rerere",
	"reset", "restore", "rev-list", "rev-parse", "revert", "rm",
	"send-pack", "shortlog", "show", "show-branch", "show-index",
	"show-ref", "sparse-checkout", "stage", "stash", "status",
	"stripspace", "submodule--helper", "switch", "symbolic-ref", "tag",
	"unpack-file", "unpack-objects", "update-index", "update-ref",
	"update-server-info", "upload-archive", "upload-archive--writer",
	"upload-pack", "var", "verify-commit", "verify-pack", "verify-tag",
	"version", "whatchanged", "worktree", "write-tree",
}

// gitBuiltinsCasePattern renders gitBuiltinSubcommands as a POSIX sh case
// pattern alternation (name|name|...), baked into the generated script at
// render time -- not a runtime git invocation, so this adds no subprocess
// cost to Dir() (which already has none).
func gitBuiltinsCasePattern() string {
	return strings.Join(gitBuiltinSubcommands, "|")
}

// GuardArg is the hidden first argument that makes the commandem binary act
// as the shim's hook-bypass judge (see cmd/commandem/main.go).
const GuardArg = "--internal-git-hook-guard"

// NoteArg is the hidden first argument the shim uses to count one of its own
// refusals: `<bin> --internal-refusal-note <source> <rule> <exe>`. It always
// exits 0 (see cmd/commandem/main.go).
const NoteArg = "--internal-refusal-note"

// RunNote records one shim refusal. The source is restricted to the shim's
// own; a bad call or a write failure is ignored and returns 0.
func RunNote(args []string) int {
	if len(args) == 3 && args[0] == refusals.SourceGitShim {
		_ = refusals.Record(args[0], args[1], args[2])
	}
	return 0
}

// guardBinary is the executable the shim asks for the hook-bypass verdict:
// this process's own binary, unless a test pins another.
func guardBinary() string {
	if p := strings.TrimSpace(os.Getenv("COMMANDEM_STASHGUARD_GUARD_BIN")); p != "" {
		return p
	}
	p, err := os.Executable()
	if err != nil {
		return ""
	}
	return p
}

// RunGuard is the guard entry point: it judges git's argv (without "git"),
// prints the refusal on stdout and returns exit code 1 for a hook bypass, 0
// otherwise. Shared matcher: policy.GitArgvHookBypass.
func RunGuard(args []string) int {
	if hb, bad := policy.GitArgvHookBypass(args); bad && (hb.Kind != "hooks-path" || !unregisteredFixtureCall(args)) {
		_ = refusals.Record(refusals.SourceHookBypass, hb.Kind, "git") // best-effort; never changes the verdict
		fmt.Println(hb.Message())
		return 1
	}
	return 0
}

func renderScript(realGit, logFile string) string {
	s := strings.ReplaceAll(scriptTemplate, "{{REAL_GIT}}", shQuote(realGit))
	s = strings.ReplaceAll(s, "{{GUARD_BIN}}", shQuote(guardBinary()))
	s = strings.ReplaceAll(s, "{{LOG_FILE}}", shQuote(logFile))
	s = strings.ReplaceAll(s, "{{GIT_BUILTINS}}", gitBuiltinsCasePattern())
	return s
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
	// Best-effort, independent of the git shim above: a timeout/tac write
	// failure (or the real binaries simply being present) must never
	// affect whether the stash guard itself is active.
	ensureAuxShims(dir)
	ensureBuildShims(dir)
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
