// Package buildslot limits how many heavy builds run at once on one machine.
//
// Trigger (2026-11-12): eight parallel full Swift builds drove load to ~400 on
// 16 cores and every commit hook timed out. How many builds a machine can
// carry varies ("some struggle with one, some handle more than two"), so the
// limit is per machine: a setting (build_slots) with a derived default.
//
// Mechanism: N advisory flock files (slot-0.lock .. slot-N-1.lock) under the
// support dir. A holder owns one slot for the life of its process; the kernel
// releases the lock on exit or signal, so a crashed holder never strands a
// slot. The holder writes a small JSON record into its lock file so `slot
// status` can name who holds it. This is a cooperative limit: it bounds the
// callers that use it (the commit hook, build.sh, agents told to), nothing
// more.
package buildslot

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/filelock"
)

// MaxSlots caps the configured value so a typo cannot create thousands of files.
const MaxSlots = 64

// Machine is what the default is derived from.
type Machine struct {
	RAMBytes  uint64
	PerfCores int // performance cores (Apple silicon), else logical CPUs
}

const (
	defaultMinRAM   = 24 << 30
	defaultMinCores = 10
	bigMinRAM       = 64 << 30
	bigMinCores     = 12
)

// DefaultSlots is the derived default: 1 slot under 24 GB RAM or under 10
// performance cores; 2 from there up; 3 from 64 GB and 12 performance cores
// (a 16-core, 128 GB Mac). Unknown (zero) values count as small. On the 3-slot
// class the limit then floats between 2 and 4 by load (see Scaler); a smaller
// class stays fixed.
func DefaultSlots(m Machine) int {
	switch {
	case m.RAMBytes < defaultMinRAM || m.PerfCores < defaultMinCores:
		return 1
	case m.RAMBytes >= bigMinRAM && m.PerfCores >= bigMinCores:
		return 3
	}
	return 2
}

// Detect reads this machine's RAM and performance-core count.
func Detect() Machine {
	m := Machine{PerfCores: runtime.NumCPU()}
	switch runtime.GOOS {
	case "darwin":
		if v, ok := sysctlUint("hw.memsize"); ok {
			m.RAMBytes = v
		}
		if v, ok := sysctlUint("hw.perflevel0.physicalcpu"); ok && v > 0 {
			m.PerfCores = int(v)
		} else if v, ok := sysctlUint("hw.physicalcpu"); ok && v > 0 {
			m.PerfCores = int(v)
		}
	case "linux":
		if b, err := os.ReadFile("/proc/meminfo"); err == nil {
			for _, line := range strings.Split(string(b), "\n") {
				if strings.HasPrefix(line, "MemTotal:") {
					f := strings.Fields(line)
					if len(f) >= 2 {
						if kb, err := strconv.ParseUint(f[1], 10, 64); err == nil {
							m.RAMBytes = kb << 10
						}
					}
				}
			}
		}
	}
	return m
}

func sysctlUint(key string) (uint64, bool) {
	path := "/usr/sbin/sysctl"
	if _, err := os.Stat(path); err != nil {
		path = "sysctl"
	}
	out, err := exec.Command(path, "-n", key).Output()
	if err != nil {
		return 0, false
	}
	v, err := strconv.ParseUint(strings.TrimSpace(string(out)), 10, 64)
	return v, err == nil
}

// Resolve returns the effective slot count and where it came from.
// Precedence: COMMANDEM_BUILD_SLOTS env > build_slots pref > derived default.
func Resolve(pref int, m Machine) (n int, source string) {
	n, source, _ = resolve(pref, m)
	return n, source
}

// resolve also reports whether the value is the derived default, the only
// kind of limit that load adaptation may move.
func resolve(pref int, m Machine) (n int, source string, derived bool) {
	if v := strings.TrimSpace(os.Getenv("COMMANDEM_BUILD_SLOTS")); v != "" {
		if k, err := strconv.Atoi(v); err == nil && k >= 1 && k <= MaxSlots {
			return k, "env COMMANDEM_BUILD_SLOTS", false
		}
	}
	if pref >= 1 {
		if pref > MaxSlots {
			pref = MaxSlots
		}
		return pref, "setting build_slots", false
	}
	return DefaultSlots(m), fmt.Sprintf("default (%d GB RAM, %d performance cores)", m.RAMBytes>>30, m.PerfCores), true
}

// Holder describes who holds a slot.
type Holder struct {
	PID     int       `json:"pid"`
	Label   string    `json:"label,omitempty"`
	Command string    `json:"command,omitempty"`
	Session string    `json:"session,omitempty"` // chat session that asked for the slot
	CWD     string    `json:"cwd,omitempty"`
	Since   time.Time `json:"since"`
}

