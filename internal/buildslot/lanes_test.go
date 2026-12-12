package buildslot

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func isolate(t *testing.T) {
	t.Helper()
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_BUILD_SLOTS", "")
	t.Setenv(EnvSlotSupportDir, t.TempDir())
}

func tryFor(t *testing.T, req Request, d time.Duration) (*Held, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	return AcquireWith(ctx, req)
}

func TestFastSlotIsReservedFromBackgroundJobs(t *testing.T) {
	isolate(t)
	one := func() int { return 1 }
	bg, err := tryFor(t, Request{N: one, Label: "menubar-build"}, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer bg.Release()
	// General is full. A second background job must NOT slip into the fast
	// slot, which is free.
	if h, err := tryFor(t, Request{N: one, Label: "bg-2"}, 600*time.Millisecond); err == nil {
		h.Release()
		t.Fatal("a background job took the reserved fast slot")
	}
	// A push gets the fast slot at once although every general slot is busy.
	start := time.Now()
	push, err := tryFor(t, Request{N: one, Label: "push-main", Fast: true}, time.Second)
	if err != nil {
		t.Fatalf("push waited behind a release build: %v", err)
	}
	if !push.Fast || time.Since(start) > 500*time.Millisecond {
		t.Fatalf("fast=%v after %v", push.Fast, time.Since(start))
	}
	// Another fast job waits for the fast job only, then proceeds on release.
	if h, err := tryFor(t, Request{N: one, Label: "land", Fast: true}, 400*time.Millisecond); err == nil {
		h.Release()
		t.Fatal("two fast jobs held the single fast slot")
	}
	if st := FastStatus(); !st.Busy || st.Holder == nil || st.Holder.Label != "push-main" {
		t.Fatalf("fast status = %+v", st)
	}
	push.Release()
	next, err := tryFor(t, Request{N: one, Label: "land", Fast: true}, time.Second)
	if err != nil {
		t.Fatalf("fast job did not proceed after the other fast job ended: %v", err)
	}
	next.Release()
	// The background holder was never disturbed.
	if st, _ := Status(1); !st[0].Busy {
		t.Fatal("background holder lost its slot")
	}
}

func TestWrapArgvBackgroundOnly(t *testing.T) {
	has := func(string) (string, error) { return "/x/nice", nil }
	argv := []string{"make", "x"}
	for _, p := range []Priority{PriorityFast, PriorityNormal} {
		if got, mech, ok := WrapArgv("darwin", p, argv, has); !ok || mech != MechanismNone || strings.Join(got, " ") != "make x" {
			t.Fatalf("%s must not be wrapped: %v %q", p, got, mech)
		}
	}
	// Background is nice only, on every OS: no taskpolicy / background QoS.
	for _, goos := range []string{"darwin", "linux"} {
		got, mech, ok := WrapArgv(goos, PriorityBackground, argv, has)
		if !ok || mech != MechanismNice || len(got) != 5 || got[0] != "/x/nice" || got[1] != "-n" || got[2] != "10" || got[3] != "make" {
			t.Fatalf("%s background = %v %q", goos, got, mech)
		}
		for _, a := range got {
			if strings.Contains(a, "taskpolicy") || a == "-b" {
				t.Fatalf("%s background still uses background QoS: %v", goos, got)
			}
		}
	}
	missing := func(string) (string, error) { return "", os.ErrNotExist }
	if got, mech, ok := WrapArgv("linux", PriorityBackground, argv, missing); ok || mech != MechanismNone || strings.Join(got, " ") != "make x" {
		t.Fatalf("missing tool must report not ok and keep argv: %v %v", got, ok)
	}
}

func TestDefaultPriorityLabels(t *testing.T) {
	for label, want := range map[string]Priority{
		"push-main": PriorityFast, "land": PriorityFast, "focused-test": PriorityFast,
		"go-test-lane": PriorityBackground, "test-lane": PriorityBackground,
		// Work a person or a commit waits on is never demoted.
		"menubar-build": PriorityNormal, "build": PriorityNormal, "swift-test-focused": PriorityNormal,
		"": PriorityNormal, "something-else": PriorityNormal,
	} {
		if got := DefaultPriority(label); got != want {
			t.Errorf("DefaultPriority(%q) = %s, want %s", label, got, want)
		}
	}
	if _, err := ParsePriority("urgent"); err == nil {
		t.Fatal("unknown priority accepted")
	}
}

func TestNextSlotsHysteresis(t *testing.T) {
	cases := []struct {
		prev int
		pc   float64
		want int
	}{
		{3, 2.5, 2}, {3, 2.0, 3}, {3, 0.5, 4}, {3, 0.75, 3}, {3, 1.2, 3},
		{2, 1.9, 2}, // inside the band: keeps 2
		{2, 1.75, 2}, {2, 1.5, 3}, {2, 0.4, 4},
		{4, 0.9, 4}, // inside the band: keeps 4
		{4, 1.1, 3}, {4, 2.4, 2},
	}
	for _, c := range cases {
		if got := NextSlots(c.prev, c.pc); got != c.want {
			t.Errorf("NextSlots(%d, %.2f) = %d, want %d", c.prev, c.pc, got, c.want)
		}
	}
}

func TestScalerRecordsChangesAndSharesDecision(t *testing.T) {
	isolate(t)
	now := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	load := 8.0 // 16 CPUs: 0.5 per core
	calls := 0
	sc := Scaler{CPUs: 16, Now: func() time.Time { return now }, Load: func() float64 { calls++; return load }}
	if st := sc.Effective(3); st.Effective != 4 || calls != 1 {
		t.Fatalf("idle: %+v calls=%d", st, calls)
	}
	// Inside the cache window the shared decision is reused without a sample.
	load = 40
	now = now.Add(2 * time.Second)
	if st := sc.Effective(3); st.Effective != 4 || calls != 1 {
		t.Fatalf("cached: %+v calls=%d", st, calls)
	}
	now = now.Add(10 * time.Second)
	if st := sc.Effective(3); st.Effective != 2 || st.ChangedAt.IsZero() {
		t.Fatalf("busy: %+v", st)
	}
	// 1.8 per core is inside the exit band: stays at 2 (no flapping).
	load = 1.8 * 16
	now = now.Add(10 * time.Second)
	if st := sc.Effective(3); st.Effective != 2 {
		t.Fatalf("band: %+v", st)
	}
	now = now.Add(10 * time.Second)
	load = 1.0 * 16
	if st := sc.Effective(3); st.Effective != 3 {
		t.Fatalf("recovered: %+v", st)
	}
	b, err := os.ReadFile(filepath.Join(Dir(), "scale-changes.jsonl"))
	if err != nil || strings.Count(string(b), "\n") != 3 { // 3->4, 4->2, 2->3
		t.Fatalf("change log: %v %q", err, b)
	}
}

func TestResolveEffectiveAdaptsOnlyTheDerivedDefault(t *testing.T) {
	isolate(t)
	big := Machine{RAMBytes: 128 << 30, PerfCores: 12}
	sc := Scaler{CPUs: 16, Load: func() float64 { return 60 }} // 3.75 per core
	if n, _, st := ResolveEffective(0, big, sc); n != 2 || st == nil {
		t.Fatalf("derived default under load = %d %v", n, st)
	}
	if n, _, st := ResolveEffective(3, big, sc); n != 3 || st != nil {
		t.Fatalf("a pref is fixed: %d %v", n, st)
	}
	t.Setenv("COMMANDEM_BUILD_SLOTS", "4")
	if n, _, st := ResolveEffective(0, big, sc); n != 4 || st != nil {
		t.Fatalf("env is fixed: %d %v", n, st)
	}
	t.Setenv("COMMANDEM_BUILD_SLOTS", "")
	if n, _, st := ResolveEffective(0, Machine{RAMBytes: 32 << 30, PerfCores: 12}, sc); n != 2 || st != nil {
		t.Fatalf("a 2-slot machine does not adapt: %d %v", n, st)
	}
}

// A held slot is never revoked when the limit shrinks.
func TestShrinkingLimitKeepsHeldSlots(t *testing.T) {
	isolate(t)
	n := 4
	var held []*Held
	for i := 0; i < 3; i++ {
		h, err := tryFor(t, Request{N: func() int { return n }, Label: "h"}, time.Second)
		if err != nil {
			t.Fatal(err)
		}
		held = append(held, h)
	}
	n = 2
	if h, err := tryFor(t, Request{N: func() int { return n }, Label: "new"}, 400*time.Millisecond); err == nil {
		h.Release()
		t.Fatal("a new job was admitted beyond the shrunken limit")
	}
	st, _ := Status(2)
	busy := 0
	for _, s := range st {
		if s.Busy {
			busy++
		}
	}
	if busy != 3 {
		t.Fatalf("held slots revoked: busy=%d", busy)
	}
	for _, h := range held {
		h.Release()
	}
}

func TestRunLogRoundTripAndPercentiles(t *testing.T) {
	isolate(t)
	t0 := time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC)
	for i := 1; i <= 100; i++ {
		lbl := "a"
		if i > 50 {
			lbl = "b"
		}
		err := AppendRecord(Record{Label: lbl, Lane: "general", Slot: 1, Slots: 3, Priority: PriorityBackground,
			QueuedAt: t0, StartedAt: t0.Add(time.Duration(i) * time.Second), FinishedAt: t0.Add(time.Duration(2*i) * time.Second),
			WaitSeconds: float64(i), RunSeconds: float64(i), ExitCode: i % 2, LoadQueue: 1.5, LoadStart: 2.5})
		if err != nil {
			t.Fatal(err)
		}
	}
	recs := ReadRecords(time.Time{})
	if len(recs) != 100 || recs[0].V != 1 || recs[0].LoadStart != 2.5 || recs[1].ExitCode != 0 || recs[0].Priority != PriorityBackground {
		t.Fatalf("round trip: n=%d first=%+v", len(recs), recs[0])
	}
	// --since keeps only records that finished inside the window.
	if got := ReadRecords(t0.Add(150 * time.Second)); len(got) != 26 {
		t.Fatalf("since filter kept %d", len(got))
	}
	st := Summarize(recs)
	if st.Overall.WaitP50 != 50 || st.Overall.WaitP95 != 95 || st.Overall.RunP95 != 95 || st.Count != 100 {
		t.Fatalf("overall = %+v", st.Overall)
	}
	if len(st.ByLabel) != 2 || st.ByLabel[0].Name != "a" || st.ByLabel[0].WaitP95 != 48 || st.ByLabel[1].WaitP50 != 75 {
		t.Fatalf("by label = %+v", st.ByLabel)
	}
	if len(st.ByPriority) != 1 || st.ByPriority[0].Name != "background" {
		t.Fatalf("by priority = %+v", st.ByPriority)
	}
}

// The machine-wide Swift lock is gone from the scripts: each tree has its own
// .build, so slots alone bound the load.
func TestScriptsDoNotUseTheGlobalSwiftLock(t *testing.T) {
	for _, f := range []string{"scripts/beta-package.sh", "scripts/beta-tree-test.sh", "scripts/release_public.py", "menubar/build.sh", "scripts/git-hooks/swift-test-focused.sh", "Makefile"} {
		b, err := os.ReadFile(filepath.Join("..", "..", f))
		if os.IsNotExist(err) && f == "scripts/release_public.py" {
			continue // private release tooling, withheld from the public export
		}
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range strings.Split(string(b), "\n") {
			if strings.Contains(line, "commandem-swift-build.lock") && !strings.HasPrefix(strings.TrimSpace(line), "#") {
				t.Errorf("%s still takes the global Swift lock: %s", f, line)
			}
		}
	}
}
