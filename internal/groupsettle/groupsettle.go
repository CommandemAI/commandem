// Package groupsettle decides whether a signal-0 probe of a process or group
// that answered EPERM really means "everything already exited".
//
// Trigger: macOS answers kill(-pgid, 0) with EPERM for a group made only of
// exited-but-unreaped (zombie) processes, and under load the answer stays EPERM
// for a moment before turning ESRCH. Two private copies of the wait loop
// existed (internal/watermarkhook groupSettled and test/e2e settleAfterEPERM).
// This is the one shared copy. It is FAIL-CLOSED: only ESRCH, or a census that
// positively reads zero live members, is Settled. A live member (probe
// success), an unreadable census, a slow census, any other error, or the bound
// running out is never Settled.
package groupsettle

import (
	"errors"
	"syscall"
	"time"
)

// Verdict is the outcome of Settle.
type Verdict int

const (
	// Unknown: the state could not be proven (the bound passed, the census
	// failed, or an error other than EPERM/ESRCH). Never treated as settled.
	Unknown Verdict = iota
	// Settled: ESRCH, or a census that read zero live members.
	Settled
	// Alive: the probe succeeded, so a live member exists.
	Alive
)

func (v Verdict) String() string {
	switch v {
	case Settled:
		return "settled"
	case Alive:
		return "alive"
	}
	return "unknown"
}

// Interval is the poll period between probes.
var Interval = 10 * time.Millisecond

// Settle waits out an EPERM answer. first is the probe's first answer; probe
// repeats the signal-0 check; census (optional, may be nil) reads how many
// non-zombie members remain, or an error when it cannot tell. Only the EPERM
// state is waited out, within bound.
func Settle(first error, probe func() error, census func() (live int, err error), bound time.Duration) Verdict {
	deadline := time.Now().Add(bound)
	err := first
	for errors.Is(err, syscall.EPERM) {
		if census != nil {
			if live, cerr := census(); cerr == nil && live == 0 {
				return Settled
			}
		}
		if !time.Now().Before(deadline) {
			return Unknown
		}
		time.Sleep(Interval)
		err = probe()
	}
	switch {
	case err == nil:
		return Alive
	case errors.Is(err, syscall.ESRCH):
		return Settled
	}
	return Unknown
}
