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

func TestLegacyPollingProcessHelper(t *testing.T) {
	if os.Getenv("LEGACY_SLOT_HELPER") != "1" {
		return
	}
	// This is the old admission operation, deliberately without a queue.
	h, e := tryAcquire(1, Holder{PID: os.Getpid(), Label: "legacy-newcomer"})
	if e != nil || h == nil {
		t.Fatalf("legacy free-slot admission: %v", e)
	}
	h.Release()
}

func TestLegacyPollingCanRepeatedlyBypassWaiter(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	h, e := Acquire(context.Background(), 1, "initial", "test", nil)
	if e != nil {
		t.Fatal(e)
	}
	defer h.Release()
	dir := t.TempDir()
	ready := filepath.Join(dir, "ready")
	got := filepath.Join(dir, "got")
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	old := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestSlotProcessHelper$")
	old.Env = append(os.Environ(), "SLOT_TEST_HELPER=1", "SLOT_READY="+ready, "SLOT_ACQUIRED="+got)
	in, e := old.StdinPipe()
	if e != nil {
		t.Fatal(e)
	}
	if e = old.Start(); e != nil {
		t.Fatal(e)
	}
	defer func() { _ = old.Process.Kill(); _ = in.Close(); _ = old.Wait() }()
	waitSlotFile(t, ready)
	if e = old.Process.Signal(syscall.SIGSTOP); e != nil {
		t.Fatal(e)
	}
	defer old.Process.Signal(syscall.SIGCONT)
	h.Release()
	for i := 0; i < 3; i++ {
		late := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestLegacyPollingProcessHelper$")
		late.Env = append(os.Environ(), "LEGACY_SLOT_HELPER=1")
		if out, e := late.CombinedOutput(); e != nil {
			t.Fatalf("newcomer %d: %v %s", i, e, out)
		}
		if _, e := os.Stat(got); !os.IsNotExist(e) {
			t.Fatal("paused waiter unexpectedly acquired")
		}
	}
	_ = old.Process.Signal(syscall.SIGCONT)
	waitSlotFile(t, got)
}
