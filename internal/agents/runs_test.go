package agents

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/runreview"
)

// TestPutRunRefusesTerminalResurrection is the kill/runner race: one
// process marks a run Killed while another holds a stale in-flight copy
// and tries to write Done over it. Because PutRun reloads under the file
// flock before writing, the second write sees Killed and is refused with
// ErrTerminalRun -- kill wins, the run is not resurrected.
func TestPutRunRefusesTerminalResurrection(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agents.json")

	// Process A: a run in flight (Executing), persisted.
	a, _ := LoadStoreAt(path)
	id := NewRunID()
	worker := &AgentRun{RunID: id, Project: "P", Phase: Executing,
		EnqueuedAt: time.Now().UTC()}
	if err := a.PutRun(worker); err != nil {
		t.Fatalf("seed Executing: %v", err)
	}

	// Process B: `commandem kill` marks it Killed (sees Executing, terminal
	// is a legal forward move).
	b, _ := LoadStoreAt(path)
	killed := b.GetRun(id)
	killed.Phase = Killed
	if err := b.PutRun(killed); err != nil {
		t.Fatalf("kill -> Killed should succeed: %v", err)
	}

	// Process A's worker now finishes and tries Done over its stale copy.
	worker.Phase = Done
	err := a.PutRun(worker)
	if !errors.Is(err, ErrTerminalRun) {
		t.Fatalf("Done over Killed: got %v, want ErrTerminalRun", err)
	}

	// On disk the run is still Killed -- the late write changed nothing.
	fresh, _ := LoadStoreAt(path)
	if got := fresh.GetRun(id); got == nil || got.Phase != Killed {
		t.Errorf("phase = %v, want Killed (resurrection refused)", got.Phase)
	}
}

