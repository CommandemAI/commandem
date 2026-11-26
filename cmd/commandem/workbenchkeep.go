package main

import (
	"context"
	"fmt"
	"time"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/wblease"
	"github.com/CommandemAI/commandem/internal/workbench"
)

func workbenchCleanupLease(leases workbench.LeaseViews, project string, st *workbench.State) (*wblease.Lease, error) {
	lease, view, err := leases.Read(project, st.Agent, &wblease.GitFacts{
		Ahead: st.Ahead, Behind: st.Behind, Dirty: st.Dirty, Missing: st.Missing,
	})
	if err != nil {
		return nil, fmt.Errorf("cannot verify workbench lease: %w", err)
	}
	if view.SessionLive {
		return nil, fmt.Errorf("recorded owner has a live chat session")
	}
	return lease, nil
}

func keepWorkGuard(base *registry.ProjectConfig, st *workbench.State) error {
	cwds, err := workbench.RunningCwdsChecked(context.Background())
	if err != nil {
		return fmt.Errorf("process inventory unavailable, keep-work removal refused: %w", err)
	}
	if workbench.IsBusy(st.Dir, cwds) {
		return fmt.Errorf("%s is the cwd of a running process", st.Dir)
	}
	_, err = workbenchCleanupLease(workbenchLeaseViews(time.Now()), base.Name, st)
	return err
}

func keepAndRemoveWorkbench(base *registry.ProjectConfig, agent string, st *workbench.State) (kept workbench.KeptWork, err error) {
	if st.Missing || st.Trunk == "HEAD" {
		return kept, fmt.Errorf("keep-work needs a present worktree and a named trunk")
	}
	if err := keepWorkGuard(base, st); err != nil {
		return kept, err
	}
	fresh, err := workbench.LookupRequired(base.WorkingDir, agent)
	if err != nil {
		return kept, err
	}
	if fresh.Dir != st.Dir || fresh.Trunk != st.Trunk {
		return kept, fmt.Errorf("workbench or trunk changed before keep-work")
	}
	st = fresh
	needsKeep, err := workbench.NeedsKeepWork(*st)
	if err != nil {
		return kept, err
	}
	if needsKeep {
		kept, err = workbench.KeepWork(base.WorkingDir, *st, time.Now())
		if err != nil {
			return kept, err
		}
	}
	defer func() {
		if err != nil && kept.Branch != "" {
			err = fmt.Errorf("work saved on %s: %w", kept.Branch, err)
		}
	}()
	if _, err = runWorkbenchEnvTeardown(base, agent, st); err != nil {
		return kept, fmt.Errorf("workbench teardown failed: %w", err)
	}
	if err = keepWorkGuard(base, st); err != nil {
		return kept, err
	}
	if kept.Branch != "" {
		return kept, workbench.RemoveKeptWork(base.WorkingDir, *st, kept)
	}
	fresh, err = workbench.LookupRequired(base.WorkingDir, agent)
	if err != nil {
		return kept, err
	}
	if fresh.Dir != st.Dir || fresh.Trunk != st.Trunk {
		return kept, fmt.Errorf("workbench or trunk changed before removal")
	}
	if err := workbench.DecideRemove(*fresh, false); err != nil {
		return kept, err
	}
	return kept, workbench.Remove(base.WorkingDir, fresh.Dir, fresh.Branch, false)
}
