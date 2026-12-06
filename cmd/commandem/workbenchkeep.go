package main

import (
	"context"
	"fmt"
	"time"

	"github.com/CommandemAI/commandem/internal/laneid"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/wblease"
	"github.com/CommandemAI/commandem/internal/workbench"
)

func workbenchCleanupLease(leases workbench.LeaseViews, project string, st *workbench.State) (*wblease.Lease, error) {
	return workbenchCleanupLeaseAs(leases, project, st, nil)
}

// workbenchCleanupLeaseAs is workbenchCleanupLease for an explicit `rm`: when
// caller is the lease's own holder, its live session is the caller itself and
// not another lane's, so removal may proceed. Any other live owner still
// blocks (prune passes nil and never frees a live owner, even its own).
func workbenchCleanupLeaseAs(leases workbench.LeaseViews, project string, st *workbench.State, caller *laneid.Identity) (*wblease.Lease, error) {
	lease, view, err := leases.Read(project, st.Agent, &wblease.GitFacts{
		Ahead: st.Ahead, Behind: st.Behind, Dirty: st.Dirty, Missing: st.Missing,
	})
	if err != nil {
		return nil, fmt.Errorf("cannot verify workbench lease: %w", err)
	}
	if view.SessionLive {
		if caller != nil && lease != nil && caller.Resolved() && laneid.SameHolder(leaseHolder(lease.Owner), *caller) {
			return lease, nil
		}
		return nil, fmt.Errorf("recorded owner has a live chat session; if that lane is finished, release the slot with `commandem workbench take --release %s %s`", st.Agent, project)
	}
	return lease, nil
}

func keepWorkGuard(base *registry.ProjectConfig, st *workbench.State, asOwner bool) error {
	cwds, err := workbench.RunningCwdsChecked(context.Background())
	if err != nil {
		return fmt.Errorf("process inventory unavailable, keep-work removal refused: %w", err)
	}
	if workbench.IsBusy(st.Dir, cwds) {
		return fmt.Errorf("%s is the cwd of a running process", st.Dir)
	}
	var caller *laneid.Identity
	if asOwner {
		id := laneid.Caller()
		caller = &id
	}
	_, err = workbenchCleanupLeaseAs(workbenchLeaseViews(time.Now()), base.Name, st, caller)
	return err
}

func keepAndRemoveWorkbench(base *registry.ProjectConfig, agent string, st *workbench.State, asOwner bool) (kept workbench.KeptWork, err error) {
	if st.Missing || st.Trunk == "HEAD" {
		return kept, fmt.Errorf("keep-work needs a present worktree and a named trunk")
	}
	if err := keepWorkGuard(base, st, asOwner); err != nil {
		return kept, err
	}
	fresh, err := lookupSlotRequired(base, agent)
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
	if err = keepWorkGuard(base, st, asOwner); err != nil {
		return kept, err
	}
	// The pool ref is not the branch this slot is on once the slot moved
	// to a task branch. Retire it before removal so take can recreate it.
	if _, err = workbench.RetireSlotBranch(base.WorkingDir, *st, time.Now()); err != nil {
		return kept, err
	}
	if kept.Branch != "" {
		return kept, workbench.RemoveKeptWork(base.WorkingDir, *st, kept)
	}
	fresh, err = lookupSlotRequired(base, agent)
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

// lookupSlotRequired re-resolves a slot by branch, then by pool folder (a
// reused slot sits on a task branch or a detached HEAD).
func lookupSlotRequired(base *registry.ProjectConfig, agent string) (*workbench.State, error) {
	st, err := workbench.LookupSlot(base.WorkingDir, base.Name, agent)
	if err != nil {
		return nil, err
	}
	if st == nil {
		return nil, fmt.Errorf("no workbench for %q; create it with `commandem workbench new %s %s`", agent, agent, base.Name)
	}
	return st, nil
}
