package agents

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// A holder whose pid is still ALIVE but older than maxHolderAge must
// be pruned anyway (the absolute backstop): after a crash + pid reuse
// by an unrelated live process, pidAlive stays true forever, so age
// is the only thing that frees the project. Distinct from
// TestAcquireReclaimsStaleLock, which exercises the dead-pid path.
func TestAcquireReclaimsAgedLiveLock(t *testing.T) {
	t.Setenv("COMMANDEM_MAX_AGENTS", "")
	t.Setenv("COMMANDEM_MAX_AGENTS_PER_PROJECT", "")
	lp := filepath.Join(t.TempDir(), "agents.lock")

	old := time.Now().UTC().Add(-(maxHolderAge + time.Hour)).Format(time.RFC3339)
	aged := fmt.Sprintf(
		`{"holders":[{"pid":%d,"key":"/work/p","project":"Aged","task":"chat","started_at":%q}]}`,
		os.Getpid(), old) // our own pid: definitely alive
	if err := os.WriteFile(lp, []byte(aged), 0o644); err != nil {
		t.Fatal(err)
	}

	if live := readLiveHolders(lp); len(live) != 0 {
		t.Fatalf("aged live holder must be pruned, still see %d", len(live))
	}
	rel, err := AcquireAt(lp, "/work/p", "Live", "chat")
	if err != nil {
		t.Fatalf("aged-out lock must be reclaimable, got %v", err)
	}
	rel()
}

// A project misconfigured with a non-absolute working_dir (notably "." -- the
// real bug: a junk "pathem" registry entry with working_dir = ".") must be
// REFUSED, not acquired under that bogus key. Otherwise every such project
// dedups under one key and wedges the per-project lock, surfacing a phantom
// "an agent is already running for <X>" for an unrelated project.
func TestAcquireRejectsNonAbsoluteKey(t *testing.T) {
	lp := filepath.Join(t.TempDir(), "agents.lock")
	for _, bad := range []string{".", "", "relative/dir", "./x"} {
		if rel, err := AcquireAt(lp, bad, "Misconfigured", "chat"); err == nil {
			rel()
			t.Errorf("AcquireAt(key=%q) should be refused (non-absolute working dir)", bad)
		}
	}
	// A valid absolute key still acquires normally.
	rel, err := AcquireAt(lp, "/work/p", "Live", "chat")
	if err != nil {
		t.Fatalf("absolute key should acquire: %v", err)
	}
	rel()
}

// A holder just under maxHolderAge with a live pid stays held (the
// backstop must not be over-eager and free a legitimately long run).
func TestFreshLiveLockNotReclaimed(t *testing.T) {
	lp := filepath.Join(t.TempDir(), "agents.lock")
	young := time.Now().UTC().Add(-(maxHolderAge - time.Hour)).Format(time.RFC3339)
	// Production Acquire writes proc_started; tests must match (the
	// pid-reuse defense in readLiveHolders treats an empty
	// proc_started as a stale legacy holder by design).
	procStarted := ProcLstart(os.Getpid())
	raw := fmt.Sprintf(
		`{"holders":[{"pid":%d,"key":"/work/p","project":"Busy","task":"chat","started_at":%q,"proc_started":%q}]}`,
		os.Getpid(), young, procStarted)
	if err := os.WriteFile(lp, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	if live := readLiveHolders(lp); len(live) != 1 {
		t.Fatalf("fresh live holder must survive, got %d", len(live))
	}
}

// Many goroutines hammering Acquire/release on DISTINCT keys (no cap)
// must never lose or resurrect a holder: the flock-serialized RMW is
// the only thing preventing a lost append or a stale-write overwrite.
// Distinct keys avoid the single-process (pid,key) release-drops-all
// artifact, so this isolates exactly the flock invariant. Run with
// -race to also catch shared-state data races.
func TestLockConcurrentFanoutNoLeak(t *testing.T) {
	t.Setenv("COMMANDEM_MAX_AGENTS", "")
	t.Setenv("COMMANDEM_MAX_AGENTS_PER_PROJECT", "")
	lp := filepath.Join(t.TempDir(), "agents.lock")

	const workers, iters = 4, 10
	var wg sync.WaitGroup
	var fails atomic.Int64
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			key := fmt.Sprintf("/w/%d", id) // distinct per goroutine
			for i := 0; i < iters; i++ {
				rel, err := AcquireAt(lp, key, "Fan", "worker")
				if err != nil {
					// Distinct keys + no cap: acquire must always
					// succeed; anything else is a flock/RMW defect.
					fails.Add(1)
					t.Errorf("worker %d iter %d: unexpected %v", id, i, err)
					return
				}
				rel()
			}
		}(w)
	}
	wg.Wait()
	if fails.Load() != 0 {
		t.Fatalf("%d acquire failures under concurrency", fails.Load())
	}
	// Every holder released exactly once -> nothing leaked, nothing
	// resurrected. (Last release removes the file entirely.)
	if live := readLiveHolders(lp); len(live) != 0 {
		t.Fatalf("after all release, %d holders leaked: %+v", len(live), live)
	}
}