// TestPutRunAllowsIdempotentTerminalAndForward: an idempotent same-phase
// rewrite of a terminal run is fine (e.g. reconcile re-marking Failed),
// and normal forward transitions on a non-terminal run are unaffected.
//
// TestClaimQueuedIsAtomic is the M2 guard: only ONE runner can claim a queued
// run. The first ClaimQueued transitions Queued->Planning; a second runner on
// a stale snapshot is refused with ErrAlreadyClaimed instead of also "winning"
// (the old non-atomic set+PutRun let both through, double-running the task).
// TestExecuteModeResolution locks the audit-M4 fix: the runner's Execute honors
// the stored mode (plan / "" fall back to the safe write default acceptEdits;
// any other valid mode, "default" included, is forwarded verbatim,
// denylist-floored). The human-approved path differs only for "default": see
// TestApprovedExecuteModeResolution.
func TestExecuteModeResolution(t *testing.T) {
	cases := map[string]string{
		"":                  "acceptEdits",
		"plan":              "acceptEdits",
		"acceptEdits":       "acceptEdits",
		"bypassPermissions": "bypassPermissions",
		"default":           "default",
		"  auto  ":          "auto",
	}
	for in, want := range cases {
		if got := executeMode(in); got != want {
			t.Errorf("executeMode(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestClaimQueuedIsAtomic(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agents.json")
	s, _ := LoadStoreAt(path)
	id := NewRunID()
	if err := s.PutRun(&AgentRun{RunID: id, Project: "P", Phase: Queued, EnqueuedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}

	claimed, err := s.ClaimQueued(id, 123, "lstart")
	if err != nil {
		t.Fatalf("first claim: %v", err)
	}
	if claimed.Phase != Planning || claimed.PID != 123 {
		t.Errorf("claim did not stamp: phase=%s pid=%d", claimed.Phase, claimed.PID)
	}

	if _, err := s.ClaimQueued(id, 456, "ls2"); !errors.Is(err, ErrAlreadyClaimed) {
		t.Errorf("second claim err = %v, want ErrAlreadyClaimed", err)
	}
	if _, err := s.ClaimQueued("ghost", 1, ""); !errors.Is(err, ErrAlreadyClaimed) {
		t.Errorf("missing-run claim err = %v, want ErrAlreadyClaimed", err)
	}
}

// TestClaimForApprovalIsAtomic is ClaimQueued's sibling for the phase one
// step later: only ONE `commandem approve` can claim an awaiting-approval
// run. Before ClaimForApproval existed, executeRun did a non-atomic
// check-then-PutRun (read Phase, then later set it to Executing), so two
// concurrent approvals of the SAME run -- the same project open in two
// panes, each independently offering "Approve & Execute" for the same
// underlying run -- could both pass the stale read and each go on to spawn
// their own isolated worktree + claude turn. This is the exact race
// ClaimQueued's own comment already named for the phase before it (Audit
// M2); this test pins the analogous fix one phase later.
func TestClaimForApprovalIsAtomic(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agents.json")
	s, _ := LoadStoreAt(path)
	id := NewRunID()
	if err := s.PutRun(&AgentRun{RunID: id, Project: "P", Phase: AwaitingApproval, EnqueuedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}

	claimed, err := s.ClaimForApproval(id, 123, "lstart")
	if err != nil {
		t.Fatalf("first claim: %v", err)
	}
	if claimed.Phase != Executing || claimed.PID != 123 {
		t.Errorf("claim did not stamp: phase=%s pid=%d", claimed.Phase, claimed.PID)
	}

	if _, err := s.ClaimForApproval(id, 456, "ls2"); !errors.Is(err, ErrNotAwaitingApproval) {
		t.Errorf("second claim err = %v, want ErrNotAwaitingApproval", err)
	}
	if _, err := s.ClaimForApproval("ghost", 1, ""); !errors.Is(err, ErrNotAwaitingApproval) {
		t.Errorf("missing-run claim err = %v, want ErrNotAwaitingApproval", err)
	}

	// On disk only the winner's stamp survives -- the loser never wrote.
	fresh, _ := LoadStoreAt(path)
	if got := fresh.GetRun(id); got == nil || got.PID != 123 {
		t.Errorf("on-disk PID = %v, want 123 (the winner)", got)
	}
}

func TestResolveContextReviewIsAtomicAndRequiresExactReviewedRevision(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agents.json")
	s, _ := LoadStoreAt(path)
	now := time.Date(2026, 9, 29, 6, 0, 0, 0, time.UTC)
	put := func(id string) {
		t.Helper()
		if err := s.PutRun(&AgentRun{RunID: id, Project: "P", Phase: AwaitingContextReview,
			ContextReview: &ContextReview{State: "awaiting", Reason: "bridge_evidence_changed", RequestedAt: now}, EnqueuedAt: now}); err != nil {
			t.Fatal(err)
		}
	}
	put("reviewed")
	if _, err := s.ResolveContextReview("reviewed", ContextDecisionReviewedMatrix, "", now); err == nil {
		t.Fatal("reviewed decision without revision was accepted")
	}
	resolved, err := s.ResolveContextReview("reviewed", ContextDecisionReviewedMatrix, "sha256:review", now)
	if err != nil || resolved.Phase != AwaitingApproval || resolved.ContextReview.Decision != ContextDecisionReviewedMatrix ||
		resolved.ContextReview.DecisionReviewRevision != "sha256:review" || resolved.PID != 0 {
		t.Fatalf("reviewed resolution = %+v err=%v", resolved, err)
	}
	if _, err := s.ResolveContextReview("reviewed", ContextDecisionTaskOnly, "", now); !errors.Is(err, ErrNotAwaitingContextReview) {
		t.Fatalf("second decision err=%v", err)
	}

	put("task-only")
	resolved, err = s.ResolveContextReview("task-only", ContextDecisionTaskOnly, "ignored", now)
	if err != nil || resolved.Phase != AwaitingApproval || resolved.ContextReview.Decision != ContextDecisionTaskOnly ||
		resolved.ContextReview.DecisionReviewRevision != "" {
		t.Fatalf("task-only resolution = %+v err=%v", resolved, err)
	}

	put("cancel")
	resolved, err = s.ResolveContextReview("cancel", ContextDecisionCancel, "ignored", now)
	if err != nil || resolved.Phase != Killed || resolved.Reason != "context_review_cancelled" || resolved.EndedAt.IsZero() {
		t.Fatalf("cancel resolution = %+v err=%v", resolved, err)
	}
}

func TestClaimQueuedBatchFIFOAndDistinctProjects(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agents.json")
	s, _ := LoadStoreAt(path)
	base := time.Now().UTC().Add(-time.Minute)
	for i, run := range []*AgentRun{
		{RunID: "a1", Project: "A", Phase: Queued, EnqueuedAt: base},
		{RunID: "a2", Project: "A", Phase: Queued, EnqueuedAt: base.Add(time.Second)},
		{RunID: "b1", Project: "B", Phase: Queued, EnqueuedAt: base.Add(2 * time.Second)},
		{RunID: "c1", Project: "C", Phase: Queued, EnqueuedAt: base.Add(3 * time.Second)},
		{RunID: "d0", Project: "D", Phase: Executing, EnqueuedAt: base.Add(-time.Second)},
		{RunID: "d1", Project: "D", Phase: Queued, EnqueuedAt: base.Add(-2 * time.Second)},
		{RunID: "e0", Project: "E", Phase: AwaitingContextReview, ContextReview: &ContextReview{State: "awaiting"}, EnqueuedAt: base.Add(-time.Second)},
		{RunID: "e1", Project: "E", Phase: Queued, EnqueuedAt: base.Add(-3 * time.Second)},
	} {
		if err := s.PutRun(run); err != nil {
			t.Fatalf("seed run %d: %v", i, err)
		}
	}

	claimed, err := s.ClaimQueuedBatch(3, 123, "lstart")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"a1", "b1", "c1"}
	if len(claimed) != len(want) {
		t.Fatalf("claimed %d runs, want %d", len(claimed), len(want))
	}
	for i, run := range claimed {
		if run.RunID != want[i] {
			t.Errorf("claimed[%d] = %q, want %q", i, run.RunID, want[i])
		}
		if run.Phase != Planning || run.PID != 123 || run.ProcStarted != "lstart" || run.StartedAt.IsZero() {
			t.Errorf("claimed[%d] not stamped: %+v", i, run)
		}
	}
	if got := s.GetRun("a2"); got == nil || got.Phase != Queued {
		t.Errorf("second A run phase = %v, want queued", got)
	}
	if got := s.GetRun("d1"); got == nil || got.Phase != Queued {
		t.Errorf("queued run for in-flight D phase = %v, want queued", got)
	}
	if got := s.GetRun("e1"); got == nil || got.Phase != Queued {
		t.Errorf("queued run for context-paused E phase = %v, want queued", got)
	}
	claimed[0].Phase = AwaitingApproval
	if err := s.PutRun(claimed[0]); err != nil {
		t.Fatalf("finish first A run: %v", err)
	}

	// A second store reloads under the same file lock and can only claim the
	// one run left behind; no run returned to the first caller is duplicated.
	other, _ := LoadStoreAt(path)
	next, err := other.ClaimQueuedBatch(3, 456, "other")
	if err != nil {
		t.Fatal(err)
	}
	if len(next) != 1 || next[0].RunID != "a2" {
		t.Fatalf("second batch = %+v, want [a2]; D remains blocked", next)
	}
	if got, err := other.ClaimQueuedBatch(0, 789, "none"); err != nil || len(got) != 0 {
		t.Fatalf("zero-limit batch = (%v, %v), want empty nil", got, err)
	}
}

func TestPutRunAllowsIdempotentTerminalAndForward(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agents.json")
	s, _ := LoadStoreAt(path)
	id := NewRunID()

	r := &AgentRun{RunID: id, Project: "P", Phase: Queued, EnqueuedAt: time.Now().UTC()}
	for _, ph := range []Phase{Queued, Planning, AwaitingApproval, AwaitingContextReview, Executing, Done} {
		r.Phase = ph
		if err := s.PutRun(r); err != nil {
			t.Fatalf("forward transition to %s: %v", ph, err)
		}
	}
	// Done -> Done (idempotent terminal rewrite) is allowed.
	r.Phase = Done
	if err := s.PutRun(r); err != nil {
		t.Errorf("idempotent Done rewrite: %v", err)
	}
}

func TestNewRunIDUniqueSortable(t *testing.T) {
	a, b := NewRunID(), NewRunID()
	if a == b {
		t.Fatalf("ids collided: %q", a)
	}
	if !strings.Contains(a, "-") {
		t.Errorf("id %q not in <unix>-<hex> form", a)
	}
}

func TestRunsRoundTripAndQuery(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agents.json")
	s, err := LoadStoreAt(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}

	r1 := &AgentRun{RunID: NewRunID(), Project: "A", Task: "t1",
		Mode: "plan", Account: "work", Phase: Queued, Unattended: true,
		EnqueuedAt: time.Now().UTC()}
	r2 := &AgentRun{RunID: NewRunID(), Project: "B", Task: "t2",
		Phase: AwaitingApproval, EnqueuedAt: time.Now().UTC()}
	for _, r := range []*AgentRun{r1, r2} {
		if err := s.PutRun(r); err != nil {
			t.Fatalf("PutRun: %v", err)
		}
	}

	// Reload: runs persist alongside State in the same file.
	s2, err := LoadStoreAt(path)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if len(s2.ListRuns()) != 2 {
		t.Fatalf("want 2 runs, got %d", len(s2.ListRuns()))
	}
	got := s2.GetRun(r1.RunID)
	if got == nil || got.Project != "A" || got.Phase != Queued ||
		!got.Unattended || got.Mode != "plan" || got.Account != "work" {
		t.Errorf("r1 round-trip mismatch: %+v", got)
	}
	if q := s2.RunsByPhase(Queued); len(q) != 1 || q[0].RunID != r1.RunID {
		t.Errorf("RunsByPhase(queued) = %+v", q)
	}
	if a := s2.RunsByPhase(AwaitingApproval); len(a) != 1 || a[0].Project != "B" {
		t.Errorf("RunsByPhase(awaiting) = %+v", a)
	}

	// Upsert by RunID: phase transition replaces, doesn't duplicate.
	got.Phase = Planning
	if err := s2.PutRun(got); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	if len(s2.ListRuns()) != 2 {
		t.Errorf("upsert must not add a row: %d", len(s2.ListRuns()))
	}
	if s3, _ := LoadStoreAt(path); s3.GetRun(r1.RunID).Phase != Planning {
		t.Error("upsert phase not persisted")
	}
}

// MissionRef must round-trip through the durable store (Mission m-fed79cd3:
// AgentRun had no field linking a run to the roadmap Mission it belongs
// to). Empty stays omitted on the wire like every other additive field here.
func TestRunMissionRefRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agents.json")
	s, err := LoadStoreAt(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}

	withRef := &AgentRun{RunID: NewRunID(), Project: "A", Task: "t1",
		Phase: Queued, EnqueuedAt: time.Now().UTC(), MissionRef: "A@m-00000001"}
	withoutRef := &AgentRun{RunID: NewRunID(), Project: "B", Task: "t2",
		Phase: Queued, EnqueuedAt: time.Now().UTC()}
	for _, r := range []*AgentRun{withRef, withoutRef} {
		if err := s.PutRun(r); err != nil {
			t.Fatalf("PutRun: %v", err)
		}
	}

	s2, err := LoadStoreAt(path)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if got := s2.GetRun(withRef.RunID); got == nil || got.MissionRef != "A@m-00000001" {
		t.Errorf("mission_ref did not round-trip: %+v", got)
	}
	if got := s2.GetRun(withoutRef.RunID); got == nil || got.MissionRef != "" {
		t.Errorf("mission_ref should stay empty when never set: %+v", got)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"mission_ref": "A@m-00000001"`) {
		t.Errorf("expected mission_ref on the wire for the first run, got: %s", raw)
	}
}

// Runs and the legacy per-project State coexist in one file without
// clobbering each other.
func TestRunsCoexistWithState(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agents.json")
	s, _ := LoadStoreAt(path)
	if err := s.Set(&State{Project: "P", Task: "legacy",
		Phase: Planned, CreatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	if err := s.PutRun(&AgentRun{RunID: "r-1", Project: "P", Task: "new",
		Phase: Queued, EnqueuedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	re, _ := LoadStoreAt(path)
	if re.Get("P") == nil || re.Get("P").Phase != Planned {
		t.Error("State clobbered by PutRun")
	}
	if re.GetRun("r-1") == nil {
		t.Error("Run lost after a State save")
	}
}

func TestReconcileStaleRuns(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agents.json")
	s, _ := LoadStoreAt(path)
	now := time.Now().UTC()
	const fakeLstart = "Fri May 23 10:00:00 2026"
	mk := func(id string, ph Phase, pid int, ps string) {
		_ = s.PutRun(&AgentRun{RunID: id, Project: "P", Task: "t",
			Phase: ph, PID: pid, ProcStarted: ps, EnqueuedAt: now})
	}
	mk("dead-planning", Planning, 4242, fakeLstart)   // pid gone -> failed
	mk("dead-executing", Executing, 4243, fakeLstart) // pid gone -> failed
	mk("live-executing", Executing, 4244, fakeLstart) // pid alive + lstart matches -> untouched
	mk("reused-pid", Executing, 4245, fakeLstart)     // pid alive but lstart mismatch -> failed (reuse)
	mk("legacy-noproc", Executing, 4246, "")          // pid alive but empty ProcStarted -> failed (legacy)
	mk("queued-nopid", Queued, 0, "")                 // not in-flight -> untouched
	mk("done-stale", Done, 4247, fakeLstart)          // terminal -> untouched
	// Parked for a known reset, worker gone -> re-QUEUED (not failed), keeping
	// the reset so the runner does not start it early (owner 2026-09-27).
	_ = s.PutRun(&AgentRun{RunID: "dead-waiting", Project: "P", Task: "t", Phase: WaitingQuota,
		PID: 4248, ProcStarted: fakeLstart, EnqueuedAt: now,
		WaitingUntil: "2026-09-27T20:00:00Z", QuotaResetAt: "2026-09-27T20:00:00Z"})
	_ = s.PutRun(&AgentRun{RunID: "live-waiting", Project: "P", Task: "t", Phase: WaitingQuota,
		PID: 4244, ProcStarted: fakeLstart, EnqueuedAt: now, WaitingUntil: "2026-09-27T20:00:00Z"})

	alive := func(pid int) bool {
		return pid == 4244 || pid == 4245 || pid == 4246
	}
	lstart := func(pid int) string {
		if pid == 4245 {
			return "different start time" // pid reuse: lstart mismatch
		}
		return fakeLstart // 4244 + 4246 match
	}
	if err := reconcileStale(s, alive, lstart, now); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	re, _ := LoadStoreAt(path)
	want := map[string]Phase{
		"dead-planning":  Failed,    // pid gone
		"dead-executing": Failed,    // pid gone
		"live-executing": Executing, // pid alive + lstart matches
		"reused-pid":     Failed,    // pid alive but lstart mismatch
		"legacy-noproc":  Failed,    // pid alive but empty ProcStarted
		"queued-nopid":   Queued,    // not in-flight
		"dead-waiting":   Queued,    // parked, worker gone -> requeued
		"live-waiting":   WaitingQuota,
		"done-stale":     Done, // terminal phase
	}
	for id, wph := range want {
		if got := re.GetRun(id).Phase; got != wph {
			t.Errorf("%s: phase=%s want %s", id, got, wph)
		}
	}
	if r := re.GetRun("dead-planning"); r.Err == "" || r.EndedAt.IsZero() {
		t.Errorf("reconciled run must carry Err + EndedAt: %+v", r)
	}
	if r := re.GetRun("reused-pid"); !strings.Contains(r.Err, "reuse") {
		t.Errorf("reused-pid Err should mention reuse: %q", r.Err)
	}
	if r := re.runs["dead-waiting"]; r == nil || r.PID != 0 || r.ProcStarted != "" ||
		r.WaitingUntil != "2026-09-27T20:00:00Z" || r.Err != "" || r.Requeued == "" {
		t.Fatalf("requeued run = %+v", r)
	}
}

// Regression: a run another process completed (wrote Done, exited)
// between our in-memory view and the reconcile must NOT be clobbered
// back to Failed. The sweep reloads under the flock, so it sees Done and
// skips it. (Before the single-mutate fix, staleness was decided from a
// stale snapshot and PutRun overwrote the disk's Done with Failed.)
func TestReconcileDoesNotClobberConcurrentDone(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agents.json")
	s, _ := LoadStoreAt(path)
	now := time.Now().UTC()
	const ps = "Fri May 23 10:00:00 2026"

	// s sees the run as Executing with a (dead) pid.
	if err := s.PutRun(&AgentRun{RunID: "r", Project: "P", Task: "t",
		Phase: Executing, PID: 9999, ProcStarted: ps, EnqueuedAt: now}); err != nil {
		t.Fatal(err)
	}

	// Another process finishes it: a second store writes Done to disk.
	// s's in-memory copy still says Executing.
	other, _ := LoadStoreAt(path)
	done := other.GetRun("r")
	done.Phase = Done
	done.EndedAt = now
	if err := other.PutRun(done); err != nil {
		t.Fatal(err)
	}

	// Reconcile on the STALE store. pid 9999 is "dead", so the old code
	// would mark it Failed; the fix reloads disk, sees Done, leaves it.
	deadAll := func(int) bool { return false }
	if err := reconcileStale(s, deadAll, func(int) string { return ps }, now); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if got := mustReload(t, path).GetRun("r").Phase; got != Done {
		t.Errorf("concurrent Done clobbered to %s; want Done", got)
	}
}

func mustReload(t *testing.T, path string) *Store {
	t.Helper()
	s, err := LoadStoreAt(path)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	return s
}

func TestPruneTerminalRuns(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	memory := &runreview.Memory{}
	restore := runreview.UseBackend(memory)
	defer restore()
	for _, id := range []string{"f", "k"} {
		memory.Record(id, runreview.Acknowledgment{Kind: "seen", Actor: "owner", At: time.Now()})
	}
	path := filepath.Join(t.TempDir(), "agents.json")
	s, _ := LoadStoreAt(path)
	now := time.Now().UTC()
	put := func(id string, ph Phase) {
		_ = s.PutRun(&AgentRun{RunID: id, Project: "P", Task: "t",
			Phase: ph, EnqueuedAt: now})
	}
	put("q", Queued)               // kept (actionable)
	put("plan", Planning)          // kept (in-flight)
	put("await", AwaitingApproval) // kept (needs human)
	put("exec", Executing)         // kept (in-flight)
	put("d", Done)                 // pruned
	put("f", Failed)               // pruned
	put("k", Killed)               // pruned

	n, err := s.PruneTerminalRuns()
	if err != nil || n != 3 {
		t.Fatalf("prune removed %d (err=%v), want 3", n, err)
	}
	re, _ := LoadStoreAt(path)
	for _, keep := range []string{"q", "plan", "await", "exec"} {
		if re.GetRun(keep) == nil {
			t.Errorf("%s must survive prune", keep)
		}
	}
	for _, gone := range []string{"d", "f", "k"} {
		if re.GetRun(gone) != nil {
			t.Errorf("%s should be pruned", gone)
		}
	}
	// No-op prune doesn't error and removes nothing.
	if n2, err := re.PruneTerminalRuns(); err != nil || n2 != 0 {
		t.Errorf("second prune: n=%d err=%v want 0,nil", n2, err)
	}
}

// TestTerminalRunCap: every mutate enforces maxTerminalRuns -- the oldest
// terminal runs beyond the cap are dropped, in-flight/actionable runs are
// never dropped, and the trim persists to disk. This is the unbounded-growth
// guard for users who dispatch fleets but never run the runner's age-based
// housekeeping.
func TestTerminalRunCap(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	path := filepath.Join(t.TempDir(), "agents.json")
	s, err := LoadStoreAt(path)
	if err != nil {
		t.Fatal(err)
	}
	base := time.Now().UTC().Add(-time.Duration(maxTerminalRuns+60) * time.Minute)

	// In-flight + actionable runs (must all survive, regardless of age).
	for i, ph := range []Phase{Queued, Planning, AwaitingApproval, AwaitingContextReview, Executing} {
		if err := s.PutRun(&AgentRun{RunID: fmt.Sprintf("live-%d", i), Project: "p",
			Phase: ph, EnqueuedAt: base}); err != nil {
			t.Fatal(err)
		}
	}
	// maxTerminalRuns+30 terminal runs, oldest-first EndedAt.
	over := 30
	for i := 0; i < maxTerminalRuns+over; i++ {
		if err := s.PutRun(&AgentRun{RunID: fmt.Sprintf("done-%d", i), Project: "p",
			Phase: Done, EnqueuedAt: base, EndedAt: base.Add(time.Duration(i) * time.Minute)}); err != nil {
			t.Fatal(err)
		}
	}

	re := mustReload(t, path)
	term, live := 0, 0
	for _, r := range re.ListRuns() {
		if isTerminalPhase(r.Phase) {
			term++
		} else {
			live++
		}
	}
	if term != maxTerminalRuns {
		t.Errorf("terminal runs on disk = %d, want exactly %d", term, maxTerminalRuns)
	}
	if live != 5 {
		t.Errorf("in-flight/actionable runs = %d, want all 5 kept", live)
	}
	// The dropped ones are the OLDEST: done-0..done-(over-1) gone, the rest kept.
	if re.GetRun("done-0") != nil {
		t.Error("oldest terminal run should have been capped away")
	}
	if re.GetRun(fmt.Sprintf("done-%d", over-1)) != nil {
		t.Errorf("done-%d (still below the survival cutoff) should be gone", over-1)
	}
	if re.GetRun(fmt.Sprintf("done-%d", over)) == nil {
		t.Errorf("done-%d (the oldest survivor) should be kept", over)
	}
	if re.GetRun(fmt.Sprintf("done-%d", maxTerminalRuns+over-1)) == nil {
		t.Error("newest terminal run should be kept")
	}
}

func TestPruneTerminalRunsOlderThan(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	path := filepath.Join(t.TempDir(), "agents.json")
	s, err := LoadStoreAt(path)
	if err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-10 * 24 * time.Hour)
	recent := time.Now().Add(-1 * time.Hour)
	_ = s.PutRun(&AgentRun{RunID: "old", Project: "p", Phase: Done, EndedAt: old})
	_ = s.PutRun(&AgentRun{RunID: "recent", Project: "p", Phase: Done, EndedAt: recent})
	_ = s.PutRun(&AgentRun{RunID: "live", Project: "p", Phase: Executing})

	n, err := s.PruneTerminalRunsOlderThan(time.Now().Add(-7 * 24 * time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Errorf("pruned %d, want 1 (only the >7d terminal run)", n)
	}
	ids := map[string]bool{}
	for _, r := range s.ListRuns() {
		ids[r.RunID] = true
	}
	if ids["old"] {
		t.Error("old terminal run should have been pruned")
	}
	if !ids["recent"] || !ids["live"] {
		t.Error("recent terminal + live runs must survive")
	}
}

// A run reconcileStale re-queued while parked keeps its reset time; the
// runner must not claim it before then (owner 2026-09-27).
func TestClaimQueuedBatchWaitsForARequeuedRunsReset(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agents.json")
	s, _ := LoadStoreAt(path)
	now := time.Now().UTC()
	future := now.Add(2 * time.Hour).Format(time.RFC3339)
	past := now.Add(-2 * time.Hour).Format(time.RFC3339)
	_ = s.PutRun(&AgentRun{RunID: "parked", Project: "A", Task: "t", Phase: Queued, EnqueuedAt: now.Add(-time.Hour), WaitingUntil: future})
	_ = s.PutRun(&AgentRun{RunID: "reset-passed", Project: "B", Task: "t", Phase: Queued, EnqueuedAt: now, WaitingUntil: past})
	_ = s.PutRun(&AgentRun{RunID: "plain", Project: "C", Task: "t", Phase: Queued, EnqueuedAt: now})
	claimed, err := s.ClaimQueuedBatch(5, 1, "x")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, r := range claimed {
		got[r.RunID] = true
	}
	if got["parked"] || !got["reset-passed"] || !got["plain"] {
		t.Fatalf("claimed = %v; the parked run must wait for its reset", got)
	}
}

// Seed run 1793828387: the owner's default_mode preference (owner request) reached a
// headless claude on approve and every Edit was denied. A human-approved run
// executes "default" as acceptEdits; the runner (no per-run human) keeps its
// old meaning, and says so through ModeCanEditHeadless.
func TestApprovedExecuteModeResolution(t *testing.T) {
	cases := map[string]string{
		"": "acceptEdits", "plan": "acceptEdits", "default": "acceptEdits", "  default ": "acceptEdits",
		"acceptEdits": "acceptEdits", "bypassPermissions": "bypassPermissions", "  auto  ": "auto", "dontAsk": "dontAsk",
	}
	for in, want := range cases {
		if got := ApprovedExecuteMode(in); got != want {
			t.Errorf("ApprovedExecuteMode(%q) = %q, want %q", in, got, want)
		}
	}
	if executeMode("default") != "default" {
		t.Error("runner execute mode must keep default as default")
	}
	if ModeCanEditHeadless("default") || !ModeCanEditHeadless("plan") || !ModeCanEditHeadless("acceptEdits") {
		t.Error("ModeCanEditHeadless wrong")
	}
}
