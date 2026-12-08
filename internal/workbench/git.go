package workbench

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/CommandemAI/commandem/internal/gitro"
	"github.com/CommandemAI/commandem/internal/planfresh"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/safegit"
)

// git runs a git command in dir and returns trimmed stdout. Errors carry
// stderr, because a bare exit status is useless when a rebase conflicts.
func git(dir string, args ...string) (string, error) {
	return runGit(nil, false, dir, args...)
}

// gitRO is git for read-only observers (Observe: `workbench ls`, prune,
// doctor). It opts out of git's opportunistic index refresh so a poll never
// holds index.lock against the agent committing in that worktree.
func gitRO(dir string, args ...string) (string, error) {
	return runGit(nil, true, dir, args...)
}

func runGit(ctx context.Context, readOnly bool, dir string, args ...string) (string, error) {
	cmd := safegit.Command(ctx, dir, args...)
	if readOnly {
		gitro.Apply(cmd)
	}
	var errb strings.Builder
	cmd.Stderr = &errb
	out, err := cmd.Output()
	if err != nil {
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("git %s: %s", strings.Join(args, " "), msg)
	}
	return strings.TrimSpace(string(out)), nil
}

// TrunkBranch is the branch Land targets: whatever the PRIMARY worktree has
// checked out. Derived rather than hardcoded to "main" so a repo on "master"
// works, and so we can never fast-forward a branch the operator isn't on.
func TrunkBranch(repo string) (string, error) {
	return TrunkBranchContext(nil, repo)
}

// TrunkBranchContext is TrunkBranch with a cancellable observation.
func TrunkBranchContext(ctx context.Context, repo string) (string, error) {
	return runGit(ctx, true, repo, "rev-parse", "--abbrev-ref", "HEAD")
}

// PrimaryDir is the main working tree of the repo (the first `git worktree
// list` entry), which is where the fast-forward must run: git refuses to
// update a branch that is checked out in another worktree.
func PrimaryDir(repo string) (string, error) {
	return PrimaryDirContext(nil, repo)
}

// PrimaryDirContext is PrimaryDir with a cancellable observation.
func PrimaryDirContext(ctx context.Context, repo string) (string, error) {
	out, err := runGit(ctx, true, repo, "worktree", "list", "--porcelain")
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "worktree ") {
			return strings.TrimPrefix(line, "worktree "), nil
		}
	}
	return "", fmt.Errorf("no worktree found for %s", repo)
}

// Ahead counts commits on branch not on trunk. It is the one fact the
// snapshot's per-tick workbench sweep consumes (UnlandedWorkbenches), so it
// runs rev-list only: no `git status`, no working-tree scan, no index touch.
func Ahead(dir, branch, trunk string) (int, error) {
	counts, err := git(dir, "rev-list", "--left-right", "--count", trunk+"..."+branch)
	if err != nil {
		return 0, err
	}
	fields := strings.Fields(counts)
	if len(fields) != 2 {
		return 0, nil
	}
	n, _ := strconv.Atoi(fields[1])
	if n > 0 {
		if l, err := planfresh.BranchLanding(context.Background(), dir, trunk, branch); err == nil && l.ByContent {
			return 0, nil
		}
	}
	return n, nil
}

// Observe fills the git-derived half of a State.
func Observe(dir, branch, trunk string) (State, error) {
	s := State{Dir: dir, Branch: branch, Trunk: trunk}
	status, err := gitRO(dir, "status", "--porcelain")
	if err != nil {
		return s, err
	}
	s.Dirty = strings.TrimSpace(status) != ""

	// Left..Right: commits on trunk not on branch, and vice versa.
	counts, err := git(dir, "rev-list", "--left-right", "--count", trunk+"..."+branch)
	if err != nil {
		return s, err
	}
	fields := strings.Fields(counts)
	if len(fields) == 2 {
		s.Behind, _ = strconv.Atoi(fields[0])
		s.Ahead, _ = strconv.Atoi(fields[1])
	}
	if s.Ahead > 0 {
		if l, err := planfresh.BranchLanding(context.Background(), dir, trunk, branch); err == nil && l.ByContent {
			s.Ahead, s.LandedBy = 0, l.MatchingCommit
		}
	}
	if s.Ahead > 0 {
		s.InBatch = strings.Join(batchesHolding(dir, branch, trunk), ",")
	}
	return s, nil
}

// Create adds a worktree on a fresh branch cut from trunk.
func Create(repo, dir, branch string) error {
	if _, err := git(repo, "worktree", "add", dir, "-b", branch); err != nil {
		return err
	}
	return nil
}

