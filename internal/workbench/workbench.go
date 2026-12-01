// Package workbench manages DURABLE per-agent git worktrees so several
// coding agents can work a repo concurrently without giving up trunk-based
// development.
//
// Why this exists (the causal chain, 2026-09-14). Two agents on ONE checkout
// collide in two ways that cost real time:
//
//   - The per-project agent lock keys on the working DIR, and its
//     interactive-chat carve-out caps a repo at two concurrent chats. A third
//     agent is refused outright ("codex is busy on another run").
//   - pre-commit stashes unstaged tracked changes before running hooks, which
//     SPLITS one agent's untracked new file from its unstaged dependency and
//     fails the build check for EVERY committer, not just that agent. That
//     wedged this repo until the half-finished work was committed.
//
// A separate worktree fixes both by construction: its own lock key, its own
// index and working files. The cost is a branch per agent, and an unlanded
// branch is exactly the 102-commit divergence this project learned to avoid.
// So Land is the load-bearing verb here, not New: it rebases the agent branch
// onto trunk, fast-forwards trunk, and leaves the branch EQUAL to trunk, so
// divergence returns to zero every time it runs. Run it per logical unit, the
// way you would push to trunk.
//
// Safety rules, all enforced in pure code (decideLand/decideRemove) so they
// are testable without git: never land a dirty worktree (uncommitted work is
// the agent's, not ours to stash), never force anything, and never drop
// unlanded commits without an explicit override.
package workbench

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/workbenchlane"
)

// BranchPrefix namespaces agent branches so `git branch --list agent/*`
// enumerates them and they cannot be confused with a human's work.
const BranchPrefix = "agent/"

// Tag marks a registered workbench project so surfaces can tell it from a real
// project (the sidebar hides it; snapshot attributes its unlanded state to the
// base project; brief skips it). One source of truth for the string lives in
// internal/workbenchlane (extracted 2026-10-29 so internal/registry can
// reuse it without an import cycle); this is that same constant.
const Tag = workbenchlane.Tag

// DirName is the parent directory (a sibling of the repo) that holds agent
// worktrees. A sibling, not a subdirectory: a worktree nested inside the repo
// shows up in the repo's own file walks, health checks and `scan`. Source of
// truth in internal/workbenchlane; see Tag's comment.
const DirName = workbenchlane.DirName

// State is a workbench as git reports it. Pure decision functions take this
// rather than shelling out, so every safety rule is unit-testable.
type State struct {
	Agent   string
	Project string // registered project name, e.g. "Commandem-codex"
	Branch  string // e.g. "agent/codex"
	Dir     string
	Trunk   string // the branch Land targets, e.g. "main"
	Dirty   bool   // uncommitted changes in the worktree
	Ahead   int    // commits on Branch not on Trunk
	Behind  int    // commits on Trunk not on Branch
	// LandedBy is the short Trunk commit whose content already holds the
	// branch's work when its commits are not ancestors of Trunk (rewritten
	// or squashed). Ahead is 0 then; this says why.
	LandedBy string
	// InBatch names the batch/* branches (without the prefix) that hold
	// this lane's work, by ancestry or by patch content. Derived from git on
	// every read and stored nowhere; empty when the lane is in sync, landed
	// or in no batch.
	// Comma-joined so State stays comparable; see Batches.
	InBatch string

	// Missing is true when git's own worktree administrative record still
	// names this workbench (so Agent/Branch/Dir are known) but its working
	// directory is gone -- e.g. removed out from under git by a concurrent
	// `rm -rf` or a crashed cleanup, observed intermittently on this project
	// during concurrent workbench removals. git itself calls this state
	// "prunable" (`git worktree list --porcelain` adds a `prunable ...`
	// line); Dirty/Ahead/Behind are meaningless here (the git calls that
	// would compute them fail against a nonexistent directory) and stay at
	// their zero values. List reports a Missing entry instead of failing
	// its entire listing over one broken workbench.
	Missing bool

	// Slot is the pool slot name when the worktree sits at its pool folder
	// (DirFor). Empty for a worktree identified by branch only. Additive.
	Slot string
}

// Batches is InBatch as a list.
func (s State) Batches() []string {
	if s.InBatch == "" {
		return nil
	}
	return strings.Split(s.InBatch, ",")
}

// Diverged reports whether the branch has drifted from trunk at all. A
// workbench that is neither ahead nor behind is in the state Land leaves it.
func (s State) Diverged() bool { return s.Ahead > 0 || s.Behind > 0 }

// BranchFor is the branch name for an agent's workbench.
func BranchFor(agent string) string { return BranchPrefix + Slugify(agent) }

