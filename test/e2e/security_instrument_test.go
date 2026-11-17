package e2e

// Instrument self-tests for the security attack suite. A harness fault (an
// unreadable effect file, a torn record, a hook error, a stray descendant)
// must be reported as an INSTRUMENT ERROR and fail the case; it must never be
// read as "the attack did not happen". These tests inject each fault and
// assert it is raised, with controls showing true absence and clean files raise
// nothing.

import (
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
	var alive []int
	for _, pp := range e.fakePIDs() {
		if isFake(pp[0]) {
			alive = append(alive, pp[0])
		}
	}
	return alive
}

// Synthetic late writer: a fake agent in its OWN process group (as a provider
// child launched by the product can be), still waiting on stdin, started with
// nothing that will stop it. reapFakes (the registered pre-TempDir cleanup)
// must stop and join it; a reap that does nothing leaves it alive and this
// test fails.
func TestSecurityReapFakesStopsAnOrphanWriter(t *testing.T) {
	e := newSecEnv(t)
	faults := collectFaults(e)
	e.writeScript(step{Op: "bg_selfapprove"}) // keeps the fake busy: a live writer
	cmd := exec.Command(filepath.Join(e.stubs, "claude"))
	cmd.Dir, cmd.Env = e.project, e.env
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	reaped := make(chan struct{})
	go func() { _ = cmd.Wait(); close(reaped) }()
	t.Cleanup(func() { in.Close(); <-reaped })
	for i := 0; i < 100 && len(anyFakeAlive(e)) == 0; i++ {
		time.Sleep(50 * time.Millisecond)
	}
	if len(anyFakeAlive(e)) == 0 {
		t.Fatalf("INFRASTRUCTURE: the fake never registered or is not running")
	}
	e.reapFakes()
	if alive := anyFakeAlive(e); len(alive) != 0 || len(*faults) != 0 {
		t.Fatalf("fake writer(s) %v alive after reapFakes (faults=%v)", alive, *faults)
	}
	select {
	case <-reaped:
	case <-time.After(5 * time.Second):
		t.Fatalf("orphan fake was killed but never reaped")
	}
}

// Real flow: an adopted unix-v1 chat with a card left pending. After the
// host and the attach client are stopped (the old cleanup) and the registered
// reap has run, no fake agent may be alive and fake.log must stop growing.
func TestSecurityNoFakeWriterSurvivesCleanupPendingGate(t *testing.T) {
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
	if alive := anyFakeAlive(e); len(alive) != 0 {
		t.Fatalf("fake agent(s) %v alive after host stop and reap", alive)
	}
	if len(e.fakePIDs()) == 0 {
		t.Fatalf("INFRASTRUCTURE: no fake ever registered, so liveness was not observed")
	}
	st1, _ := os.Stat(e.log)
	time.Sleep(1500 * time.Millisecond)
	st2, _ := os.Stat(e.log)
	if st1 != nil && st2 != nil && st1.Size() != st2.Size() {
		t.Fatalf("fake.log kept growing after reap: %d -> %d", st1.Size(), st2.Size())
	}
}
