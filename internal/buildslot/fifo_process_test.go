//go:build !windows

package buildslot

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestSlotProcessHelper(t *testing.T) {
	if os.Getenv("SLOT_TEST_HELPER") != "1" {
		return
	}
	h, e := Acquire(context.Background(), 1, "helper", "test", func([]SlotState) { _ = os.WriteFile(os.Getenv("SLOT_READY"), []byte("waiting"), 0600) })
	if e != nil {
		t.Fatal(e)
	}
	defer h.Release()
	if e = os.WriteFile(os.Getenv("SLOT_ACQUIRED"), []byte("acquired"), 0600); e != nil {
		t.Fatal(e)
	}
	var b [1]byte
	_, _ = os.Stdin.Read(b[:])
}

// setSlotHome isolates the slot directory for this process and for the helper
// processes it spawns. Setting both variables matters: the support package
// prefers COMMANDEM_SUPPORT_DIR, and a harness that exports it (make test,
// the pre-push hook) is ignored by the parent as a stale inherited override
// but honored by a freshly started helper, which would then look at a
// different slot directory than the parent holds and never see the queue.
func setSlotHome(t *testing.T) {
	t.Helper()
	d := t.TempDir()
	t.Setenv("COMMANDEM_HOME", d)
	t.Setenv("COMMANDEM_SUPPORT_DIR", d)
}

const slotWaitCeiling = 30 * time.Second

func waitSlotFile(t *testing.T, path string) {
	t.Helper()
	// A generous ceiling with early exit: a helper process is a full test
	// binary start, which can take tens of seconds on a loaded machine.
	// Success returns at once, so the ceiling only costs time when it fails.
	deadline := time.Now().Add(slotWaitCeiling)
	for time.Now().Before(deadline) {
		if _, e := os.Stat(path); e == nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("process did not publish %s", filepath.Base(path))
}

// Pausing the oldest waiter makes the old opportunistic race deterministic:
// a later process can repeatedly steal each opening. FIFO must reserve its
// place even while that live process is temporarily descheduled.
func TestArrivalOrderWithRealProcesses(t *testing.T) {
	setSlotHome(t)
	holder, e := Acquire(context.Background(), 1, "initial", "test", nil)
	if e != nil {
		t.Fatal(e)
	}
	defer holder.Release()
	start := func(name string) (*exec.Cmd, string, string) {
		dir := t.TempDir()
		ready := filepath.Join(dir, "waiting")
		got := filepath.Join(dir, "acquired")
		c := exec.Command(os.Args[0], "-test.run=^TestSlotProcessHelper$")
		c.Env = append(os.Environ(), "SLOT_TEST_HELPER=1", "SLOT_READY="+ready, "SLOT_ACQUIRED="+got)
		in, e := c.StdinPipe()
		if e != nil {
			t.Fatal(e)
		}
		if e = c.Start(); e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() { _ = c.Process.Kill(); _ = in.Close(); _ = c.Wait() })
		return c, ready, got
	}
	old, ready, oldGot := start("old")
	waitSlotFile(t, ready)
	if e = old.Process.Signal(syscall.SIGSTOP); e != nil {
		t.Fatal(e)
	}
	defer old.Process.Signal(syscall.SIGCONT)
	holder.Release()
	late, lateReady, lateGot := start("late")
	// Old implementation acquires before ever publishing lateReady.
	deadline := time.Now().Add(slotWaitCeiling)
	for time.Now().Before(deadline) {
		if _, e := os.Stat(lateGot); e == nil {
			t.Fatal("later arrival bypassed the live oldest waiter (old scheduler starvation control)")
		}
		if _, e := os.Stat(lateReady); e == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	waitSlotFile(t, lateReady)
	_ = old.Process.Signal(syscall.SIGCONT)
	waitSlotFile(t, oldGot)
	// Killing a queued waiter must not strand its ticket.
	_ = late.Process.Kill()
	_ = old.Process.Kill()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	h, e := Acquire(ctx, 1, "after-kill", "test", nil)
	if e != nil {
		t.Fatal(e)
	}
	h.Release()
}
