package workbench

// Slot reservations for `workbench take` (trigger 2026-11-12: two pairs of
// lanes that called take at nearly the same moment were handed the SAME slot).
//
// Mechanism: a slot is "free" when it is clean, landed and has no process
// inside. Two callers both evaluate that before either has started working in
// the slot, so both see it free; nothing recorded the first hand-out. The fix
// is (1) a per-project lock around the whole take decision and (2) a
// short-lived reservation written under that lock, which other takers read as
// "busy".
//
// A reservation is crash-safe by expiry, not by cleanup: it lapses when its
// owner process is gone and the slot is still untouched after a grace, or
// after a fixed TTL with the slot untouched, and it is dropped the moment real
// work appears (then the ordinary busy rules apply). Pure decision code takes
// the clock and the liveness probe as arguments so it is testable.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/filelock"
	"github.com/CommandemAI/commandem/internal/store"
)

const (
	// ReservationSchema is the newest file schema this build writes. A file
	// stamped with a larger number is never rewritten.
	ReservationSchema = 1
	// ReservationTTL bounds how long an untouched slot stays reserved even if
	// its owner is still alive.
	ReservationTTL = 30 * time.Minute
	// ReservationGrace is how long a reservation survives its owner exiting.
	ReservationGrace = 2 * time.Minute
	// TakeLockWait bounds the wait for the per-project take lock.
	TakeLockWait = 60 * time.Second
)

// Reservation records one hand-out.
type Reservation struct {
	Slot     string    `json:"slot"`
	PID      int       `json:"pid"`
	PIDStart string    `json:"pid_start,omitempty"` // `ps lstart` text; guards pid reuse
	Caller   int       `json:"caller_pid,omitempty"`
	At       time.Time `json:"at"`
}

type reservationFile struct {
	Schema       int           `json:"schema"`
	Reservations []Reservation `json:"reservations"`
}

// Reservations is the per-project reservation store.
type Reservations struct{ Path string }

// ErrReservationsNewer means the file was written by a newer build.
var ErrReservationsNewer = errors.New("workbench reservations file was written by a newer commandem; update before taking a slot")

// Load reads the reservations. A corrupt file is quarantined to <name>.corrupt
// and read as empty. A missing file is empty.
func (s Reservations) Load() ([]Reservation, int, error) {
	b, err := os.ReadFile(s.Path)
	if os.IsNotExist(err) {
		return nil, ReservationSchema, nil
	}
	if err != nil {
		return nil, 0, err
	}
	var f reservationFile
	if err := json.Unmarshal(b, &f); err != nil {
		_, _ = store.QuarantineCorrupt(s.Path)
		return nil, ReservationSchema, nil
	}
	if f.Schema > ReservationSchema {
		return nil, f.Schema, ErrReservationsNewer
	}
	return f.Reservations, f.Schema, nil
}

// Save writes the full set atomically.
func (s Reservations) Save(rs []Reservation) error {
	if _, _, err := s.Load(); errors.Is(err, ErrReservationsNewer) {
		return err
	}
	b, err := json.MarshalIndent(reservationFile{Schema: ReservationSchema, Reservations: rs}, "", "  ")
	if err != nil {
		return err
	}
	return store.WriteAtomic(s.Path, append(b, '\n'), 0o600)
}

// Clear drops the reservation for slot, if any. Best-effort and lock-taking,
// for rm/prune/--release.
func (s Reservations) Clear(slot string) error {
	return s.WithLock(TakeLockWait, func() error {
		rs, _, err := s.Load()
		if err != nil {
			return err
		}
		out := rs[:0:0]
		for _, r := range rs {
			if r.Slot != slot {
				out = append(out, r)
			}
		}
		if len(out) == len(rs) {
			return nil
		}
		return s.Save(out)
	})
}

// WithLock runs fn under the per-project take lock, waiting at most wait and
// failing closed with a plain message. The lock is an flock, so a crashed
// holder releases it by exiting.
func (s Reservations) WithLock(wait time.Duration, fn func() error) error {
	if err := os.MkdirAll(filepath.Dir(s.Path), 0o755); err != nil {
		return fmt.Errorf("cannot prepare the workbench take lock: %w", err)
	}
	lf, err := os.OpenFile(s.Path+".lck", os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return fmt.Errorf("cannot open the workbench take lock: %w", err)
	}
	defer lf.Close()
	deadline := time.Now().Add(wait)
	for {
		ok, lerr := filelock.TryLock(lf)
		if lerr != nil {
			return fmt.Errorf("cannot take the workbench take lock: %w", lerr)
		}
		if ok {
			break
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("another `workbench take` has held the take lock for over %s; try again shortly", wait)
		}
		time.Sleep(40 * time.Millisecond)
	}
	defer filelock.Unlock(lf)
	return fn()
}

// ReservationVerdict is the decision for one reservation against its slot.
type ReservationVerdict int

const (
	ReservationLive    ReservationVerdict = iota // slot is busy for other takers
	ReservationExpired                           // drop it; slot is free
	ReservationWork                              // work appeared; drop it, ordinary rules apply
)

// DecideReservation is pure. clean means no uncommitted changes; atTrunk means
// no commits missing from trunk. alive reports whether the owner is running.
func DecideReservation(r Reservation, clean, atTrunk bool, ownerAlive bool, now time.Time, ttl, grace time.Duration) (ReservationVerdict, string) {
	if !clean || !atTrunk {
		return ReservationWork, "work appeared in the slot"
	}
	age := now.Sub(r.At)
	if age >= ttl {
		return ReservationExpired, fmt.Sprintf("reservation older than %s with the slot untouched", ttl)
	}
	if !ownerAlive && age >= grace {
		return ReservationExpired, "reserving process is gone and the slot is untouched"
	}
	return ReservationLive, fmt.Sprintf("reserved by pid %d since %s", r.PID, r.At.Local().Format("15:04:05"))
}

// Until is when the reservation lapses at the latest (TTL).
func (r Reservation) Until(ttl time.Duration) time.Time { return r.At.Add(ttl) }

// ProcessStart returns the `ps` start-time text for pid, "" when it is not
// running. Paired with the pid it identifies one process even across pid reuse.
func ProcessStart(pid int) string {
	if pid <= 0 {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "ps", "-o", "lstart=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// OwnerAlive reports whether the recorded process still runs (same start time).
func OwnerAlive(r Reservation) bool {
	s := ProcessStart(r.PID)
	return s != "" && (r.PIDStart == "" || s == r.PIDStart)
}

var agentMarkers = []string{"claude", "codex", "gemini", "antigravity", "agy"}

// DiscoverOwner finds the long-lived agent process that called take by walking
// the ancestors of this process (an agent's shell tool exits right after the
// command, so the immediate parent is usually useless). When no agent ancestor
// is found it returns the caller itself, which lapses by the grace rule.
func DiscoverOwner() (pid int, start string) {
	self := os.Getpid()
	cur := os.Getppid()
	for i := 0; i < 12 && cur > 1; i++ {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		out, err := exec.CommandContext(ctx, "ps", "-o", "ppid=,command=", "-p", strconv.Itoa(cur)).Output()
		cancel()
		if err != nil {
			break
		}
		f := strings.Fields(string(out))
		if len(f) < 2 {
			break
		}
		ppid, _ := strconv.Atoi(f[0])
		exe := strings.ToLower(filepath.Base(f[1]))
		path := strings.ToLower(f[1])
		for _, m := range agentMarkers {
			if strings.Contains(exe, m) || strings.Contains(path, "/"+m) {
				return cur, ProcessStart(cur)
			}
		}
		cur = ppid
	}
	return self, ProcessStart(self)
}