// Land executes the plan DecideLand produced. It never forces and never
// stashes; a conflicting rebase is aborted so the workbench is left exactly
// as it was found.
//
// mergeOutput is the ff-merge subprocess's own stdout, which in the PRIMARY
// checkout is also where git's post-merge hook writes (scripts/git-hooks/
// post-merge execs post-commit over the landed range, so a Go change prints
// "Go change -> make install..." and a FAILED install there). That used to
// be silently discarded -- a land could fail to install the work it just
// landed and the only sign was an osascript notification nobody was
// watching for. Returning it lets the caller relay it, so "make install
// FAILED" is visible in `commandem workbench land`'s own output, not just a
// notification.
func Land(s State, primary string, act LandAction) (landed int, mergeOutput string, err error) {
	return land(s, primary, act, nil)
}

func land(s State, primary string, act LandAction, capture func(LandingRefs, error)) (landed int, mergeOutput string, err error) {
	if act.NoOp {
		return 0, "", nil
	}
	if s.Ahead > 0 {
		trunkMarker, err := gitRO(s.Dir, "ls-tree", s.Trunk, "--", registry.SplitRoadmapMarker)
		if err != nil {
			return 0, "", err
		}
		if trunkMarker != "" {
			branchMarker, err := gitRO(s.Dir, "ls-tree", s.Branch, "--", registry.SplitRoadmapMarker)
			if err != nil {
				return 0, "", err
			}
			if branchMarker == "" {
				return 0, "", fmt.Errorf("workbench has the inline roadmap; run commandem roadmap port %s --onto %s before landing", s.Project, s.Trunk)
			}
		}
	}
	if act.Rebase {
		if err := rebaseWithSplitRoadmap(s); err != nil {
			// Leave no half-finished rebase behind for the next caller.
			_, _ = git(s.Dir, "rebase", "--abort")
			return 0, "", fmt.Errorf("rebase onto %s conflicted, aborted and left %s untouched: %w", s.Trunk, s.Branch, err)
		}
	}
	if !act.FF {
		return 0, "", nil
	}
	// The fast-forward must happen where trunk is checked out.
	target := s.Branch
	if capture != nil {
		refs, err := ObserveLandingRefs(s)
		capture(refs, err)
		if err == nil {
			target = refs.Head
		}
	}
	out, err := mergeFF(primary, target)
	if err != nil {
		return 0, out, fmt.Errorf("could not fast-forward %s in %s (is it dirty in files this touches?): %w",
			s.Trunk, primary, err)
	}
	return s.Ahead, out, nil
}

func rebaseWithSplitRoadmap(s State) error {
	_, err := git(s.Dir, "rebase", s.Trunk)
	for err != nil {
		count, resolveErr := registry.ResolveSplitRoadmapConflicts(s.Dir)
		if resolveErr != nil {
			return resolveErr
		}
		if count == 0 {
			return err
		}
		unmerged, readErr := gitRO(s.Dir, "diff", "--name-only", "--diff-filter=U")
		if readErr != nil || unmerged != "" {
			return err
		}
		cmd := safegit.Command(nil, s.Dir, "rebase", "--continue")
		cmd.Env = append(cmd.Environ(), "GIT_EDITOR=true")
		var output []byte
		output, err = cmd.CombinedOutput()
		if err != nil {
			err = fmt.Errorf("git rebase --continue: %w: %s", err, strings.TrimSpace(string(output)))
		}
	}
	return nil
}

// mergeFF runs the ff-only merge with stdout AND stderr merged, unlike the
// shared git() helper above. This is deliberate and specific to Land's
// relay: git redirects a HOOK's own output (post-merge's informational
// echoes, including the post-commit installer it triggers in the primary
// checkout) to the INVOKING process's stderr, not stdout -- confirmed
// empirically (a trivial post-commit hook's `echo` landed in a `git commit
// 2>file` capture, not `git commit >file`). The merge's own porcelain text
// ("Updating.../Fast-forward") IS on stdout, so a stdout-only capture (what
// git() does, and what Land used before this fix) silently dropped every
// hook line -- including a FAILED `make install` -- while looking like it
// worked because the merge's own text still came through. Every OTHER git()
// call site in this file wants hook-noise-free stdout (e.g. rev-parse), so
// this stays local to the one call that wants the human-facing combined view.
func mergeFF(dir, branch string) (string, error) {
	cmd := safegit.CommandWithHooks(nil, dir, "merge", "--ff-only", branch)
	out, err := cmd.CombinedOutput()
	trimmed := strings.TrimSpace(string(out))
	if err != nil {
		msg := trimmed
		if msg == "" {
			msg = err.Error()
		}
		return trimmed, fmt.Errorf("git merge --ff-only %s: %s", branch, msg)
	}
	return trimmed, nil
}