// Under the default per-project cap of 1, many goroutines contending
// the SAME key serialize: at most one holder for that key at any
// instant, callers see only nil or *ErrBusy (never a torn read), and
// nothing leaks once contention ends.
func TestLockSameKeySerializes(t *testing.T) {
	t.Setenv("COMMANDEM_MAX_AGENTS", "")
	t.Setenv("COMMANDEM_MAX_AGENTS_PER_PROJECT", "") // default 1
	lp := filepath.Join(t.TempDir(), "agents.lock")
	const key = "/w/contended"

	const workers, iters = 12, 30
	var wg sync.WaitGroup
	var held atomic.Int32
	var maxHeld atomic.Int32
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < iters; i++ {
				rel, err := AcquireAt(lp, key, "C", "chat")
				if err != nil {
					var busy *ErrBusy
					if !errors.As(err, &busy) {
						t.Errorf("want nil or *ErrBusy, got %v", err)
					}
					continue
				}
				n := held.Add(1)
				for {
					m := maxHeld.Load()
					if n <= m || maxHeld.CompareAndSwap(m, n) {
						break
					}
				}
				held.Add(-1)
				rel()
			}
		}()
	}
	wg.Wait()
	if got := maxHeld.Load(); got > 1 {
		t.Fatalf("per-project cap 1 violated: %d concurrent holders", got)
	}
	if live := readLiveHolders(lp); len(live) != 0 {
		t.Fatalf("after contention, %d holders leaked: %+v", len(live), live)
	}
}

func TestHolderStillValid(t *testing.T) {
	now := time.Date(2026, 5, 19, 12, 0, 0, 0, time.UTC)
	freshHolder := func(pid int, ps string) holder {
		return holder{PID: pid, Key: "/k", Project: "P", Task: "chat",
			StartedAt: now.Add(-1 * time.Minute), ProcStarted: ps}
	}
	always := func(int) bool { return true }
	never := func(int) bool { return false }
	const sameLstart = "Mon May 19 11:50:00 2026"
	matching := func(int) string { return sameLstart }
	different := func(int) string { return "Mon May 19 11:00:00 2026" }

	// Happy path: alive + lstart matches + fresh.
	if !holderStillValid(freshHolder(1234, sameLstart), now, always, matching) {
		t.Error("matching holder must be live")
	}
	// Dead pid -> stale.
	if holderStillValid(freshHolder(1234, sameLstart), now, never, matching) {
		t.Error("dead pid must be stale")
	}
	// pid alive BUT lstart differs (pid-reuse): MUST be stale.
	// This is the bug the user just hit.
	if holderStillValid(freshHolder(1234, sameLstart), now, always, different) {
		t.Error("alive pid with mismatched lstart MUST be stale (pid-reuse)")
	}
	// Empty ProcStarted (legacy/pre-fix holder): treated as stale so
	// old locks self-heal without forcing a migration.
	if holderStillValid(freshHolder(1234, ""), now, always, matching) {
		t.Error("empty ProcStarted must be treated as stale (legacy)")
	}
	// Over age backstop.
	h := freshHolder(1234, sameLstart)
	h.StartedAt = now.Add(-25 * time.Hour)
	if holderStillValid(h, now, always, matching) {
		t.Error("over-age holder must be stale")
	}
	// Bad pid.
	if holderStillValid(freshHolder(0, sameLstart), now, always, matching) {
		t.Error("pid<=0 must be stale")
	}
}

