//go:build darwin || linux

package swarmmerge

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Stall-injection instrument (Mission m-ac98476b). stallProbe models a
// transient EPERM on the first observation (the convicted Darwin kernel
// behaviour), then a scheduler stall of `stall` wall time before the retry's
// probe returns the REAL group state. The stall is injected deterministically
// with a sleep, standing in for CPU starvation or a stopped process at load.
func stallProbe(stall time.Duration, calls *atomic.Int32) func(int) string {
	return func(pid int) string {
		if calls.Add(1) == 1 {
			return "unknown"
		}
		time.Sleep(stall)
		return guardGroupState(pid)
	}
}

// A stall longer than the 100ms budget must not turn a truly absent group
// into a refusal: the retry probe ran and observed ESRCH.
func TestGuardGroupAfterWaitStallDoesNotDiscardObservedAbsence(t *testing.T) {
	var calls atomic.Int32
	got := guardGroupAfterWait(context.Background(), 2147483000, "unknown", 100*time.Millisecond, stallProbe(250*time.Millisecond, &calls))
	if got != "absent" {
		t.Fatalf("stalled retry that observed absence was discarded: got=%s probes=%d", got, calls.Load())
	}
}

// A stall must not let a PRESENT group through either (safety direction).
func TestGuardGroupAfterWaitStallNeverAdmitsPresent(t *testing.T) {
	var calls atomic.Int32
	probe := func(int) string {
		if calls.Add(1) == 1 {
			return "unknown"
		}
		time.Sleep(250 * time.Millisecond)
		return "present"
	}
	if got := guardGroupAfterWait(context.Background(), 12345, "unknown", 100*time.Millisecond, probe); got == "absent" {
		t.Fatal("present group admitted as absent")
	}
}

// End to end through the real Git runners: the observer's first command
// (worktree list) stalls; the observer must still reach for-each-ref.
func TestObserveBranchesSurvivesPostWaitStall(t *testing.T) {
	r := newGuardRepo(t)
	r.write("base.txt", "base")
	base := r.commit()
	r.write("later.txt", "later")
	later := r.commit()
	ref := "refs/heads/agent/target"
	request := BranchObservationRequest{Repository: RepositoryBinding{"P", r.dir, r.dir + "/.git", "refs/heads/main", later}, Branches: []BranchRequest{{ref, ""}}}
	real, why := newBranchGit(r.dir)
	if why != "" {
		t.Fatal(why)
	}
	_ = base
	var probes atomic.Int32
	sawForEachRef := false
	stalled := false
	runner := branchRunnerFunc(func(ctx context.Context, limit int64, args ...string) branchReadReply {
		if args[0] == "for-each-ref" {
			sawForEachRef = true
		}
		if !stalled {
			stalled = true
			return real.runWithGroupProbe(ctx, limit, stallProbe(250*time.Millisecond, &probes), args...)
		}
		return real.run(ctx, limit, args...)
	})
	out := observeBranchesUsing(context.Background(), request, runner)
	if !sawForEachRef || out.Reason == "owned_group_not_absent" {
		t.Fatalf("stall aborted the observer before for-each-ref: reason=%s sawForEachRef=%v", out.Reason, sawForEachRef)
	}
}

// End to end through the committed-guard runner (the owned_group_not_absent
// site of TestCommittedGuardEnvironmentAndConfigCannotRedirect).
func TestGuardGitSurvivesPostWaitStall(t *testing.T) {
	r := newGuardRepo(t)
	r.write("v.go", "package f\n")
	head := r.commit()
	g, why := newGuardGit(r.dir, committedGuardLimits)
	if why != "" {
		t.Fatal(why)
	}
	var probes atomic.Int32
	reply := g.runWithGroupProbe(context.Background(), 1<<10, stallProbe(250*time.Millisecond, &probes), "cat-file", "-t", head)
	if reply.reason != "" {
		t.Fatalf("stall converted a reaped group into a refusal: reason=%s probes=%d", reply.reason, probes.Load())
	}
}

// Engine path (Execute): a transient-unknown then stalled group probe on every
// engine command must not surface as scratch_head_changed (the coordinator's
// full-suite signature: Gate not_started, state invalid) or any other refusal.
// Not parallel-safe: swaps the package-level probe.
func TestExecuteSurvivesPostWaitStall(t *testing.T) {
	f := newEngineFixture(t)
	f.addWorker("one", f.request.Repository.TrunkOID, map[string]string{"worker.txt": "worker"}, "")
	gate := f.gate("one", "true")
	f.request.Swarm.Workers[0].Verify = gate
	f.request.Facts[0].Gate = gate
	var mu sync.Mutex
	seen := map[int]int{}
	old := executeGroupProbe
	executeGroupProbe = func(pid int) string {
		mu.Lock()
		seen[pid]++
		n := seen[pid]
		mu.Unlock()
		if n == 1 {
			return "unknown"
		}
		if n == 2 {
			time.Sleep(150 * time.Millisecond)
		}
		return guardGroupState(pid)
	}
	defer func() { executeGroupProbe = old }()
	result, err := Execute(context.Background(), f.request)
	if err != nil || len(result.Outcomes) != 1 || result.Outcomes[0].Reason != "" {
		t.Fatalf("stall refused a clean engine run: err=%v result=%+v", err, result)
	}
}
