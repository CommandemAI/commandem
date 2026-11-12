package main

// `commandem workbench take <provider> <project>` hands out a free slot from
// a small per-provider pool (<provider>-1..N) instead of one workbench per
// task (trigger 2026-11-12: 102 registered workbenches, 66 with deleted
// folders). A slot is free when it has no uncommitted changes, no commits
// missing from trunk, and no running process with its cwd inside. A free slot
// is brought to trunk (fast-forward only; never a reset) and its path is
// printed. A new one is created only while fewer than N exist.

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/workbench"
)

const (
	defaultWorkbenchPool = 4
	maxWorkbenchPool     = 16
)

func workbenchPoolSize() int {
	if p, err := support.LoadPreferences(); err == nil && p.WorkbenchPoolSize >= 1 {
		if p.WorkbenchPoolSize > maxWorkbenchPool {
			return maxWorkbenchPool
		}
		return p.WorkbenchPoolSize
	}
	return defaultWorkbenchPool
}

type takeResult struct {
	Project  string `json:"project"`
	Provider string `json:"provider"`
	Agent    string `json:"agent"`
	Dir      string `json:"dir"`
	Branch   string `json:"branch"`
	Created  bool   `json:"created"`
	PoolSize int    `json:"pool_size"`
	Advanced int    `json:"advanced_commits,omitempty"`
}

func workbenchTake(base *registry.ProjectConfig, provider string, jsonOut bool) int {
	prov := workbench.Slugify(provider)
	if prov == "" {
		fmt.Fprintln(os.Stderr, "commandem: workbench take needs a provider name, e.g. `claude`.")
		return 2
	}
	repo := base.WorkingDir
	size := workbenchPoolSize()

	cwds, invErr := workbench.RunningCwdsChecked(context.Background())
	if invErr != nil {
		fmt.Fprintf(os.Stderr, "commandem: process inventory unavailable; cannot tell whether a slot is in use: %v\n", invErr)
		return 1
	}
	benches, err := workbench.List(repo)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	byAgent := map[string]workbench.State{}
	for _, b := range benches {
		byAgent[b.Agent] = b
	}

	var why []string
	firstAbsent := 0
	for i := 1; i <= size; i++ {
		agent := fmt.Sprintf("%s-%d", prov, i)
		st, ok := byAgent[agent]
		if ok && st.Missing {
			// Folder deleted out from under git: clear the dead record so the
			// slot can be recreated. An unmerged branch is kept and the slot
			// skipped rather than overwritten.
			kept, rerr := workbench.RemoveMissing(repo, st.Branch)
			if rerr != nil || kept {
				why = append(why, fmt.Sprintf("%s: folder gone, branch %s has unmerged commits", agent, st.Branch))
				continue
			}
			_, _ = registry.Remove(workbench.ProjectFor(base.Name, agent))
			ok = false
		}
		if !ok {
			if firstAbsent == 0 {
				firstAbsent = i
			}
			continue
		}
		switch {
		case st.Dirty:
			why = append(why, agent+": uncommitted changes")
		case st.Ahead > 0:
			why = append(why, fmt.Sprintf("%s: %d commit(s) not landed", agent, st.Ahead))
		case workbench.IsBusy(st.Dir, cwds):
			why = append(why, agent+": a running process is inside it")
		default:
			advanced := 0
			if st.Behind > 0 {
				if err := workbench.FastForward(st.Dir, st.Trunk); err != nil {
					why = append(why, fmt.Sprintf("%s: could not bring to %s: %v", agent, st.Trunk, err))
					continue
				}
				advanced = st.Behind
			}
			return emitTake(takeResult{
				Project: workbench.ProjectFor(base.Name, agent), Provider: prov, Agent: agent,
				Dir: st.Dir, Branch: st.Branch, PoolSize: size, Advanced: advanced,
			}, jsonOut)
		}
	}

	if firstAbsent > 0 {
		agent := fmt.Sprintf("%s-%d", prov, firstAbsent)
		dir, branch, cerr := createWorkbench(base, agent)
		if cerr != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", cerr)
			return 1
		}
		return emitTake(takeResult{
			Project: workbench.ProjectFor(base.Name, agent), Provider: prov, Agent: agent,
			Dir: dir, Branch: branch, Created: true, PoolSize: size,
		}, jsonOut)
	}

	fmt.Fprintf(os.Stderr, "commandem: all %d %s workbench slot(s) for %s are in use:\n", size, prov, base.Name)
	for _, w := range why {
		fmt.Fprintf(os.Stderr, "  %s\n", w)
	}
	fmt.Fprintln(os.Stderr, "Land or finish one (`commandem workbench land <slot>`), then take again. Raise the pool with `commandem prefs --set workbench_pool_size N`.")
	return 1
}

func emitTake(r takeResult, jsonOut bool) int {
	if jsonOut {
		return emitJSON(map[string]any{"take": r})
	}
	verb := "reusing"
	if r.Created {
		verb = "created"
	}
	fmt.Fprintf(os.Stderr, "commandem: %s workbench %s (%s, pool of %d).\n", verb, r.Project, strings.TrimPrefix(r.Branch, workbench.BranchPrefix), r.PoolSize)
	if r.Advanced > 0 {
		fmt.Fprintf(os.Stderr, "commandem: brought %s up to trunk (%d commit(s)).\n", r.Agent, r.Advanced)
	}
	fmt.Println(r.Dir)
	return 0
}
