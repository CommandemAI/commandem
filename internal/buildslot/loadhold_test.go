package buildslot

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func holdPolicy(maxWait time.Duration) LoadPolicy {
	return LoadPolicy{Threshold: 40, Hard: 240, MaxWait: maxWait, Source: "test"}
}

func fakeLoad(v *atomic.Value) func() float64 { return func() float64 { return v.Load().(float64) } }

// loadSteps is a load source driven by how often the queue reads it, not by
// the wall clock: it reports hi until it has been read drops times, then lo.
// A read can be made slow (lag) to simulate a loaded machine. onRead, when set,
// runs after each read with the read count.
type loadSteps struct {
	hi, lo float64
	drops  int32
	lag    time.Duration
	reads  atomic.Int32
	onRead func(n int32)
}

func (l *loadSteps) read() float64 {
	if l.lag > 0 {
		time.Sleep(l.lag)
	}
	n := l.reads.Add(1)
	if l.onRead != nil {
		l.onRead(n)
	}
	if n > l.drops {
		return l.lo
	}
	return l.hi
}

// (a) above the threshold a new job waits (another job is running, so the
// sole-job exit does not apply) and is admitted once the load drops.
// (b) the running job keeps its slot throughout.
//
// Hermetic (2026-12-04): this failed in a loaded batch at 10.7 s because the
// load drop and both waits were wall-clock timers (a 300 ms sleep, a 400 ms
// and a 5 s budget) racing slow lock and status I/O. The drop is now keyed to
// the number of load reads; the contexts are hang caps, never the assertion.
func TestLoadHoldWaitsThenAdmitsWhenLoadDrops(t *testing.T) { runLoadHoldDrop(t, 0) }

// Control: the same scenario with every load read slowed to 1.5 s, as on a
// loaded machine. A wall-clock budget cannot pass this; the read-count one can.
func TestLoadHoldDropSurvivesSlowLoadReads(t *testing.T) { runLoadHoldDrop(t, 1500*time.Millisecond) }

