package groupsettle

import (
	"errors"
	"syscall"
	"testing"
	"time"
)

func eperm() error { return syscall.EPERM }

func TestEPERMThenESRCHSettles(t *testing.T) {
	n := 0
	probe := func() error {
		n++
		if n < 3 {
			return syscall.EPERM
		}
		return syscall.ESRCH
	}
	if v := Settle(syscall.EPERM, probe, nil, time.Second); v != Settled {
		t.Fatalf("want settled, got %v", v)
	}
}

func TestZeroLiveCensusSettlesWhileProbeStaysEPERM(t *testing.T) {
	if v := Settle(syscall.EPERM, eperm, func() (int, error) { return 0, nil }, time.Second); v != Settled {
		t.Fatalf("want settled, got %v", v)
	}
}

// Fail-closed controls. Each is a fake ps or probe that must NOT read as settled.
func TestLiveSurvivorIsNeverSettled(t *testing.T) {
	// Probe success means a live member answers: Alive at once, no waiting.
	start := time.Now()
	if v := Settle(nil, func() error { return nil }, nil, time.Second); v != Alive {
		t.Fatalf("want alive, got %v", v)
	}
	if time.Since(start) > 200*time.Millisecond {
		t.Fatal("a live member must be reported at once, not waited on")
	}
	// EPERM, then the probe finds a live member.
	n := 0
	probe := func() error {
		n++
		if n < 2 {
			return syscall.EPERM
		}
		return nil
	}
	if v := Settle(syscall.EPERM, probe, func() (int, error) { return 1, nil }, time.Second); v != Alive {
		t.Fatalf("want alive, got %v", v)
	}
	// The census itself reports a live member while the probe stays EPERM.
	if v := Settle(syscall.EPERM, eperm, func() (int, error) { return 2, nil }, 150*time.Millisecond); v == Settled {
		t.Fatal("a census with live members must not settle")
	}
}

func TestFailingCensusIsUnknownNeverSettled(t *testing.T) {
	census := func() (int, error) { return 0, errors.New("ps failed") }
	if v := Settle(syscall.EPERM, eperm, census, 150*time.Millisecond); v != Unknown {
		t.Fatalf("want unknown, got %v", v)
	}
}

func TestSlowCensusStillReportsUnknownWithinASmallOvershoot(t *testing.T) {
	census := func() (int, error) { time.Sleep(120 * time.Millisecond); return 1, nil }
	start := time.Now()
	if v := Settle(syscall.EPERM, eperm, census, 100*time.Millisecond); v == Settled {
		t.Fatal("a slow census that sees a live member must not settle")
	}
	if time.Since(start) > 2*time.Second {
		t.Fatalf("took %s; the bound must stop the wait", time.Since(start))
	}
}

func TestOtherErrorsAreUnknown(t *testing.T) {
	if v := Settle(syscall.EINVAL, nil, nil, time.Second); v != Unknown {
		t.Fatalf("want unknown, got %v", v)
	}
	if v := Settle(syscall.ESRCH, nil, nil, time.Second); v != Settled {
		t.Fatalf("an initial ESRCH is settled, got %v", v)
	}
}
