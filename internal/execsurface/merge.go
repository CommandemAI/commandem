package execsurface

import (
	"context"
	"sort"
	"sync"

	"golang.org/x/sync/errgroup"
)

// fanoutLimit bounds concurrent surface pulls (matches the node fan-out bound).
const fanoutLimit = 8

// MergeRuns pulls Runs() from every surface concurrently and merges them into
// one slice, offline-tolerant: a surface whose Runs errors contributes nothing
// and its Name is returned in unreachable (a non-fatal note). This is the ONE
// fold-in the queue / attention / web / MCP views share -- iterate surfaces, get
// the merged runs, instead of special-casing local + each remote.
//
// Order within a surface is preserved; across surfaces the caller re-sorts
// (queueOnce sorts by EnqueuedAt then RunID), so the concurrent merge order is
// not load-bearing. unreachable is sorted for a deterministic note.
func MergeRuns(ctx context.Context, surfaces []Surface) (runs []Run, unreachable []string) {
	if len(surfaces) == 0 {
		return nil, nil
	}
	var (
		mu   sync.Mutex
		errN []string
	)
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(fanoutLimit)
	for _, s := range surfaces {
		s := s
		g.Go(func() error {
			got, err := s.Runs(gctx)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				errN = append(errN, s.Name())
				return nil // one bad surface never fails the group
			}
			runs = append(runs, got...)
			return nil
		})
	}
	_ = g.Wait()
	sort.Strings(errN)
	return runs, errN
}

// MergeReceipts is the Receipts() analog of MergeRuns: pull every surface's
// finished-run receipts concurrently, offline-tolerant. Feeds the activity feed.
func MergeReceipts(ctx context.Context, surfaces []Surface) (receipts []Receipt, unreachable []string) {
	if len(surfaces) == 0 {
		return nil, nil
	}
	var (
		mu   sync.Mutex
		errN []string
	)
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(fanoutLimit)
	for _, s := range surfaces {
		s := s
		g.Go(func() error {
			got, err := s.Receipts(gctx)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				errN = append(errN, s.Name())
				return nil
			}
			receipts = append(receipts, got...)
			return nil
		})
	}
	_ = g.Wait()
	sort.Strings(errN)
	return receipts, errN
}
