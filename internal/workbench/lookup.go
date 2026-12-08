package workbench

import (
	"fmt"
	"strings"
)

// Lookup observes only the exact requested agent workbench. Metadata and trunk
// failures still propagate, as do errors observing the selected directory. An
// unrelated broken workbench cannot prevent resolving a healthy target; List
// is the explicit complete inventory, and (like Lookup) no longer fails
// outright over one entry whose working directory is simply gone -- it
// reports that entry as Missing instead (see State.Missing).
func Lookup(repo, agent string) (*State, error) {
	out, err := git(repo, "worktree", "list", "--porcelain")
	if err != nil {
		return nil, err
	}
	trunk, err := TrunkBranch(repo)
	if err != nil {
		return nil, err
	}
	want := Slugify(agent)
	branch := BranchFor(agent)
	ref := "branch refs/heads/" + branch
	var dir string
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "worktree ") {
			dir = strings.TrimPrefix(line, "worktree ")
			continue
		}
		if line != ref {
			continue
		}
		state, err := Observe(dir, branch, trunk)
		if err != nil {
			return nil, err
		}
		state.Agent = want
		return &state, nil
	}
	return nil, nil
}

// LookupRequired resolves one workbench or reports how to create it.
func LookupRequired(repo, agent string) (*State, error) {
	state, err := Lookup(repo, agent)
	if err != nil {
		return nil, err
	}
	if state == nil {
		return nil, fmt.Errorf("no workbench for %q; create it with `commandem workbench new %s`.", agent, agent)
	}
	return state, nil
}

// lookupSlotOrRequired is LookupRequired that also resolves a reused pool slot
// by its folder, so land finds what `workbench ls` lists.
func lookupSlotOrRequired(repo, baseProject, agent string) (*State, error) {
	state, err := LookupSlot(repo, baseProject, agent)
	if err != nil {
		return nil, err
	}
	if state == nil {
		return nil, fmt.Errorf("no workbench for %q; create it with `commandem workbench new %s`.", agent, agent)
	}
	return state, nil
}

// LookupSlot resolves a pool slot ("claude-5") by its folder under DirFor's
// layout when no worktree sits on the slot's own agent/<slot> branch: a
// reused slot works on a task branch (agent/claude-5-error-leak-sweep-2), so
// the branch match in Lookup cannot see it although `workbench ls` lists it.
// The returned State carries the folder's real branch.
func LookupSlot(repo, baseProject, agent string) (*State, error) {
	if state, err := Lookup(repo, agent); err != nil || state != nil {
		return state, err
	}
	want := Slugify(agent)
	if baseProject == "" || !slotNameRE.MatchString(want) {
		return nil, nil
	}
	out, err := git(repo, "worktree", "list", "--porcelain")
	if err != nil {
		return nil, err
	}
	trunk, err := TrunkBranch(repo)
	if err != nil {
		return nil, err
	}
	target := DirFor(repo, baseProject, want)
	var dir string
	for _, line := range strings.Split(out, "\n") {
		switch {
		case strings.HasPrefix(line, "worktree "):
			dir = strings.TrimPrefix(line, "worktree ")
		case line == "detached" && dir != "" && samePath(dir, target):
			// A slot left on a detached HEAD still owns its pool folder.
			// Branch is empty: there is no ref to keep or delete, and
			// Observe measures against HEAD.
			state, err := Observe(dir, "HEAD", trunk)
			if err != nil {
				return nil, err
			}
			state.Agent, state.Branch = want, ""
			return &state, nil
		case strings.HasPrefix(line, "branch refs/heads/") && dir != "" && samePath(dir, target):
			state, err := Observe(dir, strings.TrimPrefix(line, "branch refs/heads/"), trunk)
			if err != nil {
				return nil, err
			}
			state.Agent = want
			return &state, nil
		}
	}
	return nil, nil
}