func TestProcLstartSelf(t *testing.T) {
	// Sanity: this process's own lstart is non-empty (proves ps works
	// on the host running the tests).
	if s := ProcLstart(os.Getpid()); s == "" {
		t.Error("ProcLstart(self) was empty - ps lstart unavailable?")
	}
	// A bogus pid yields empty.
	if s := ProcLstart(-1); s != "" {
		t.Errorf("ProcLstart(-1) = %q, want empty", s)
	}
}

// TestLockDistinctKeysRunConcurrently pins the property that makes an agent
// WORKTREE a real fix for cross-agent starvation: the lock keys on the
// working DIR, so a second checkout of the same repo is an independent slot.
//
// It also pins the interactive-chat carve-out that makes the starvation
// SURPRISING. Per-project cap is 1 by default, but Acquire raises it to 2
// when the task and every same-key holder are interactive chats (the app has
// two visible project panes). So two chat agents coexist on one repo and the
// THIRD is refused -- which is what an operator actually hits after an app
// relaunch leaves a previous chat holder occupying one of the two slots.
func TestLockDistinctKeysRunConcurrently(t *testing.T) {
	t.Setenv("COMMANDEM_MAX_AGENTS", "")
	t.Setenv("COMMANDEM_MAX_AGENTS_PER_PROJECT", "") // default 1, chats get 2
	lp := filepath.Join(t.TempDir(), "agents.lock")
	const main, worktree = "/w/repo", "/w/worktrees/repo-codex"

	// Two interactive chats on the SAME checkout are allowed by the carve-out.
	relA, err := AcquireAt(lp, main, "Repo", "chat")
	if err != nil {
		t.Fatalf("first chat could not acquire: %v", err)
	}
	defer relA()
	relB, err := AcquireAt(lp, main, "Repo", "chat:antigravity")
	if err != nil {
		t.Fatalf("second chat refused; the cap-2 chat carve-out regressed: %v", err)
	}

	// The THIRD is refused -- the operator-visible symptom.
	if rel, err := AcquireAt(lp, main, "Repo", "chat:codex"); err == nil {
		rel()
		t.Fatal("third chat on one key admitted; the per-project cap regressed")
	} else {
		var busy *ErrBusy
		if !errors.As(err, &busy) {
			t.Fatalf("want *ErrBusy for a full project, got %v", err)
		}
		if busy.Global {
			t.Fatal("a full PROJECT must not be reported as a global-cap busy")
		}
		if busy.Limit != 2 || len(busy.Active) != 2 {
			t.Fatalf("full project context = %+v, want limit 2 and both active chats", busy)
		}
		message := busy.Error()
		for _, want := range []string{
			`project chat session limit (2) reached for "Repo"`,
			"Claude chat", "Antigravity chat", "finish or stop one, then retry",
		} {
			if !strings.Contains(message, want) {
				t.Errorf("busy message %q does not explain %q", message, want)
			}
		}
	}

	// Same third agent on a WORKTREE key acquires: distinct dir, distinct slot.
	relWt, err := AcquireAt(lp, worktree, "Repo-codex", "chat:codex")
	if err != nil {
		t.Fatalf("worktree starved by the main checkout's holders: %v", err)
	}
	if live := readLiveHolders(lp); len(live) != 3 {
		t.Fatalf("want 3 holders (2 main + 1 worktree), got %d: %+v", len(live), live)
	}

	// Releasing the worktree frees ONLY the worktree slot; the two main-key
	// chats are untouched. This is the isolation the worktree is for.
	relWt()
	live := readLiveHolders(lp)
	if len(live) != 2 {
		t.Fatalf("releasing the worktree must leave the 2 main holders, got %+v", live)
	}
	for _, h := range live {
		if h.Key != main {
			t.Fatalf("worktree holder survived its release: %+v", h)
		}
	}

	// Freeing a main slot is what an app relaunch eventually does; the
	// previously-refused agent then fits on the main key too.
	//
	// NB release is scoped by (pid, key), not by individual holder, so in this
	// SINGLE-PROCESS test relB() drops both main-key holders at once. In
	// production that aliasing cannot occur: every chat is its own `commandem
	// chat` process, so each holder has a distinct pid.
	relB()
	rel3, err := AcquireAt(lp, main, "Repo", "chat:codex")
	if err != nil {
		t.Fatalf("a freed chat slot must admit the waiting agent: %v", err)
	}
	rel3()
	if live := readLiveHolders(lp); len(live) != 0 {
		t.Fatalf("all holders released, got %+v", live)
	}
}
