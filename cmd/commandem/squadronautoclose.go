package main

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/CommandemAI/commandem/internal/admiral"
	"github.com/CommandemAI/commandem/internal/log"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/squadron"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/wblease"
	"github.com/CommandemAI/commandem/internal/workbench"
)

// squadronCloseBudget is a ceiling on one pass of read-only git checks, not a
// typical cost. 2 s was exhausted under load (git killed mid-call or never
// started; see the e2e flake record in m-625f8d30), so it is 10 s, and a view
// starts the clock at its first check rather than before unrelated work.
const squadronCloseBudget = 10 * time.Second

// squadronCloseMemberAllowance is added to the budget per member checked in
// the pass. The checks are sequential git calls per member, so a fixed ceiling
// starves the later members of a large board on a loaded host (a 47-member
// board has 10x the calls of a 4-member one). Both are variables only so a
// test can shrink them.
var (
	squadronCloseBase            = squadronCloseBudget
	squadronCloseMemberAllowance = 500 * time.Millisecond
	squadronCloseBudgetMax       = time.Minute
)

// squadronBudgetFor is the time budget of a pass that checks this many members.
func squadronBudgetFor(members int) time.Duration {
	d := squadronCloseBase + time.Duration(max(members, 0))*squadronCloseMemberAllowance
	return min(d, max(squadronCloseBudgetMax, squadronCloseBase))
}

type squadronCloseDeferral struct {
	At                         time.Time `json:"at"`
	WholeTick                  bool      `json:"whole_tick"`
	LoadPerCore                float64   `json:"load_per_core"`
	ReconciliationLimitPerCore float64   `json:"reconciliation_limit_per_core"`
	TickLimitPerCore           float64   `json:"tick_limit_per_core,omitempty"`
}

// An older load skip remains in Lookout state after a later normal tick.
// Only the latest tick can explain why an eligible board is still open.
func squadronCloseDeferred(v squadron.View) *squadronCloseDeferral {
	if !v.Open || !v.AutoCloseReady {
		return nil
	}
	dir := support.InspectionPath(admiral.StateDirName)
	if dir == "" {
		return nil
	}
	st, _, err := admiral.LoadState(dir, false)
	if err != nil || (st.State != admiral.StateWatching && st.State != admiral.StateNoQuota) ||
		st.LastTick == nil || st.LastTick.IsZero() || st.LastSkip == nil || !st.LastSkip.At.Equal(*st.LastTick) {
		return nil
	}
	skip := st.LastSkip
	if skip.LoadPerCore <= admiral.LoadHeavyLine || skip.Whole != (skip.LoadPerCore > admiral.LoadSkipLine) {
		return nil
	}
	result := &squadronCloseDeferral{
		At: skip.At, WholeTick: skip.Whole, LoadPerCore: skip.LoadPerCore,
		ReconciliationLimitPerCore: admiral.LoadHeavyLine,
	}
	if skip.Whole {
		result.TickLimitPerCore = admiral.LoadSkipLine
	}
	return result
}

func squadronCloseProbe(ctx context.Context, s *squadron.Squadron, now time.Time) squadron.AutoCloseProbe {
	configs, _ := registry.Load()
	for _, cfg := range configs {
		if cfg.Name == s.Project {
			return squadron.NewAutoCloseProbe(ctx, cfg.WorkingDir, squadronWorkspaceLeaseState(s.Project, now), squadronCloseCheckoutMatches(s))
		}
	}
	return squadron.NewAutoCloseProbe(ctx, "", nil, nil)
}

// A pooled directory can be reused. A later or differently bound lease must
// not supply the head for an earlier member.
func squadronCloseCheckoutMatches(s *squadron.Squadron) func(squadron.Member, string) bool {
	leases := wblease.Default()
	return func(m squadron.Member, branch string) bool {
		slot, ok := strings.CutPrefix(branch, workbench.BranchPrefix)
		if !ok {
			return true
		}
		lease, err := leases.Read(workbench.Slugify(s.Project), s.Project, slot)
		if err != nil {
			return false
		}
		if lease == nil {
			return true
		}
		if lease.Squadron != "" && lease.Squadron != s.ID && lease.Squadron != s.Handle {
			return false
		}
		if lease.Owner.MemberID != "" && lease.Owner.MemberID != m.ID {
			return false
		}
		taken, err := time.Parse(time.RFC3339Nano, lease.TakenAt)
		return err == nil && !taken.After(m.HeartbeatAt)
	}
}

// squadronBudget is the time budget of one auto-close pass. Its clock starts
// at the first Context call (the first check), not at construction.
type squadronBudget struct {
	members int
	once    sync.Once
	ctx     context.Context
	cancel  context.CancelFunc
}

func newSquadronBudget(members int) *squadronBudget { return &squadronBudget{members: members} }

// Context returns the pass's context, starting its clock on the first call.
func (b *squadronBudget) Context() context.Context {
	b.once.Do(func() { b.ctx, b.cancel = context.WithTimeout(context.Background(), squadronBudgetFor(b.members)) })
	return b.ctx
}

