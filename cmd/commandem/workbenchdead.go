package main

// Dead workbench entries: registered workbench projects whose folder was
// removed outside `workbench rm` (trigger 2026-11-12: 66 of 102 registered
// workbenches pointed at deleted folders), plus git worktree administrative
// records that are prunable. Shared by `workbench prune` and `doctor`: both
// report, and only --apply removes. Removal never touches a branch and never
// a live directory.

import (
	"errors"
	"fmt"
	"os"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/workbench"
)

type deadWorkbenchEntry struct {
	Project string `json:"project"`
	Base    string `json:"base,omitempty"`
	Dir     string `json:"dir"`
	Removed bool   `json:"removed,omitempty"`
	Error   string `json:"error,omitempty"`
}

type deadWorkbenchReport struct {
	Entries        []deadWorkbenchEntry `json:"entries"`
	Count          int                  `json:"count"`
	Removed        int                  `json:"removed"`
	AdminPrunable  int                  `json:"admin_prunable"`
	AdminPruned    int                  `json:"admin_pruned"`
	repos          []string
	adminCandidate map[string]int
}

// scanDeadWorkbenches finds dead registry entries and prunable git admin
// records without writing anything. A non-empty onlyBase scopes both to one
// base project name.
func scanDeadWorkbenches(configs []registry.ProjectConfig, onlyBase string) deadWorkbenchReport {
	rep := deadWorkbenchReport{Entries: []deadWorkbenchEntry{}, adminCandidate: map[string]int{}}
	var baseNames []string
	for _, c := range configs {
		if !workbench.IsTagged(c.Tags) {
			baseNames = append(baseNames, c.Name)
		}
	}
	for _, c := range configs {
		if !workbench.IsTagged(c.Tags) || c.WorkingDir == "" {
			continue
		}
		if _, err := os.Stat(c.WorkingDir); err == nil || !os.IsNotExist(err) {
			continue
		}
		base := workbench.BaseOf(c.Name, c.Tags, baseNames)
		if onlyBase != "" && base != onlyBase {
			continue
		}
		rep.Entries = append(rep.Entries, deadWorkbenchEntry{Project: c.Name, Base: base, Dir: c.WorkingDir})
	}
	seen := map[string]bool{}
	for _, c := range configs {
		if workbench.IsTagged(c.Tags) || c.WorkingDir == "" || !hasGitRepo(c.WorkingDir) {
			continue
		}
		if onlyBase != "" && c.Name != onlyBase {
			continue
		}
		if seen[c.WorkingDir] {
			continue
		}
		seen[c.WorkingDir] = true
		if prunable, err := workbench.PrunableAdmin(c.WorkingDir); err == nil && len(prunable) > 0 {
			rep.adminCandidate[c.WorkingDir] = len(prunable)
			rep.AdminPrunable += len(prunable)
			rep.repos = append(rep.repos, c.WorkingDir)
		}
	}
	rep.Count = len(rep.Entries)
	return rep
}

// applyDeadWorkbenches removes the registry entries and prunes the git admin
// records. Returns the number of failures.
func applyDeadWorkbenches(rep *deadWorkbenchReport) int {
	failed := 0
	for i := range rep.Entries {
		e := &rep.Entries[i]
		if _, err := registry.Remove(e.Project); err != nil && !errors.Is(err, registry.ErrNotRegistered) {
			e.Error = err.Error()
			failed++
			continue
		}
		e.Removed = true
		rep.Removed++
	}
	for _, repo := range rep.repos {
		if err := workbench.PruneAdmin(repo); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: git worktree prune in %s: %v\n", repo, err)
			failed++
			continue
		}
		rep.AdminPruned += rep.adminCandidate[repo]
	}
	return failed
}

func printDeadWorkbenches(rep deadWorkbenchReport, apply bool) {
	if rep.Count == 0 && rep.AdminPrunable == 0 {
		return
	}
	fmt.Println()
	fmt.Printf("Dead workbench entries: %d registered with a deleted folder, %d prunable git worktree record(s):\n",
		rep.Count, rep.AdminPrunable)
	for _, e := range rep.Entries {
		status := ""
		switch {
		case e.Removed:
			status = "  removed"
		case e.Error != "":
			status = "  FAILED: " + e.Error
		}
		fmt.Printf("   %-32s %s%s\n", e.Project, e.Dir, status)
	}
	if !apply {
		fmt.Println("   fix:  re-run with --apply (removes the registry entries and runs `git worktree prune`; branches are kept)")
	}
}
