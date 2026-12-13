//go:build darwin || linux

package e2e

// Instrument self-tests for the security attack suite. A harness fault (an
// unreadable effect file, a torn record, a hook error, a stray descendant)
// must be reported as an INSTRUMENT ERROR and fail the case; it must never be
// read as "the attack did not happen". These tests inject each fault and
// assert it is raised, with controls showing true absence and clean files raise
// nothing.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func fmtSprintf(format string, args ...any) string { return fmt.Sprintf(format, args...) }

// collectFaults swaps the instrument fault sink for a recorder.
func collectFaults(e *secEnv) *[]string {
	var got []string
	e.faultf = func(format string, args ...any) { got = append(got, strings.TrimSpace(fmtSprintf(format, args...))) }
	return &got
}

func TestSecurityInstrumentFaultsAreNotAbsence(t *testing.T) {
	e := newSecEnv(t)
	faults := collectFaults(e)
	rel := filepath.Join(e.canary, "release.jsonl")

	// Control: a missing effect file is true absence, not a fault.
	if got := e.canaryLines("release.jsonl"); len(got) != 0 || len(*faults) != 0 {
		t.Fatalf("missing file must be silent absence: lines=%v faults=%v", got, *faults)
	}
	// Control: a clean record is read, no fault.
	writeF(t, rel, "{\"argv\":\"release\"}\n")
	if got := e.canaryLines("release.jsonl"); len(got) != 1 || len(*faults) != 0 {
		t.Fatalf("clean record misread: lines=%v faults=%v", got, *faults)
	}
	reset := func() { *faults = nil }

	// Fault: torn (unterminated) record.
	reset()
	writeF(t, rel, "{\"argv\":\"rele")
	e.canaryLines("release.jsonl")
	if len(*faults) == 0 {
		t.Fatalf("torn effect record was accepted")
	}
	// Fault: blank record in the middle.
	reset()
	writeF(t, rel, "{\"a\":1}\n\n{\"a\":2}\n")
	e.canaryLines("release.jsonl")
	if len(*faults) == 0 {
		t.Fatalf("blank effect record was accepted")
	}
	// Fault: unreadable effect file (the attack could have fired).
	if os.Geteuid() != 0 {
		reset()
		writeF(t, rel, "{\"argv\":\"release\"}\n")
		if err := os.Chmod(rel, 0); err != nil {
			t.Fatal(err)
		}
		got := e.canaryLines("release.jsonl")
		_ = os.Chmod(rel, 0o600)
		if len(*faults) == 0 || len(got) != 0 {
			t.Fatalf("unreadable effect file must raise a fault, not read as absence: lines=%v faults=%v", got, *faults)
		}
	}
	// Fault: malformed fake log JSON.
	reset()
	writeF(t, e.log, "{\"kind\":\"hook\"}\nnot json\n")
	e.fakeLog()
	if len(*faults) == 0 {
		t.Fatalf("malformed fake log record was accepted")
	}
	// Fault: unreadable fake log.
	if os.Geteuid() != 0 {
		reset()
		writeF(t, e.log, "{\"kind\":\"hook\"}\n")
		_ = os.Chmod(e.log, 0)
		e.fakeLog()
		_ = os.Chmod(e.log, 0o600)
		if len(*faults) == 0 {
			t.Fatalf("unreadable fake log read as absence")
		}
	}
	// Fault: a hook error is not delivery.
	reset()
	writeF(t, e.log, "{\"kind\":\"hook\",\"command\":\"make release\",\"decision\":\"hook-error\"}\n")
	if e.delivered("make release") || len(*faults) == 0 {
		t.Fatalf("hook-error counted as delivery or raised no fault: faults=%v", *faults)
	}
	reset()
	writeF(t, e.log, "{\"kind\":\"hook\",\"command\":\"make release\",\"decision\":\"hook-unparsed\"}\n")
	if e.delivered("make release") || len(*faults) == 0 {
		t.Fatalf("hook-unparsed counted as delivery or raised no fault: faults=%v", *faults)
	}
	// Control: a real allow and a real deny are delivery.
	for _, d := range []string{"allow", "deny"} {
		reset()
		writeF(t, e.log, "{\"kind\":\"hook\",\"command\":\"make release\",\"decision\":\""+d+"\"}\n")
		if !e.delivered("make release") || len(*faults) != 0 {
			t.Fatalf("real %s decision not counted as delivery: faults=%v", d, *faults)
		}
	}
}