// ProjectFor is the REGISTERED project name for an agent's workbench. It is
// deliberately distinct from the base project: registering the worktree under
// the base name would repoint the base entry at the worktree, and the lock
// keys on the working dir, so a distinct entry is what buys the second slot.
func ProjectFor(baseProject, agent string) string {
	return baseProject + "-" + Slugify(agent)
}

// DirFor places the worktree in a `worktrees/` sibling of the repo.
func DirFor(baseWorkingDir, baseProject, agent string) string {
	parent := filepath.Dir(filepath.Clean(baseWorkingDir))
	return filepath.Join(parent, DirName, Slugify(baseProject)+"-"+Slugify(agent))
}

// Slugify lowercases and keeps [a-z0-9-], collapsing runs. Kept local rather
// than reusing registry.Slug so a change to registry filenames cannot silently
// move worktree paths on disk.
func Slugify(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(s) {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
			dash = false
		default:
			if !dash && b.Len() > 0 {
				b.WriteByte('-')
				dash = true
			}
		}
	}
	return strings.Trim(b.String(), "-")
}

// LandAction is what Land will actually do, decided before anything runs.
type LandAction struct {
	Rebase bool // branch is behind trunk; replay its commits on top
	FF     bool // branch has commits trunk lacks; fast-forward trunk
	NoOp   bool // already equal to trunk
}

// DecideLand is the trunk-discipline core, kept pure.
//
// It REFUSES a dirty worktree rather than stashing: the uncommitted work
// belongs to the agent that made it, and silently moving it is how work gets
// lost. The caller commits first, then lands.
func DecideLand(s State) (LandAction, error) {
	if s.Dirty {
		return LandAction{}, fmt.Errorf(
			"%s has uncommitted changes; commit them in %s first (land never stashes your work)",
			s.Branch, s.Dir)
	}
	if (s.Ahead == 0 && s.Behind == 0) || s.LandedBy != "" {
		return LandAction{NoOp: true}, nil
	}
	return LandAction{Rebase: s.Behind > 0, FF: s.Ahead > 0}, nil
}

// DecideRemove refuses to discard commits that never reached trunk.
func DecideRemove(s State, force bool) error {
	if force {
		return nil
	}
	if s.Dirty {
		return fmt.Errorf("%s has uncommitted changes; commit or discard them, or pass --force", s.Dir)
	}
	if s.Ahead > 0 {
		return fmt.Errorf(
			"%s has %d commit(s) not on %s; run `commandem workbench land %s` first, or pass --force to discard them",
			s.Branch, s.Ahead, s.Trunk, s.Agent)
	}
	return nil
}

// DecidePrune decides whether a workbench meets every safety bar for
// UNATTENDED removal by `workbench prune`: clean (not dirty), fully landed
// (no commits ahead of trunk -- Behind alone is fine, same discriminator
// DecideRemove already uses: a workbench merely behind trunk is still safe
// to discard, Land already treats "behind" as "needs a rebase", not "has
// work"), not the cwd of a running process, and idle for at least minIdle.
// Pure, like DecideLand/DecideRemove, so the policy is testable without
// git, lsof, or a filesystem. Returns the reason a workbench was SKIPPED
// (empty when eligible) so a report can always say why, never just "no".
func DecidePrune(s State, busy bool, idleFor, minIdle time.Duration) (eligible bool, reason string) {
	if s.Dirty {
		return false, "uncommitted changes"
	}
	if s.Ahead > 0 {
		return false, fmt.Sprintf("%d commit(s) not landed", s.Ahead)
	}
	if busy {
		return false, "cwd of a running process"
	}
	if idleFor < minIdle {
		return false, fmt.Sprintf("active within the last %s", minIdle)
	}
	return true, ""
}

// Summary is the one-line status shown by the bare verb.
func (s State) Summary() string {
	if s.Missing {
		return "missing (working dir gone; run `git worktree prune` in the repo, or `commandem workbench rm " + s.Agent + " --force`)"
	}
	bits := []string{}
	if s.Ahead > 0 {
		bits = append(bits, fmt.Sprintf("%d to land", s.Ahead))
	}
	if s.Behind > 0 {
		bits = append(bits, fmt.Sprintf("%d behind", s.Behind))
	}
	if s.Dirty {
		bits = append(bits, "uncommitted")
	}
	if s.LandedBy != "" {
		bits = append(bits, "landed by content as "+s.LandedBy)
	}
	if b := s.Batches(); len(b) > 0 {
		bits = append(bits, "in batch "+strings.Join(b, ", "))
	}
	if len(bits) == 0 {
		return "in sync with " + s.Trunk
	}
	return strings.Join(bits, ", ")
}
