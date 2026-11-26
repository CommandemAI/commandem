package main

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/log"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/squadron"
	"github.com/CommandemAI/commandem/internal/wblease"
	"github.com/CommandemAI/commandem/internal/workbench"
)

func squadronLeaseBase(project string) os.FileInfo {
	configs, err := registry.Load()
	if err != nil {
		return nil
	}
	for _, cfg := range configs {
		if cfg.Name == project {
			info, _ := os.Stat(cfg.WorkingDir)
			return info
		}
	}
	return nil
}

// squadronLeaseSlot ties the observed branch to the requested project's
// exact primary checkout. A similarly named branch in another repo cannot
// read or write this project's lease.
func squadronLeaseSlot(base os.FileInfo, g squadron.GitState) string {
	slot, ok := strings.CutPrefix(g.Branch, workbench.BranchPrefix)
	if !ok || slot == "" || base == nil || g.PrimaryDir == "" {
		return ""
	}
	observed, err := os.Stat(g.PrimaryDir)
	if err != nil || !os.SameFile(base, observed) {
		return ""
	}
	return slot
}

func squadronWorkspaceLeaseState(project string, now time.Time) func(squadron.GitState) wblease.State {
	base := squadronLeaseBase(project)
	views := workbenchLeaseViews(now)
	return func(g squadron.GitState) wblease.State {
		slot := squadronLeaseSlot(base, g)
		if slot == "" || !g.LeaseFactsKnown {
			return wblease.Unknown
		}
		_, view, err := views.Read(project, slot, &wblease.GitFacts{Ahead: g.Ahead, Behind: g.Behind, Dirty: g.Dirty})
		if err != nil {
			log.Warnf("squadron: lease for %s unavailable: %v", slot, err)
		}
		return view.State
	}
}

type squadronLeaseEdit struct {
	store    wblease.Store
	original wblease.Lease
	progress wblease.Progress
	now      time.Time
}

func (edit squadronLeaseEdit) save() error {
	return edit.store.UpdateProgress(workbench.Slugify(edit.original.BaseProject), edit.original, edit.progress, edit.now)
}

func planSquadronLeaseBeat(sq *squadron.Squadron, member, dir string, in squadron.BeatInput, mission *string, now time.Time, ready bool) (*squadronLeaseEdit, error) {
	progress := wblease.Progress{Task: in.Task, Mission: mission, Blocked: in.Blocked}
	if progress.Blocked == nil && in.Status.Valid() && in.Status != squadron.StatusBlocked {
		clear := ""
		progress.Blocked = &clear
	}
	if dir == "" || (!ready && progress.Task == nil && progress.Mission == nil && progress.Blocked == nil) {
		return nil, nil
	}
	g, ok := squadron.ObserveGit(dir)
	if !ok {
		return nil, nil
	}
	slot := squadronLeaseSlot(squadronLeaseBase(sq.Project), g)
	if slot == "" {
		return nil, nil
	}
	leases := wblease.Default()
	lease, err := leases.Read(workbench.Slugify(sq.Project), sq.Project, slot)
	if err != nil {
		log.Warnf("squadron: lease for %s unavailable: %v", slot, err)
		return nil, nil
	}
	if lease == nil || (lease.Squadron != "" && lease.Squadron != sq.ID && lease.Squadron != sq.Handle) {
		return nil, nil
	}
	pid, birth, known := workbench.DiscoverOwner()
	caller := observeTakeLeaseOwner(wblease.Owner{
		SessionID:     strings.TrimSpace(os.Getenv("COMMANDEM_SESSION_ID")),
		ParentSession: strings.TrimSpace(os.Getenv("COMMANDEM_SQUADRON_PARENT_SESSION")),
		MemberID:      strings.TrimSpace(os.Getenv("COMMANDEM_SQUADRON_MEMBER")),
	}, pid, birth, known)
	if !ownsSquadronLease(lease.Owner, caller, member) {
		return nil, nil
	}
	next := *lease
	if progress.Apply(&next, now) {
		if err := next.Validate(); err != nil {
			return nil, fmt.Errorf("invalid lease progress for %s: %w", slot, err)
		}
	}
	return &squadronLeaseEdit{store: leases, original: *lease, progress: progress, now: now}, nil
}

func ownsSquadronLease(holder, caller wblease.Owner, member string) bool {
	if holder.MemberID != "" && (holder.MemberID != member || (caller.MemberID != "" && caller.MemberID != member)) {
		return false
	}
	// A shared parent and member identify in-process work across worker
	// processes. A standalone claim must also agree on the process when
	// both callers have one recorded.
	if holder.ParentSession == "" && holder.PID > 0 && caller.PID > 0 &&
		(holder.PID != caller.PID || holder.PIDStart != caller.PIDStart) {
		return false
	}
	switch {
	case holder.ParentSession != "":
		return holder.MemberID != "" && holder.MemberID == caller.MemberID &&
			(holder.ParentSession == caller.SessionID || holder.ParentSession == caller.ParentSession)
	case holder.SessionID != "":
		return holder.SessionID == caller.SessionID
	default:
		return holder.PID > 0 && holder.PIDStart != "" && holder.PID == caller.PID && holder.PIDStart == caller.PIDStart
	}
}