// SlotState is one slot in a status report.
type SlotState struct {
	Slot   int     `json:"slot"`
	Lane   string  `json:"lane,omitempty"` // "fast" for the reserved slot
	Busy   bool    `json:"busy"`
	Holder *Holder `json:"holder,omitempty"`
}

// Dir is where the slot files live (see slotdir.go for how it is resolved).
func Dir() string { return slotDir() }

func slotPath(i int) string { return filepath.Join(Dir(), fmt.Sprintf("slot-%d.lock", i)) }

// Held is an acquired slot.
type Held struct {
	Slot      int
	Fast      bool
	f         *os.File
	suspended bool
	// Hold is set when the job was kept waiting by the load hold; HoldWaited
	// is its total wait from the start of admission.
	Hold       *HoldInfo
	HoldWaited time.Duration
}

// File is the locked file. A child started with it in ExtraFiles inherits the
// open file description, so the slot stays held until the child exits even if
// the parent is killed outright.
func (h *Held) File() *os.File { return h.f }

// Release frees the slot. Safe to call twice.
func (h *Held) Release() {
	if h == nil || h.f == nil {
		return
	}
	if !h.suspended {
		_ = h.f.Truncate(0)
		_ = filelock.Unlock(h.f)
	}
	_ = h.f.Close()
	h.f = nil
}

// Suspend yields capacity without closing the open file description inherited
// by the child. Resume admission must reuse this descriptor so a killed runner
// still leaves the resumed build protected by its child's inherited lock.
func (h *Held) Suspend() error {
	if h == nil || h.f == nil {
		return fmt.Errorf("cannot suspend a closed slot")
	}
	if h.suspended {
		return nil
	}
	if err := h.f.Truncate(0); err != nil {
		return err
	}
	if err := filelock.Unlock(h.f); err != nil {
		return err
	}
	h.suspended = true
	return nil
}

func (h *Held) tryResume(n int, rec Holder) (*Held, error) {
	if h.f == nil || !h.suspended {
		return nil, fmt.Errorf("slot is not suspended")
	}
	if !h.Fast && h.Slot >= n {
		return nil, nil
	}
	ok, err := filelock.TryLock(h.f)
	if err != nil || !ok {
		return nil, err
	}
	h.suspended = false
	b, _ := json.Marshal(rec)
	_ = h.f.Truncate(0)
	_, _ = h.f.WriteAt(b, 0)
	return h, nil
}

func tryAcquire(n int, rec Holder) (*Held, error) { return tryAcquireSkipping(n, rec, nil) }

// tryAcquireSkipping is tryAcquire that leaves the reserved slots alone (a
// suspended job waiting to resume into one of them).
func tryAcquireSkipping(n int, rec Holder, reserved map[int]bool) (*Held, error) {
	if err := ensureDir(); err != nil {
		return nil, err
	}
	for i := 0; i < n; i++ {
		if reserved[i] {
			continue
		}
		f, err := os.OpenFile(slotPath(i), os.O_RDWR|os.O_CREATE, 0o644)
		if err != nil {
			return nil, err
		}
		ok, err := filelock.TryLock(f)
		if err != nil || !ok {
			_ = f.Close()
			if err != nil {
				return nil, err
			}
			continue
		}
		b, _ := json.Marshal(rec)
		_ = f.Truncate(0)
		_, _ = f.WriteAt(b, 0)
		return &Held{Slot: i, f: f}, nil
	}
	return nil, nil
}

// Acquire retains the original once-only wait callback for package callers.
// Admission itself always participates in the shared arrival-order queue.
func Acquire(ctx context.Context, n int, label, command string, onWait func([]SlotState)) (*Held, error) {
	notified := false
	return AcquireQueued(ctx, n, label, command, func(st []SlotState, position int) {
		if !notified && onWait != nil {
			notified = true
			onWait(st)
		}
	})
}

// Status reports every slot up to max(n, existing slot files). Probing takes
// each free slot's lock for an instant, so a racing acquirer just retries.
func Status(n int) ([]SlotState, error) {
	total := n
	for i := n; i < MaxSlots; i++ {
		if _, err := os.Stat(slotPath(i)); err != nil {
			break
		}
		total = i + 1
	}
	out := make([]SlotState, 0, total)
	if err := ensureDir(); err != nil {
		return nil, err
	}
	for i := 0; i < total; i++ {
		f, err := os.OpenFile(slotPath(i), os.O_RDWR|os.O_CREATE, 0o644)
		if err != nil {
			return nil, err
		}
		s := SlotState{Slot: i}
		ok, err := filelock.TryLock(f)
		if err == nil && ok {
			_ = filelock.Unlock(f)
		} else {
			s.Busy = true
			if b, rerr := os.ReadFile(slotPath(i)); rerr == nil && len(b) > 0 {
				var h Holder
				if json.Unmarshal(b, &h) == nil {
					s.Holder = &h
				}
			}
		}
		_ = f.Close()
		out = append(out, s)
	}
	return out, nil
}