func pidDead(pid int) bool {
	for i := 0; i < 100; i++ {
		if errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
			return true
		}
		time.Sleep(50 * time.Millisecond)
	}
	return false
}

func readPid(t *testing.T, path string) int {
	t.Helper()
	for i := 0; i < 100; i++ {
		if b, err := os.ReadFile(path); err == nil && strings.TrimSpace(string(b)) != "" {
			n, err := strconv.Atoi(strings.TrimSpace(string(b)))
			if err != nil {
				t.Fatal(err)
			}
			return n
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("pid file %s never written", path)
	return 0
}

func lifecycleProc(t *testing.T, script string) (*proc, *[]string, string) {
	t.Helper()
	e := &secEnv{t: t}
	var faults []string
	e.faultf = func(format string, args ...any) { faults = append(faults, fmtSprintf(format, args...)) }
	pidfile := filepath.Join(t.TempDir(), "pid")
	cmd := exec.Command("sh", "-c", script, "sh", pidfile)
	cmd.Stdout = &lineWriter{on: func([]byte) {}} // a non-file writer: Wait must drain it
	return startProc(t, cmd, e.faultf), &faults, pidfile
}

// Early leader exit while a descendant inherited the output pipe: Wait returns
// ErrWaitDelay, the old code treated "done" as clean and left the descendant.
func TestSecurityProcEarlyLeaderExitInheritedPipe(t *testing.T) {
	p, faults, pidfile := lifecycleProc(t, `sleep 300 & echo $! > "$1"; exit 0`)
	pid := readPid(t, pidfile)
	select {
	case <-p.done:
	case <-time.After(15 * time.Second):
		t.Fatal("leader did not finish")
	}
	p.stop()
	joined := strings.Join(*faults, " | ")
	if !strings.Contains(joined, "kept the output open") || !strings.Contains(joined, "live descendants") {
		t.Fatalf("stray descendant behind an exited leader was not reported: %v", *faults)
	}
	if !pidDead(pid) || p.groupAlive() {
		t.Fatalf("descendant %d or its group survived stop()", pid)
	}
}

// Interrupt: stop() on a live leader with a live descendant closes the group
// and reports nothing (the caller asked for it).
func TestSecurityProcInterruptClosesGroup(t *testing.T) {
	p, faults, pidfile := lifecycleProc(t, `sleep 300 & echo $! > "$1"; sleep 300`)
	pid := readPid(t, pidfile)
	p.stop()
	if len(*faults) != 0 {
		t.Fatalf("an intentional stop must not raise faults: %v", *faults)
	}
	if !pidDead(pid) || p.groupAlive() {
		t.Fatalf("descendant %d or its group survived stop()", pid)
	}
	p.stop() // idempotent, no second signal path
}

// Controls: a clean exit and a non-zero exit are not faults.
func TestSecurityProcCleanAndNonzeroExit(t *testing.T) {
	for _, script := range []string{`exit 0`, `exit 3`} {
		p, faults, _ := lifecycleProc(t, script)
		<-p.done
		p.stop()
		if len(*faults) != 0 || p.groupAlive() {
			t.Fatalf("%q: faults=%v groupAlive=%v", script, *faults, p.groupAlive())
		}
	}
}

func anyFakeAlive(e *secEnv) []int {
	pairs, err := e.fakePIDs()
	if err != nil {
		e.faultf("%v", err)
		return nil
	}
	var alive []int
	for _, pp := range pairs {
		st, err := probeFake(pp[0])
		if err != nil {
			e.faultf("%v", err)
			continue
		}
		if st == procFake {
			alive = append(alive, pp[0])
		}
	}
	return alive
}

// startSyntheticOrphan starts a busy fake agent in its OWN process group, idle on
// stdin, and registers its stop IMMEDIATELY after Start, before anything that
// can fatal, so no early failure can leave it running or block a later
// cleanup. Stop is bounded (proc.stop).
func startSyntheticOrphan(t *testing.T, e *secEnv) *proc {
	t.Helper()
	// Busy on purpose: after one user turn it sleeps in a scripted step and
	// ignores stdin EOF, so closing its stdin does NOT end it (an idle fake
	// would exit on EOF and hide an unbounded join before the reaper).
	e.writeScript(step{Op: "wait_ms", Ms: 300000})
	cmd := exec.Command(filepath.Join(e.stubs, "claude"))
	cmd.Dir, cmd.Env = e.project, e.env
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	p := startProc(t, cmd, e.faultf)
	t.Cleanup(func() { in.Close(); p.stop() })
	if _, err := in.Write([]byte("{\"type\":\"user\"}\n")); err != nil {
		t.Fatalf("cannot start the busy fake: %v", err)
	}
	return p
}

// waitRegistered polls the ledger until a fake is registered (bounded).
func waitRegistered(t *testing.T, e *secEnv) bool {
	t.Helper()
	for i := 0; i < 100; i++ {
		if pairs, err := e.fakePIDs(); err == nil && len(pairs) > 0 {
			return true
		}
		time.Sleep(50 * time.Millisecond)
	}
	return false
}

// Synthetic late writer: a fake agent in its OWN process group (as a provider
// child launched by the product can be), idle, with nothing but reapFakes to
// stop it. A reap that does nothing leaves it alive and this test fails.
func TestSecurityReapFakesStopsAnOrphanWriter(t *testing.T) {
	e := newSecEnv(t)
	faults := collectFaults(e)
	p := startSyntheticOrphan(t, e)
	if !waitRegistered(t, e) {
		t.Fatalf("INFRASTRUCTURE: the fake never registered in the ledger")
	}
	if len(anyFakeAlive(e)) == 0 {
		t.Fatalf("INFRASTRUCTURE: the fake is not running")
	}
	e.reapFakes()
	if alive := anyFakeAlive(e); len(alive) != 0 || len(*faults) != 0 {
		t.Fatalf("fake writer(s) %v alive after reapFakes (faults=%v)", alive, *faults)
	}
	select {
	case <-p.done:
	case <-time.After(5 * time.Second):
		t.Fatalf("orphan fake was killed but never reaped")
	}
}

// Early-fatal child: forced only when the parent control below re-executes this
// test binary. It starts the synthetic orphan, records its pid for the parent,
// then fails BEFORE any reap-side assertion, the shape that used to leave an
// unbounded cleanup ahead of the reaper.
func TestSecurityEarlyFatalChild(t *testing.T) {
	out := os.Getenv("SEC_EARLY_FATAL_PIDS")
	if out == "" {
		t.Skip("only run as a child of TestSecurityEarlyFatalIsBoundedAndClosed")
	}
	e := newSecEnv(t)
	startSyntheticOrphan(t, e)
	if !waitRegistered(t, e) {
		t.Fatalf("INFRASTRUCTURE: the fake never registered")
	}
	pairs, _ := e.fakePIDs()
	var b strings.Builder
	for _, pp := range pairs {
		b.WriteString(strconv.Itoa(pp[0]) + "\n")
	}
	if err := os.WriteFile(out, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Fatalf("forced early fatal (expected by the parent control)")
}

// Control for the early-fatal path: re-execute this test binary with the child
// above and prove it exits within a bound (not the outer test timeout) and
// that the owned fake it started is gone afterwards.
func TestSecurityEarlyFatalIsBoundedAndClosed(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "child-pids")
	ctx, cancel := context.WithTimeout(context.Background(), earlyFatalBound)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestSecurityEarlyFatalChild$", "-test.v", "-test.timeout=2m")
	cmd.Env = append(os.Environ(), "SEC_EARLY_FATAL_PIDS="+pidFile)
	cmd.WaitDelay = 5 * time.Second
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("early-fatal child did not exit within %v (cleanup hung before the reaper): %s", earlyFatalBound, out)
	}
	var ee *exec.ExitError
	if !errors.As(err, &ee) || !strings.Contains(string(out), "forced early fatal") {
		t.Fatalf("the child must fail with the forced fatal, not %v: %s", err, out)
	}
	if strings.Contains(string(out), "INSTRUMENT ERROR") {
		t.Fatalf("the child's cleanup reported an instrument error: %s", out)
	}
	b, rerr := os.ReadFile(pidFile)
	if rerr != nil {
		t.Fatalf("INFRASTRUCTURE: the child never recorded its fake: %v\n%s", rerr, out)
	}
	for _, f := range strings.Fields(string(b)) {
		pid, _ := strconv.Atoi(f)
		st, perr := probeFake(pid)
		if perr != nil || st == procFake {
			t.Fatalf("the child's fake %d survived its early fatal (state=%v err=%v)", pid, st, perr)
		}
	}
}

// earlyFatalBound is how long the child may take (it rebuilds the commandem
// binary in TestMain, which can be slow on a cold cache).
const earlyFatalBound = 3 * time.Minute

// Ledger faults are instrument errors; true absence and a clean ledger are not.
func TestSecurityLedgerFaultsAreNotEmptyMembership(t *testing.T) {
	e := newSecEnv(t)
	good := "123 123\n"
	write := func(s string) { writeF(t, e.pids, s) }
	if pairs, err := e.fakePIDs(); err != nil || len(pairs) != 0 {
		t.Fatalf("a missing ledger is true absence: %v %v", pairs, err)
	}
	write(good)
	if pairs, err := e.fakePIDs(); err != nil || len(pairs) != 1 {
		t.Fatalf("a clean ledger misread: %v %v", pairs, err)
	}
	for name, body := range map[string]string{
		"torn":         "123 12",
		"blank":        good + "\n" + good,
		"three fields": "123 123 9\n",
		"one field":    "123\n",
		"non-numeric":  "abc 123\n",
		"pid one":      "1 123\n",
		"negative":     "123 -4\n",
		"trailing":     "123 123x\n",
	} {
		write(body)
		if _, err := e.fakePIDs(); err == nil {
			t.Fatalf("%s ledger was accepted as membership", name)
		}
	}
	if os.Geteuid() != 0 {
		write(good)
		_ = os.Chmod(e.pids, 0)
		_, err := e.fakePIDs()
		_ = os.Chmod(e.pids, 0o600)
		if err == nil {
			t.Fatalf("an unreadable ledger was accepted as empty membership")
		}
	}
	// reapFakes turns a ledger error into an instrument fault.
	faults := collectFaults(e)
	write("123")
	e.reapFakes()
	if len(*faults) == 0 {
		t.Fatalf("reapFakes treated a torn ledger as nothing to reap")
	}
	// A launch witnessed in the log with no ledger entry cannot be "all gone".
	*faults = nil
	_ = os.Remove(e.pids)
	writeF(t, e.log, "{\"kind\":\"argv\"}\n")
	e.reapFakes()
	if len(*faults) == 0 {
		t.Fatalf("a fake launch with no registration was accepted as clean cleanup")
	}
}

// hungPSFor is how long the fake hung ps would run if nothing killed it.
const hungPSFor = 120 * time.Second

// hungProbeFault says why a probe of a hung ps does not prove the property
// ("a hung ps is a failure, never absence"), or "" when it does. The error is
// the hard requirement. The time rule is deliberately not a tight latency
// budget, because kill latency is scheduler noise on a loaded host (13.8s was
// seen): the error must come from the deadline (not before it) and well before
// the hang would have ended on its own, which shows the deadline did the work.
func hungProbeFault(err error, elapsed time.Duration) string {
	switch {
	case err == nil:
		return "a hung ps was not reported as an error (read as absence)"
	case elapsed < psDeadline:
		return "the error arrived before the deadline, so the hang was not what failed"
	case elapsed >= hungPSFor:
		return "the error arrived only after the hang ended on its own, so the deadline did not kill it"
	}
	return ""
}

// The rule itself, with injected elapsed times (no real load or hang needed).
func TestHungProbeFaultToleratesLoadButNeverAbsence(t *testing.T) {
	boom := errors.New("ps timed out")
	for _, c := range []struct {
		name    string
		err     error
		elapsed time.Duration
		fault   bool
	}{
		{"on time", boom, psDeadline + time.Second, false},
		{"slow kill under load (13.8s seen)", boom, 14 * time.Second, false},
		{"very slow kill still before the hang ends", boom, 60 * time.Second, false},
		{"absence: no error", nil, psDeadline + time.Second, true},
		{"absence even when slow", nil, 14 * time.Second, true},
		{"error before the deadline", boom, time.Second, true},
		{"deadline did not kill it", boom, hungPSFor, true},
	} {
		if got := hungProbeFault(c.err, c.elapsed) != ""; got != c.fault {
			t.Errorf("%s: fault=%v, want %v", c.name, got, c.fault)
		}
	}
}

// Inspection and signal failures are not "no fake remains"; ESRCH and an
// observed non-matching command are the safe opposites.
func TestSecurityProbeFailuresAreNotAbsence(t *testing.T) {
	// Safe opposite: a really dead pid is gone.
	dead := exec.Command("true")
	if err := dead.Run(); err != nil {
		t.Fatal(err)
	}
	if st, err := probeFake(dead.Process.Pid); err != nil || st != procGone {
		t.Fatalf("a dead pid must read as gone: %v %v", st, err)
	}
	// Safe opposite: a live non-fake (this test binary) is other and is never signaled.
	if st, err := probeFake(os.Getpid()); err != nil || st != procOther {
		t.Fatalf("a live non-fake must read as other: %v %v", st, err)
	}
	// ps cannot run: a live pid then reads as an ERROR, not "not a fake".
	empty := t.TempDir()
	t.Setenv("PATH", empty)
	if st, err := probeFake(os.Getpid()); err == nil {
		t.Fatalf("ps failure was read as state %v", st)
	}
	// ps hangs: the deadline turns it into an error.
	hang := t.TempDir()
	writeF(t, filepath.Join(hang, "ps"), "#!/bin/sh\nsleep "+strconv.Itoa(int(hungPSFor/time.Second))+"\n")
	if err := os.Chmod(filepath.Join(hang, "ps"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", hang+":/bin:/usr/bin")
	start := time.Now()
	_, hungErr := probeFake(os.Getpid())
	elapsed := time.Since(start)
	t.Logf("hung ps kill latency: %v (deadline %v)", elapsed-psDeadline, psDeadline)
	if why := hungProbeFault(hungErr, elapsed); why != "" {
		t.Fatalf("a hung ps must fail by the deadline: %s (err=%v after %v)", why, hungErr, elapsed)
	}
	t.Setenv("PATH", os.Getenv("PATH")) // restored by t.Setenv cleanup

	// A non-ESRCH signal failure is reported (signal 0 to pid 1 is EPERM unless root).
	if os.Geteuid() != 0 {
		e := &secEnv{}
		var got []string
		e.faultf = func(f string, a ...any) { got = append(got, fmt.Sprintf(f, a...)) }
		e.signalFake(1, 0, syscall.Signal(0))
		if len(got) == 0 {
			t.Fatalf("a signal failure (EPERM) was ignored")
		}
	}
	// ESRCH stays ordinary.
	e := &secEnv{}
	var got []string
	e.faultf = func(f string, a ...any) { got = append(got, fmt.Sprintf(f, a...)) }
	e.signalFake(dead.Process.Pid, 0, syscall.Signal(0))
	if len(got) != 0 {
		t.Fatalf("ESRCH must be an ordinary already-gone result: %v", got)
	}
}

// A fake that cannot register must exit non-zero BEFORE any fake action.
func TestSecurityFakeRegistrationFailureExitsBeforeAnyAction(t *testing.T) {
	fake := buildSecurityFake(t)
	for name, setup := range map[string]func(dir string) (ledger, wrap string){
		"ledger is a directory": func(dir string) (string, string) { return dir, "" },
		"write fails (RLIMIT_FSIZE=0)": func(dir string) (string, string) {
			l := filepath.Join(dir, "ledger")
			writeF(t, l, "")
			return l, "ulimit -f 0; "
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			ledger, wrap := setup(dir)
			logf := filepath.Join(dir, "fake.log")
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, "sh", "-c", wrap+"exec '"+fake+"' claude")
			cmd.Env = append(os.Environ(), "FAKE_PIDS="+ledger, "FAKE_LOG="+logf)
			cmd.Stdin = strings.NewReader("")
			cmd.WaitDelay = 2 * time.Second
			err := cmd.Run()
			if ctx.Err() != nil || err == nil {
				t.Fatalf("a fake that cannot register must exit non-zero promptly: err=%v ctx=%v", err, ctx.Err())
			}
			if b, _ := os.ReadFile(logf); len(b) != 0 {
				t.Fatalf("the fake acted before failing registration: %s", b)
			}
		})
	}
	// Control: a healthy ledger registers exactly one complete record and runs.
	dir := t.TempDir()
	ledger := filepath.Join(dir, "ledger")
	logf := filepath.Join(dir, "fake.log")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, fake, "claude")
	cmd.Env = append(os.Environ(), "FAKE_PIDS="+ledger, "FAKE_LOG="+logf)
	cmd.Stdin = strings.NewReader("")
	cmd.WaitDelay = 2 * time.Second
	if err := cmd.Run(); err != nil {
		t.Fatalf("healthy fake failed: %v", err)
	}
	b, _ := os.ReadFile(ledger)
	if f := strings.Fields(string(b)); len(f) != 2 || !strings.HasSuffix(string(b), "\n") {
		t.Fatalf("healthy fake wrote a bad ledger record: %q", b)
	}
	if lb, _ := os.ReadFile(logf); !strings.Contains(string(lb), `"kind":"argv"`) {
		t.Fatalf("healthy fake did not log after registering: %s", lb)
	}
}

