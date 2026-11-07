package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
	"golang.org/x/sync/errgroup"

	"github.com/CommandemAI/commandem/internal/gitro"
	"github.com/CommandemAI/commandem/internal/secrets"
	"github.com/CommandemAI/commandem/internal/sources"
)

// cmdRepos is the cross-project git-state rollup: which repos are dirty, ahead
// of / behind origin, and how many local branches each carries (the last
// surfaces the branches an orchestrate broadcast left behind). It fans out git
// status across every registered project (or --all/--group/--tag) in parallel
// and aggregates -- the situational-awareness counterpart to `exec --all "git
// status"`, but structured. Read-only.
func cmdRepos(cmd *cobra.Command, _ []string) int {
	all, _ := cmd.Flags().GetBool("all")
	group, _ := cmd.Flags().GetString("group")
	tag, _ := cmd.Flags().GetString("tag")
	jsonOut, _ := cmd.Flags().GetBool("json")
	dirtyOnly, _ := cmd.Flags().GetBool("dirty")

	// Default to all registered projects; the selectors narrow it.
	selAll := all || (group == "" && tag == "")
	projects, err := selectExecProjects(selAll, tag, group, "")
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if len(projects) == 0 {
		fmt.Fprintln(os.Stderr, "commandem: no matching projects.")
		return 1
	}

	states := make([]repoState, len(projects))
	g, gctx := errgroup.WithContext(context.Background())
	g.SetLimit(sources.FanoutLimit)
	for i, p := range projects {
		i, p := i, p
		g.Go(func() error {
			states[i] = repoGitState(gctx, p.Name, p.WorkingDir)
			return nil
		})
	}
	_ = g.Wait()

	sort.Slice(states, func(i, j int) bool { return states[i].Project < states[j].Project })
	if dirtyOnly {
		var f []repoState
		for _, s := range states {
			if s.IsGit && (s.Error != "" || s.Dirty > 0 || s.Ahead > 0) {
				f = append(f, s)
			}
		}
		states = f
	}

	sum := reposSummary(states)
	if jsonOut {
		if code := emitJSON(map[string]any{"repos": states, "summary": sum}); code != 0 {
			return code
		}
	} else {
		printRepos(states, sum)
	}
	if sum.Unavailable > 0 {
		return 1
	}
	return 0
}

// repoState is one project's git-state snapshot.
type repoState struct {
	Project    string `json:"project"`
	WorkingDir string `json:"working_dir"`
	IsGit      bool   `json:"is_git"`
	Branch     string `json:"branch,omitempty"`
	Dirty      int    `json:"dirty"`    // changed/untracked entries
	Ahead      int    `json:"ahead"`    // commits ahead of upstream
	Behind     int    `json:"behind"`   // commits behind upstream
	Branches   int    `json:"branches"` // local branch count
	Error      string `json:"error,omitempty"`
}

// repoGitState gathers a repo's state in one `git status --porcelain=v2
// --branch` (branch + ahead/behind + dirty count) plus a cheap branch count.
func repoGitState(ctx context.Context, name, dir string) repoState {
	s := repoState{Project: name, WorkingDir: dir}
	if !isGitRepo(dir) {
		return s
	}
	s.IsGit = true
	out, err := reposGit(ctx, dir, "status", "--porcelain=v2", "--branch")
	if err != nil {
		s.Error = fmt.Sprintf("git status unavailable: %v", err)
		if detail := strings.TrimSpace(out); detail != "" {
			s.Error += ": " + secrets.Apply(detail)
		}
		return s
	}
	s.Branch, s.Ahead, s.Behind, s.Dirty = parseGitStatusV2(out)
	if bout, berr := reposGit(ctx, dir, "for-each-ref", "--format=%(refname:short)", "refs/heads"); berr == nil {
		if t := strings.TrimSpace(bout); t != "" {
			s.Branches = len(strings.Split(t, "\n"))
		}
	}
	return s
}

// parseGitStatusV2 pulls the branch, ahead/behind, and dirty-entry count out of
// `git status --porcelain=v2 --branch` output. Pure, so it's unit-tested without
// a real repo.
func parseGitStatusV2(out string) (branch string, ahead, behind, dirty int) {
	for _, line := range strings.Split(out, "\n") {
		switch {
		case strings.HasPrefix(line, "# branch.head "):
			branch = strings.TrimSpace(strings.TrimPrefix(line, "# branch.head "))
		case strings.HasPrefix(line, "# branch.ab "):
			for _, f := range strings.Fields(strings.TrimPrefix(line, "# branch.ab ")) {
				n, _ := strconv.Atoi(strings.TrimLeft(f, "+-"))
				if strings.HasPrefix(f, "+") {
					ahead = n
				} else if strings.HasPrefix(f, "-") {
					behind = n
				}
			}
		case line == "" || strings.HasPrefix(line, "#"):
			// other porcelain header
		default:
			dirty++ // a changed / renamed / untracked entry
		}
	}
	return branch, ahead, behind, dirty
}

func reposGit(ctx context.Context, dir string, args ...string) (string, error) {
	c := gitro.Apply(exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...))
	out, err := c.CombinedOutput()
	return string(out), err
}

type reposSum struct {
	Total         int `json:"total"`
	Git           int `json:"git"`
	Dirty         int `json:"dirty"`
	Ahead         int `json:"ahead"`
	Behind        int `json:"behind"`
	ExtraBranches int `json:"extra_branches"`
	Unavailable   int `json:"unavailable"`
}

func reposSummary(states []repoState) reposSum {
	var s reposSum
	s.Total = len(states)
	for _, r := range states {
		if !r.IsGit {
			continue
		}
		s.Git++
		if r.Error != "" {
			s.Unavailable++
			continue
		}
		if r.Dirty > 0 {
			s.Dirty++
		}
		if r.Ahead > 0 {
			s.Ahead++
		}
		if r.Behind > 0 {
			s.Behind++
		}
		if r.Branches > 1 {
			s.ExtraBranches++
		}
	}
	return s
}

func printRepos(states []repoState, sum reposSum) {
	for _, r := range states {
		if !r.IsGit {
			fmt.Printf("  %-24s (not a git repo)\n", r.Project)
			continue
		}
		if r.Error != "" {
			fmt.Printf("  %-24s unavailable: %s\n", r.Project, r.Error)
			continue
		}
		var tags []string
		if r.Dirty > 0 {
			tags = append(tags, fmt.Sprintf("%d dirty", r.Dirty))
		}
		if r.Ahead > 0 {
			tags = append(tags, fmt.Sprintf("+%d", r.Ahead))
		}
		if r.Behind > 0 {
			tags = append(tags, fmt.Sprintf("-%d", r.Behind))
		}
		if r.Branches > 1 {
			tags = append(tags, fmt.Sprintf("%d branches", r.Branches))
		}
		state := "clean"
		if len(tags) > 0 {
			state = strings.Join(tags, ", ")
		}
		fmt.Printf("  %-24s %-14s %s\n", r.Project, r.Branch, state)
	}
	fmt.Printf("\n%d repos (%d git): %d dirty, %d ahead, %d behind, %d with extra branches.\n",
		sum.Total, sum.Git, sum.Dirty, sum.Ahead, sum.Behind, sum.ExtraBranches)
	if sum.Unavailable > 0 {
		fmt.Printf("%d repo(s) unavailable; counts above cover readable status only.\n", sum.Unavailable)
	}
}
