package screenlock

import (
	"os"
	"os/exec"
	"testing"
	"time"
)

// A second process must wait while this one holds the lock, and proceed once
// it is released: the helper process takes the lock and reports the wait.
func TestHoldExcludesOtherProcesses(t *testing.T) {
	if os.Getenv("SCREENLOCK_HELPER") == "1" {
		start := time.Now()
		Hold(t)
		if time.Since(start) < 400*time.Millisecond {
			t.Fatalf("acquired after %v while the parent held the lock", time.Since(start))
		}
		return
	}
	release, err := acquire(os.TempDir() + "/commandem-terminal-tests.lock")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=TestHoldExcludesOtherProcesses")
	cmd.Env = append(os.Environ(), "SCREENLOCK_HELPER=1")
	var out []byte
	done := make(chan error, 1)
	go func() { var e error; out, e = cmd.CombinedOutput(); done <- e }()
	time.Sleep(600 * time.Millisecond)
	select {
	case <-done:
		t.Fatalf("helper finished while the lock was held: %s", out)
	default:
	}
	release()
	if err := <-done; err != nil {
		t.Fatalf("helper: %v\n%s", err, out)
	}
}

func TestHoldTwiceInOneTestDoesNotDeadlock(t *testing.T) {
	Hold(t)
	Hold(t)
}