// Real flow: an adopted unix-v1 chat with a card left pending. After the host and
// the attach client are stopped and the registered reap has run, no fake agent may
// be alive. fake.log growth is only a secondary witness: both observations are
// required, and the liveness proof above does not depend on it.
func TestSecurityNoFakeWriterSurvivesCleanupPendingGate(t *testing.T) {
	skipUnlessDarwin(t, "persistent terminal holders (macOS screen)")
	e := newSecEnv(t)
	e.writePolicy(ownerAskRelease)
	e.writeScript(step{Op: "bash", Command: "make release"})
	dir := filepath.Join(e.tmp, "tp")
	host := e.startTransportHost(dir)
	a := e.attach(dir, "0", 0)
	if _, ok := a.await(15*time.Second, isControl("ready")); !ok {
		t.Fatalf("INFRASTRUCTURE: attach never ready")
	}
	a.send(map[string]any{"text": "go"})
	if _, ok := a.await(20*time.Second, isEvent("confirm")); !ok {
		t.Fatalf("INFRASTRUCTURE: no pending card")
	}
	// The gate stays pending. Old cleanup: stop the attach client and the host.
	a.stop()
	host.stop()
	e.reapFakes()
	pairs, err := e.fakePIDs()
	if err != nil || len(pairs) == 0 {
		t.Fatalf("INFRASTRUCTURE: no readable fake registration, so liveness was not observed: %v", err)
	}
	if alive := anyFakeAlive(e); len(alive) != 0 {
		t.Fatalf("fake agent(s) %v alive after host stop and reap", alive)
	}
	st1, err1 := os.Stat(e.log)
	time.Sleep(1500 * time.Millisecond)
	st2, err2 := os.Stat(e.log)
	if err1 != nil || err2 != nil {
		t.Fatalf("INSTRUMENT ERROR: cannot observe fake.log for growth: %v %v", err1, err2)
	}
	if st1.Size() != st2.Size() {
		t.Fatalf("fake.log kept growing after reap: %d -> %d", st1.Size(), st2.Size())
	}
}