// Push publishes trunk from the primary worktree after a land. Separate from
// Land so a failed push never makes a successful land look failed -- the
// commits are already on local trunk either way.
func Push(primary, trunk string) error {
	_, err := git(primary, "push", "origin", trunk)
	return err
}

// Remove deletes the worktree and its branch. Caller must have cleared
// DecideRemove first.
func Remove(repo, dir, branch string, force bool) error {
	if err := removeWorktree(repo, dir, force); err != nil {
		return err
	}
	if err := ConfirmRemoved(dir); err != nil {
		return err
	}
	if branch == "" {
		// A detached slot has no branch to delete.
		return nil
	}
	del := "-d"
	if force {
		del = "-D"
	}
	if _, err := git(repo, "branch", del, branch); err != nil {
		return err
	}
	return nil
}

// Dirs returns the working directory of every agent workbench for repo,
// without List's per-entry git status/rev-list cost (2 extra `git` calls
// per workbench) -- a caller that only needs "which directories are P's
// workbenches" (e.g. a chat-session ownership check run once per chat open)
// shouldn't pay for ahead/behind/dirty it never reads. repo may itself BE a
// workbench dir; `git worktree list` still reports every worktree of that
// repo regardless of which one it's invoked from.
func Dirs(repo string) ([]string, error) {
	out, err := git(repo, "worktree", "list", "--porcelain")
	if err != nil {
		return nil, err
	}
	var found []string
	var dir string
	for _, line := range strings.Split(out, "\n") {
		switch {
		case strings.HasPrefix(line, "worktree "):
			dir = strings.TrimPrefix(line, "worktree ")
		case strings.HasPrefix(line, "branch "):
			ref := strings.TrimPrefix(line, "branch ")
			br := strings.TrimPrefix(ref, "refs/heads/")
			if strings.HasPrefix(br, BranchPrefix) {
				found = append(found, dir)
			}
		}
	}
	return found, nil
}

// List returns every agent workbench git knows about, newest listing order.
//
// An entry whose working directory has been removed out from under git (git
// itself still carries the administrative record -- the metadata needed to
// name it, branch and dir, survives; `git worktree list --porcelain` marks
// it "prunable") is reported as Missing=true rather than failing the ENTIRE
// listing. Before this, one broken workbench -- observed intermittently on
// this project during concurrent `workbench rm`s -- made `commandem
// workbench ls` fail outright for every OTHER, healthy workbench too.
//
// Observe is tried first (so a transient/unrelated git failure on a PRESENT
// directory still propagates as a hard error, unchanged from before); only
// when it fails AND the directory itself is confirmed gone do we demote the
// entry to Missing, rather than pre-checking os.Stat and racing a concurrent
// removal between the check and the git calls.
func List(repo string) ([]State, error) {
	return ListFor(repo, "")
}

// ListFor is List with slot identity by FOLDER. A worktree whose directory is
// DirFor(repo, base, "<prov>-<n>") is that slot whatever branch it sits on
// (trigger 2026-11-30: builders ran `git switch -c agent/claude-1-foo` inside
// slot claude-1, so a branch-named listing called it "claude-1-foo" and take
// then tried to create a second claude-1). Agent carries the slot name and
// Slot is set; Branch stays the real branch. Worktrees outside the pool
// folders keep branch identity, and only agent/ branches count there. An empty
// base disables folder identity (List).
func ListFor(repo, base string) ([]State, error) {
	out, err := git(repo, "worktree", "list", "--porcelain")
	if err != nil {
		return nil, err
	}
	trunk, err := TrunkBranch(repo)
	if err != nil {
		return nil, err
	}
	var found []State
	var dir string
	for _, line := range strings.Split(out, "\n") {
		switch {
		case strings.HasPrefix(line, "worktree "):
			dir = strings.TrimPrefix(line, "worktree ")
		case strings.HasPrefix(line, "branch "):
			ref := strings.TrimPrefix(line, "branch ")
			br := strings.TrimPrefix(ref, "refs/heads/")
			slot := SlotForDir(repo, base, dir)
			agent := slot
			if slot == "" {
				if !strings.HasPrefix(br, BranchPrefix) {
					continue
				}
				agent = strings.TrimPrefix(br, BranchPrefix)
			}
			st, err := Observe(dir, br, trunk)
			if err != nil {
				if _, statErr := os.Stat(dir); statErr != nil {
					found = append(found, State{
						Agent:   agent,
						Slot:    slot,
						Branch:  br,
						Dir:     dir,
						Trunk:   trunk,
						Missing: true,
					})
					continue
				}
				return nil, err
			}
			st.Agent, st.Slot = agent, slot
			found = append(found, st)
		}
	}
	return found, nil
}