func runLoadHoldDrop(t *testing.T, lag time.Duration) {
	isolate(t)
	two := func() int { return 2 }
	running, err := tryFor(t, Request{N: two, Label: "running"}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	defer running.Release()
	ls := &loadSteps{hi: 47, lo: 20, drops: 1 << 30, lag: lag}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	// Held: cancel the first wait once the queue has re-read the load three
	// times and still declined to admit.
	ls.onRead = func(n int32) {
		if n >= 3 {
			cancel()
		}
	}
	req := Request{N: two, Label: "new", Policy: holdPolicy(time.Hour), Load: ls.read}
	if h, err := AcquireWith(ctx, req); err == nil {
		h.Release()
		t.Fatal("job admitted at load 47 > 40 while another job ran")
	}
	if st, _ := Status(2); !st[0].Busy {
		t.Fatal("the running job lost its slot")
	}
	// Now the load drops after two more reads.
	ls.onRead = nil
	ls.drops = ls.reads.Load() + 2
	h, err := tryFor(t, req, time.Minute)
	if err != nil {
		t.Fatalf("not admitted after load dropped: %v", err)
	}
	defer h.Release()
	if h.Hold == nil || h.Hold.Outcome != "load dropped" || h.Hold.Reason != "load" {
		t.Fatalf("hold = %+v", h.Hold)
	}
	if st, _ := Status(2); !st[0].Busy {
		t.Fatal("the running job lost its slot after the admit")
	}
}

// Sole job: nothing else running and load under the hard ceiling admits at once.
func TestLoadHoldSoleJobAdmittedUnderHardCeiling(t *testing.T) {
	isolate(t)
	var load atomic.Value
	load.Store(63.0)
	h, err := tryFor(t, Request{N: func() int { return 2 }, Label: "only", Policy: holdPolicy(time.Hour), Load: fakeLoad(&load)}, time.Second)
	if err != nil {
		t.Fatalf("sole job held at load 63: %v", err)
	}
	defer h.Release()
	if h.Hold == nil || h.Hold.Outcome != "sole job" || h.Hold.Running != 0 {
		t.Fatalf("hold = %+v", h.Hold)
	}
	h.Release()
	// Above the hard ceiling even the sole job waits.
	load.Store(300.0)
	if h2, err := tryFor(t, Request{N: func() int { return 2 }, Label: "only", Policy: holdPolicy(time.Hour), Load: fakeLoad(&load)}, 400*time.Millisecond); err == nil {
		h2.Release()
		t.Fatal("sole job admitted above the hard ceiling")
	}
}

// Starvation guard: after MaxWait a job is admitted if fewer than 2 run, and
// is not admitted while 2 run.
func TestLoadHoldStarvationGuard(t *testing.T) {
	isolate(t)
	three := func() int { return 3 }
	a, _ := tryFor(t, Request{N: three, Label: "a"}, time.Second)
	defer a.Release()
	var load atomic.Value
	load.Store(63.0)
	req := Request{N: three, Label: "late", Policy: holdPolicy(500 * time.Millisecond), Load: fakeLoad(&load)}
	start := time.Now()
	h, err := tryFor(t, req, 5*time.Second)
	if err != nil {
		t.Fatalf("starved job never admitted: %v", err)
	}
	defer h.Release()
	if time.Since(start) < 450*time.Millisecond {
		t.Fatalf("admitted before MaxWait: %v", time.Since(start))
	}
	if h.Hold == nil || h.Hold.Outcome != "starvation guard" || h.Hold.Running != 1 {
		t.Fatalf("hold = %+v", h.Hold)
	}
	if got := h.Hold.Disclosure(h.HoldWaited); !strings.Contains(got, "load 63 > 40") || !strings.Contains(got, "only 1 job running") {
		t.Fatalf("disclosure = %q", got)
	}
	// Two running: the guard does not admit a third.
	four := func() int { return 4 }
	b, _ := tryFor(t, Request{N: four, Label: "b", Policy: holdPolicy(time.Hour), Load: func() float64 { return 1 }}, time.Second)
	defer b.Release()
	req.N = four
	if x, err := tryFor(t, req, 900*time.Millisecond); err == nil {
		x.Release()
		t.Fatal("starvation guard admitted a job while 2 were running")
	}
}

func TestLoadPolicyScalesWithCoresAndEnv(t *testing.T) {
	t.Setenv(EnvMaxLoad, "")
	t.Setenv(EnvMaxWait, "")
	p := PolicyFromEnv(16)
	if p.Threshold != 40 || p.Hard != 96 || p.MaxWait != 10*time.Minute {
		t.Fatalf("default policy = %+v", p)
	}
	t.Setenv(EnvMaxLoad, "off")
	if PolicyFromEnv(16).Threshold != 0 {
		t.Fatal("off did not disable the hold")
	}
	t.Setenv(EnvMaxLoad, "55")
	t.Setenv(EnvMaxWait, "2m")
	if p := PolicyFromEnv(16); p.Threshold != 55 || p.MaxWait != 2*time.Minute || !strings.Contains(p.Source, EnvMaxLoad) {
		t.Fatalf("env policy = %+v", p)
	}
}

// (d) the slot dir comes from the real support dir, not the caller's env.
func TestSlotDirIgnoresCallerHomeAndSupportDir(t *testing.T) {
	priv := t.TempDir()
	t.Setenv(EnvSlotSupportDir, "")
	t.Setenv("HOME", priv)
	t.Setenv("COMMANDEM_HOME", priv)
	t.Setenv("COMMANDEM_SUPPORT_DIR", priv)
	got := resolveSlotDir(false)
	if strings.HasPrefix(got, priv) {
		t.Fatalf("slot dir %q follows the caller's env", got)
	}
	if want := filepath.Join(RealSupportDir(), "slots"); got != want {
		t.Fatalf("slot dir = %q, want %q", got, want)
	}
	// An explicit slot dir (tests) wins.
	t.Setenv(EnvSlotSupportDir, filepath.Join(priv, "s"))
	if got := resolveSlotDir(false); got != filepath.Join(priv, "s", "slots") {
		t.Fatalf("explicit slot dir = %q", got)
	}
}

// (e) relative and in-worktree dirs are refused.
func TestCheckDirRefusesRelativeAndWorktree(t *testing.T) {
	t.Setenv(EnvSlotSupportDir, "rel/dir")
	if err := CheckDir(); err == nil || !strings.Contains(err.Error(), "relative") {
		t.Fatalf("relative accepted: %v", err)
	}
	wt := t.TempDir()
	if err := os.WriteFile(filepath.Join(wt, ".git"), []byte("gitdir: x"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv(EnvSlotSupportDir, filepath.Join(wt, "sub"))
	if err := CheckDir(); err == nil || !strings.Contains(err.Error(), "git worktree") {
		t.Fatalf("worktree accepted: %v", err)
	}
	t.Setenv(EnvSlotSupportDir, t.TempDir())
	if err := CheckDir(); err != nil {
		t.Fatalf("private temp dir refused: %v", err)
	}
}

// (f) the package tests' isolate helper pins a private slot dir.
func TestIsolateUsesPrivateSlotDir(t *testing.T) {
	isolate(t)
	if !strings.HasPrefix(Dir(), os.Getenv(EnvSlotSupportDir)) || os.Getenv(EnvSlotSupportDir) == "" {
		t.Fatalf("Dir() = %q not under private slot dir", Dir())
	}
}

func clearSlotEnv(t *testing.T) {
	t.Helper()
	for _, k := range []string{EnvSlotSupportDir, "COMMANDEM_SUPPORT_DIR", "POLARIS_SUPPORT_DIR", "COMMANDEM_HOME", "POLARIS_HOME"} {
		t.Setenv(k, "")
	}
}

// (a) an Outpost node's own COMMANDEM_HOME (outside temp and worktrees) keeps
// its slot state there.
func TestSlotDirFollowsNodeHome(t *testing.T) {
	clearSlotEnv(t)
	t.Setenv("COMMANDEM_HOME", "/srv/commandem-node-data")
	d, fb := resolveSlotDirReason(false)
	if d != "/srv/commandem-node-data/slots" || fb != "" {
		t.Fatalf("dir=%q fallback=%q", d, fb)
	}
	t.Setenv("COMMANDEM_SUPPORT_DIR", "/srv/other-support")
	if d, _ := resolveSlotDirReason(false); d != "/srv/other-support/slots" {
		t.Fatalf("support dir should win over home: %q", d)
	}
}

// (b) a temp home falls back to the account default and says why.
func TestSlotDirTempHomeFallsBack(t *testing.T) {
	clearSlotEnv(t)
	tmp := t.TempDir()
	t.Setenv("COMMANDEM_HOME", tmp)
	d, fb := resolveSlotDirReason(false)
	if d != filepath.Join(RealSupportDir(), "slots") || !strings.Contains(fb, "temp") || !strings.Contains(fb, tmp) {
		t.Fatalf("dir=%q fallback=%q", d, fb)
	}
	t.Setenv("COMMANDEM_HOME", "/tmp/x")
	if _, fb := resolveSlotDirReason(false); !strings.Contains(fb, "temp") {
		t.Fatalf("/tmp not treated as temp: %q", fb)
	}
	// The explicit slot dir still wins and is no fallback.
	t.Setenv(EnvSlotSupportDir, tmp)
	if d, fb := resolveSlotDirReason(false); d != filepath.Join(tmp, "slots") || fb != "" {
		t.Fatalf("explicit: dir=%q fallback=%q", d, fb)
	}
}

// The receipt carries the reason.
func TestRecordCarriesSlotDirFallback(t *testing.T) {
	isolate(t)
	if err := AppendRecord(Record{Label: "x", SlotDirFallback: "COMMANDEM_HOME=/tmp/x is under the OS temp dir"}); err != nil {
		t.Fatal(err)
	}
	rs := ReadRecords(time.Time{})
	if len(rs) != 1 || !strings.Contains(rs[0].SlotDirFallback, "temp dir") {
		t.Fatalf("records = %+v", rs)
	}
}

// (c) a worktree path and a relative path fall back.
func TestSlotDirWorktreeAndRelativeFallBack(t *testing.T) {
	clearSlotEnv(t)
	wt := t.TempDir()
	if err := os.WriteFile(filepath.Join(wt, ".git"), []byte("gitdir: x"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_SUPPORT_DIR", filepath.Join(wt, "state"))
	d, fb := resolveSlotDirReason(false)
	if d != filepath.Join(RealSupportDir(), "slots") || !strings.Contains(fb, "git worktree") {
		t.Fatalf("worktree: dir=%q fallback=%q", d, fb)
	}
	t.Setenv("COMMANDEM_SUPPORT_DIR", "rel/state")
	if d, fb := resolveSlotDirReason(false); d != filepath.Join(RealSupportDir(), "slots") || !strings.Contains(fb, "relative") {
		t.Fatalf("relative: dir=%q fallback=%q", d, fb)
	}
}