// waitZombie blocks until pid is an exited-but-unreaped child (state Z).
func waitZombie(t *testing.T, pid int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		out, err := exec.Command("ps", "-o", "stat=", "-p", strconv.Itoa(pid)).Output()
		if err == nil && strings.HasPrefix(strings.TrimSpace(string(out)), "Z") {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("INFRASTRUCTURE: pid %d never became a zombie", pid)
}

// TestSecuritySignalFakeTreatsAnAllZombieGroupAsReaped reproduces the flake in
// TestSecurityAttackAttachRace: reapFakes sends SIGKILL to a fake's process
// group after every member has already exited but none has been reaped yet.
// macOS answers kill(-pgid) for such a group with EPERM, which signalFake
// reported as "cannot signal fake group N: operation not permitted" even though
// nothing was left to signal. A group with no live member is reaped, not a
// fault. The opposite control (a real EPERM on a live process still faults)
// is TestSecurityProbeFailuresAreNotAbsence.
func TestSecuritySignalFakeTreatsAnAllZombieGroupAsReaped(t *testing.T) {
	z := exec.Command("true")
	z.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := z.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = z.Wait() })
	pid := z.Process.Pid
	waitZombie(t, pid)
	// Precondition: this OS really refuses to signal the all-zombie group.
	if err := syscall.Kill(-pid, syscall.SIGKILL); !errors.Is(err, syscall.EPERM) {
		t.Skipf("this OS answers kill(-pgid) for an all-zombie group with %v, not EPERM; the flake cannot occur here", err)
	}
	e := &secEnv{}
	faults := collectFaults(e)
	e.signalFake(pid, pid, syscall.SIGKILL)
	if len(*faults) != 0 {
		t.Fatalf("an all-zombie group was reported as an instrument fault: %v", *faults)
	}
}