// PrunableAdmin lists git's worktree administrative records for repo whose
// working directory is gone (what `git worktree prune` would delete). It
// writes nothing (read from `worktree list --porcelain`). Each element is git's own one-line reason.
func PrunableAdmin(repo string) ([]string, error) {
	out, err := gitRO(repo, "worktree", "list", "--porcelain")
	if err != nil {
		return nil, err
	}
	var found []string
	var dir string
	for _, line := range strings.Split(out, "\n") {
		switch {
		case strings.HasPrefix(line, "worktree "):
			dir = strings.TrimPrefix(line, "worktree ")
		case strings.HasPrefix(line, "prunable"):
			found = append(found, dir+": "+strings.TrimSpace(strings.TrimPrefix(line, "prunable")))
		}
	}
	return found, nil
}

// PruneAdmin deletes the prunable worktree administrative records (never a
// branch, never a live worktree).
func PruneAdmin(repo string) error {
	_, err := git(repo, "worktree", "prune")
	return err
}

// RemoveMissing finishes removal of a workbench whose directory is already
// gone: prune git's record, then delete the branch only when it is fully
// merged (-d). It reports whether the branch was kept (unmerged commits stay
// recoverable) rather than failing the cleanup.
func RemoveMissing(repo, branch string) (branchKept bool, err error) {
	if err := PruneAdmin(repo); err != nil {
		return false, err
	}
	if _, err := git(repo, "branch", "-d", branch); err != nil {
		// Absent branch or unmerged: either way keep it, say so.
		if _, verr := gitRO(repo, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch); verr != nil {
			return false, nil
		}
		return true, nil
	}
	return false, nil
}

// FastForward brings the worktree's branch up to trunk with --ff-only. It
// never resets, rebases or discards: a branch with its own commits is refused.
func FastForward(dir, trunk string) error {
	_, err := git(dir, "merge", "--ff-only", trunk)
	return err
}

// ConfirmRemoved treats Git exit zero as necessary but not sufficient: a late
// filesystem writer can leave a directory after Git drops its admin record.
// Never recursively delete that unknown content. Retain the registry and branch
// for recovery instead. Lstat also refuses a replacement symlink.
func ConfirmRemoved(dir string) error {
	if _, err := os.Lstat(dir); os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return fmt.Errorf("cannot confirm workbench removal at %s; registry retained: %w", dir, err)
	}
	return fmt.Errorf("workbench directory remains at %s after Git removal; registry retained; inspect the leftover before retrying", dir)
}

var slotNameRE = regexp.MustCompile(`^[a-z][a-z0-9]*(-[0-9]+)+$`)

// SlotForDir names the pool slot ("<prov>-<n>") a worktree directory is, by
// its folder under DirFor's layout, or "" when it is not at a pool folder.
func SlotForDir(repo, base, dir string) string {
	if base == "" {
		return ""
	}
	want := filepath.Dir(DirFor(repo, base, "x"))
	name := filepath.Base(dir)
	prefix := Slugify(base) + "-"
	if !strings.HasPrefix(name, prefix) {
		return ""
	}
	slot := strings.TrimPrefix(name, prefix)
	if !slotNameRE.MatchString(slot) || !samePath(filepath.Dir(dir), want) {
		return ""
	}
	return slot
}

func samePath(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	if a == b {
		return true
	}
	ra, ea := filepath.EvalSymlinks(a)
	rb, eb := filepath.EvalSymlinks(b)
	return ea == nil && eb == nil && ra == rb
}

// batchesHolding lists the batch/* branches not yet merged to trunk that hold
// branch's work: first by ancestry (the branch head is in the batch), then by
// patch content (the batch carries the same change under new commits). Pure
// read of git refs; nothing is stored. A git failure reads as "no batch".
func batchesHolding(dir, branch, trunk string) []string {
	out, err := git(dir, "for-each-ref", "--no-merged", trunk, "--format=%(refname)", "refs/heads/batch/")
	if err != nil {
		return nil
	}
	held, _ := git(dir, "for-each-ref", "--contains", branch, "--format=%(refname)", "refs/heads/batch/")
	contains := map[string]bool{}
	for _, r := range strings.Fields(held) {
		contains[r] = true
	}
	var names []string
	for _, ref := range strings.Fields(out) {
		if contains[ref] {
			names = append(names, strings.TrimPrefix(ref, "refs/heads/batch/"))
			continue
		}
		if l, err := planfresh.BranchLanding(context.Background(), dir, ref, branch); err == nil && l.ByContent {
			names = append(names, strings.TrimPrefix(ref, "refs/heads/batch/"))
		}
	}
	sort.Strings(names)
	return names
}