// Done releases the context if it was ever started.
func (b *squadronBudget) Done() {
	if b.cancel != nil {
		b.cancel()
	}
}

// squadronCloseView derives eligibility without changing the stored board.
func squadronCloseView(s *squadron.Squadron, now time.Time, d squadron.Deps) squadron.View {
	budget := newSquadronBudget(len(s.Members))
	defer budget.Done()
	return deriveSquadronCloseView(s, now, d, budget.Context)
}

func deriveSquadronCloseView(s *squadron.Squadron, now time.Time, d squadron.Deps, contextForProbe func() context.Context) squadron.View {
	probe := sync.OnceValue(func() squadron.AutoCloseProbe { return squadronCloseProbe(contextForProbe(), s, now) })
	d.AutoClose = func(m squadron.Member) string { return probe().Reason(m) }
	return squadron.Derive(s, now, d)
}

func squadronCloseReady(s *squadron.Squadron, now time.Time, probe squadron.AutoCloseProbe) bool {
	if !s.MayAutoClose() {
		return false
	}
	return squadron.Derive(s, now, squadron.Deps{AutoClose: probe.Reason}).AutoCloseReady
}

func squadronLeaveWithAutoClose(s *squadron.Squadron, member string, done bool, reason string, now time.Time) error {
	if err := s.Leave(member, done, reason, now); err != nil || s.Closed() {
		return err
	}
	budget := newSquadronBudget(len(s.Members))
	defer budget.Done()
	probe := squadronCloseProbe(budget.Context(), s, now)
	m := s.Member(member)
	if head := probe.DepartureHead(*m); head != "" {
		m.DepartureHead = head
	}
	if squadronCloseReady(s, now, probe) {
		return s.Close(now)
	}
	return nil
}

// squadronAutoCloseSweep is best effort. Each pass checks a rotating batch of
// candidate boards under one deadline; open lanes and read-only views never
// acquire the write lock. The leaf is rechecked on the current locked record.
func squadronAutoCloseSweep() {
	st := squadron.Open()
	boards, _, err := st.ListReadOnly()
	if err != nil {
		log.Warnf("squadron auto-close: list boards: %v", err)
		return
	}
	candidates := make([]*squadron.Squadron, 0)
	for _, s := range boards {
		if s.SchemaVersion <= squadron.CurrentSchemaVersion && s.MayAutoClose() {
			candidates = append(candidates, s)
		}
	}
	defer squadronAbandonSweep(st, boards)
	if len(candidates) == 0 {
		return
	}
	now := time.Now()
	members := 0
	for i := 0; i < min(len(candidates), 8); i++ {
		members += len(candidates[i].Members) // the first 8 may be checked; rotation only reorders them
	}
	budget := newSquadronBudget(members)
	defer budget.Done()
	ctx := budget.Context() // the pass's first check follows immediately
	start := int(now.Unix()/int64(admiral.TickEvery/time.Second)) % len(candidates)
	for i := 0; i < min(len(candidates), 8) && ctx.Err() == nil; i++ {
		s := candidates[(start+i)%len(candidates)]
		if !squadronCloseReady(s, now, squadronCloseProbe(ctx, s, now)) {
			continue
		}
		err := st.Update(s.ID, func(current *squadron.Squadron) error {
			if ctx.Err() != nil || !squadronCloseReady(current, now, squadronCloseProbe(ctx, current, now)) {
				return squadron.ErrSkipWrite
			}
			if ctx.Err() != nil {
				return squadron.ErrSkipWrite
			}
			return current.Close(now)
		})
		if err != nil {
			log.Warnf("squadron auto-close %s: %v", s.ID, err)
		}
	}
}

// squadronAbandonSweep closes boards whose every lane is done, left, or silent
// past its stale bound with no live process in the lane ledger. It needs no Git
// facts, so it uses the brief deps and one process inventory for the pass. A
// board with any live lane, or only a silent coordinator, is left open.
func squadronAbandonSweep(st *squadron.Store, boards []*squadron.Squadron) {
	now := time.Now()
	var deps squadron.Deps
	var depsOnce sync.Once
	for _, s := range boards {
		if s.Closed() || s.SchemaVersion > squadron.CurrentSchemaVersion || len(s.Members) == 0 {
			continue
		}
		depsOnce.Do(func() { deps = squadronDepsFor(true) })
		if !squadron.Derive(s, now, deps).AutoCloseAbandoned {
			continue
		}
		err := st.Update(s.ID, func(current *squadron.Squadron) error {
			v := squadron.Derive(current, now, deps)
			if !v.AutoCloseAbandoned {
				return squadron.ErrSkipWrite
			}
			_, err := current.CloseAbandonedWith(now, v.AutoCloseReason, deps)
			return err
		})
		if err != nil {
			log.Warnf("squadron auto-close %s: %v", s.ID, err)
		}
	}
}