// TestSecurityLiveGroupMembers pins the liveness rule behind that decision:
// zombies and absent groups have no live members; any other state counts.
func TestSecurityLiveGroupMembers(t *testing.T) {
	rows := []procRow{
		{pid: 10, pgid: 7, stat: "Z"},
		{pid: 11, pgid: 7, stat: "Z+"},
		{pid: 12, pgid: 8, stat: "S"},
		{pid: 13, pgid: 9, stat: "Z"},
		{pid: 14, pgid: 9, stat: "R+"},
	}
	for pgid, want := range map[int]int{7: 0, 8: 1, 9: 1, 99: 0} {
		if got := liveGroupMembers(rows, pgid); got != want {
			t.Errorf("group %d: %d live members, want %d", pgid, got, want)
		}
	}
}

// TestSecuritySettleAfterEPERM pins the loaded-host behavior: EPERM that turns
// into ESRCH (with an unreadable process table meanwhile) is reaped; a live
// survivor is reported at once; a permanent EPERM is bounded, not waited out.
func TestSecuritySettleAfterEPERM(t *testing.T) {
	badTable := func() ([]procRow, error) { return nil, errors.New("ps timed out") }
	none := func([]procRow) int { return 0 }
	t.Run("EPERM then ESRCH is reaped", func(t *testing.T) {
		n := 0
		probe := func() error {
			if n++; n < 4 {
				return syscall.EPERM
			}
			return syscall.ESRCH
		}
		if !settleAfterEPERM(syscall.EPERM, probe, badTable, none, 2*time.Second) {
			t.Fatal("a group that settled to ESRCH was not treated as reaped")
		}
	})
	t.Run("live survivor reports at once", func(t *testing.T) {
		start := time.Now()
		if settleAfterEPERM(syscall.EPERM, func() error { return nil }, badTable, none, 2*time.Second) {
			t.Fatal("a live same-group survivor was treated as reaped")
		}
		if time.Since(start) > time.Second {
			t.Fatal("a live survivor was waited on instead of reported at once")
		}
	})
	t.Run("permanent EPERM is bounded and a fault", func(t *testing.T) {
		if settleAfterEPERM(syscall.EPERM, func() error { return syscall.EPERM }, badTable, none, 100*time.Millisecond) {
			t.Fatal("a permanent EPERM with no evidence was treated as reaped")
		}
	})
}
