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
