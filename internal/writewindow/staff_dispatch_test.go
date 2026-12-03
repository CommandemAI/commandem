package writewindow

import (
	"errors"
	"os"
	"os/exec"
	"testing"
)

func TestStaffDispatchCrashBeforeSendDoesNotReplay(t *testing.T) {
	const childDir = "COMMANDEM_STAFF_RESERVATION_FIXTURE"
	if dir := os.Getenv(childDir); dir != "" {
		got, err := New(dir).ReserveStaffDispatch("Fixture", "auditor", "gate-1")
		if err != nil || !got {
			t.Fatalf("initial reservation = %v, %v; want true", got, err)
		}
		os.Exit(91) // Exit without reaching the send or acknowledging delivery.
	}
	dir := t.TempDir()
	cmd := exec.Command(os.Args[0], "-test.run=^TestStaffDispatchCrashBeforeSendDoesNotReplay$")
	cmd.Env = append(os.Environ(), childDir+"="+dir)
	if out, err := cmd.CombinedOutput(); err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 91 {
			t.Fatalf("fixture did not reach its pre-send exit: %v\n%s", err, out)
		}
	} else {
		t.Fatal("fixture did not exit before send")
	}

	reserve := func(seat, evidence string, want bool) {
		t.Helper()
		got, err := New(dir).ReserveStaffDispatch("Fixture", seat, evidence)
		if err != nil || got != want {
			t.Fatalf("reservation for %s/%s = %v, %v; want %v", seat, evidence, got, err, want)
		}
	}
	reserve("auditor", "gate-1", false)
	reserve("auditor", "gate-2", true)
	reserve("auditor", "gate-1", false)
	reserve("release-watch", "gate-1", true)
}
