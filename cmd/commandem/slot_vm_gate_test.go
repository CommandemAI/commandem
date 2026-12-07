package main

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/buildslot"
)

// Exercise the actual CLI admission followed by the shell VM gate. The shell's
// sleep is replaced with a pipe barrier: WAIT proves the held gate was reached,
// and no elapsed-time guess decides whether the Go job may start.
func TestSlotVMWaiterDoesNotBlockGo(t *testing.T) {
	if os.Getenv("COMMANDEM_TEST_VM_SLOT_HELPER") == "1" {
		sampleSlotMachine = func(context.Context) buildslot.MachineSample {
			return buildslot.MachineSample{CPUKnown: true, CPUIdle: 100, MemoryKnown: true}
		}
		os.Exit(slotRun("vm-waiter", "", []string{"bash", "-c", `
set -e
. "$COMMANDEM_TEST_VM_GUARD"
pgrep() { return 1; }
sleep() { echo VM_WAITING; read -r release; }
trap vm_gate_release EXIT
trap 'exit 143' TERM
eval "$(declare -f vm_gate_slot | sed '1s/vm_gate_slot/vm_gate_slot_original/')"
vm_gate_slot() {
  if [ "$1" = resume ]; then echo VM_RESUMING; fi
  vm_gate_slot_original "$1"
}
vm_gate_acquire fixture
echo SWIFT_BUILD
read -r finished
`}))
	}
	for _, detached := range []string{"", "1"} {
		name := "direct"
		if detached != "" {
			name = "detached-worker"
		}
		t.Run(name, func(t *testing.T) { testSlotVMWaiterDoesNotBlockGo(t, detached, "") })
		t.Run(name+"-cancel", func(t *testing.T) { testSlotVMWaiterDoesNotBlockGo(t, detached, "gate") })
		t.Run(name+"-cancel-resume", func(t *testing.T) { testSlotVMWaiterDoesNotBlockGo(t, detached, "resume") })
	}
}

func testSlotVMWaiterDoesNotBlockGo(t *testing.T, detached string, cancelAt string) {
	root := t.TempDir()
	t.Setenv(buildslot.EnvSlotSupportDir, root)
	t.Setenv("COMMANDEM_HOME", root)
	t.Setenv("COMMANDEM_SUPPORT_DIR", root)
	t.Setenv("COMMANDEM_BUILD_SLOTS", "1")
	// The fixture tests VM contention, not the real host load policy.
	t.Setenv(buildslot.EnvMaxLoad, "off")
	t.Setenv(slotHeldEnv, "")
	t.Setenv(slotDetachEnv, "")
	t.Setenv(slotDetachedEnv, detached)
	t.Setenv("COMMANDEM_VM_GATE_WAIT", "60")
	t.Setenv("VM_GATE_LOCK_DIR", root)
	guard, err := filepath.Abs("../../scripts/vm-gate-guard.sh")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_TEST_VM_GUARD", guard)
	lock := filepath.Join(root, "commandem-vm-gate-fixture.lock")
	if err := os.Mkdir(lock, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(lock, "pid"), []byte(fmt.Sprint(os.Getpid())), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestSlotVMWaiterDoesNotBlockGo$")
	cmd.Env = append(os.Environ(), "COMMANDEM_TEST_VM_SLOT_HELPER=1")
	cmd.Stderr = os.Stderr
	input, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	output, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	waited := false
	defer func() {
		// Also unblock the gate on a failed assertion; never leave a shell behind.
		_ = os.RemoveAll(lock)
		_, _ = fmt.Fprintln(input, "release\nfinished")
		_ = input.Close()
		if !waited {
			if err := cmd.Wait(); err != nil {
				t.Errorf("VM waiter exit: %v", err)
			}
		}
	}()
	scanner := bufio.NewScanner(output)
	waiting := false
	for scanner.Scan() {
		if scanner.Text() == "VM_WAITING" {
			waiting = true
			break
		}
	}
	if !waiting {
		t.Fatalf("VM gate barrier not reached: %v", scanner.Err())
	}
	if cancelAt == "gate" {
		if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
			t.Fatal(err)
		}
		err := cmd.Wait()
		waited = true
		if err == nil || ctx.Err() != nil {
			t.Fatalf("cancellation did not stop VM waiter promptly: exit=%v context=%v", err, ctx.Err())
		}
		states, err := buildslot.Status(1)
		if err != nil {
			t.Fatal(err)
		}
		if states[0].Busy {
			t.Fatal("canceled VM waiter retained build slot")
		}
		if _, err := os.Stat(lock); err != nil {
			t.Fatalf("cancellation touched active VM gate: %v", err)
		}
		return
	}
	// A free slot admits synchronously. OnWait is proof of contention, not a
	// scheduling timeout, and cancellation keeps the regression bounded.
	goCtx, stop := context.WithCancel(ctx)
	defer stop()
	held, err := buildslot.AcquireWith(goCtx, buildslot.Request{
		N: func() int { return 1 }, Label: "pure-go", Command: "go test",
		OnWait: func([]buildslot.SlotState, int) { stop() },
	})
	if err != nil {
		t.Fatalf("pure Go could not start before VM gate release: %v", err)
	}
	defer held.Release()
	if cancelAt != "resume" {
		held.Release()
	}
	if _, err := os.Stat(lock); err != nil {
		t.Fatalf("VM gate released before Go started: %v", err)
	}
	if err := os.RemoveAll(lock); err != nil {
		t.Fatal(err)
	}
	if _, err := fmt.Fprintln(input, "release"); err != nil {
		t.Fatal(err)
	}
	if !scanner.Scan() || scanner.Text() != "VM_RESUMING" {
		t.Fatalf("resume barrier not reached: %q (%v)", scanner.Text(), scanner.Err())
	}
	if cancelAt == "resume" {
		if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
			t.Fatal(err)
		}
		err := cmd.Wait()
		waited = true
		if err == nil || ctx.Err() != nil {
			t.Fatalf("cancellation did not stop resume promptly: exit=%v context=%v", err, ctx.Err())
		}
		if _, err := os.Stat(lock); !os.IsNotExist(err) {
			t.Fatalf("canceled resume retained VM gate: %v", err)
		}
		states, err := buildslot.Status(1)
		if err != nil || !states[0].Busy || states[0].Holder == nil || states[0].Holder.Label != "pure-go" {
			t.Fatalf("canceled resume damaged Go holder: %+v, %v", states, err)
		}
		return
	}
	if !scanner.Scan() || scanner.Text() != "SWIFT_BUILD" {
		t.Fatalf("build did not proceed after VM gate release: %q (%v)", scanner.Text(), scanner.Err())
	}
	states, err := buildslot.Status(1)
	if err != nil {
		t.Fatal(err)
	}
	if !states[0].Busy {
		t.Fatal("build proceeded without reacquiring its slot")
	}
}
