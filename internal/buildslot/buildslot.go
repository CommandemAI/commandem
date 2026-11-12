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
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/filelock"
	"github.com/CommandemAI/commandem/internal/support"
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
)

// DefaultSlots is the derived default: 1 slot under 24 GB RAM or under 10
// performance cores, else 2. Unknown (zero) values count as small.
func DefaultSlots(m Machine) int {
	if m.RAMBytes < defaultMinRAM || m.PerfCores < defaultMinCores {
		return 1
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
	if v := strings.TrimSpace(os.Getenv("COMMANDEM_BUILD_SLOTS")); v != "" {
		if k, err := strconv.Atoi(v); err == nil && k >= 1 && k <= MaxSlots {
			return k, "env COMMANDEM_BUILD_SLOTS"
		}
	}
	if pref >= 1 {
		if pref > MaxSlots {
			pref = MaxSlots
		}
		return pref, "setting build_slots"
	}
	return DefaultSlots(m), fmt.Sprintf("default (%d GB RAM, %d performance cores)", m.RAMBytes>>30, m.PerfCores)
}

// Holder describes who holds a slot.
type Holder struct {
	PID     int       `json:"pid"`
	Label   string    `json:"label,omitempty"`
	Command string    `json:"command,omitempty"`
	CWD     string    `json:"cwd,omitempty"`
	Since   time.Time `json:"since"`
}

// SlotState is one slot in a status report.
type SlotState struct {
	Slot   int     `json:"slot"`
	Busy   bool    `json:"busy"`
	Holder *Holder `json:"holder,omitempty"`
}

// Dir is where the slot files live.
func Dir() string { return filepath.Join(support.Dir(), "slots") }

func slotPath(i int) string { return filepath.Join(Dir(), fmt.Sprintf("slot-%d.lock", i)) }

// Held is an acquired slot.
type Held struct {
	Slot int
	f    *os.File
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
	_ = h.f.Truncate(0)
	_ = filelock.Unlock(h.f)
	_ = h.f.Close()
	h.f = nil
}

func tryAcquire(n int, rec Holder) (*Held, error) {
	if err := os.MkdirAll(Dir(), 0o755); err != nil {
		return nil, err
	}
	for i := 0; i < n; i++ {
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

// Acquire blocks until one of n slots is free or ctx ends. onWait is called
// once, when every slot is busy, with the current holders so the caller can
// print a visible line.
func Acquire(ctx context.Context, n int, label, command string, onWait func([]SlotState)) (*Held, error) {
	if n < 1 {
		n = 1
	}
	cwd, _ := os.Getwd()
	rec := Holder{PID: os.Getpid(), Label: label, Command: command, CWD: cwd, Since: time.Now()}
	waited := false
	for {
		h, err := tryAcquire(n, rec)
		if err != nil {
			return nil, err
		}
		if h != nil {
			return h, nil
		}
		if !waited {
			waited = true
			if onWait != nil {
				st, _ := Status(n)
				onWait(st)
			}
		}
		// Jittered poll: a fixed cadence can stay phase-locked to a periodic holder.
		d := 150*time.Millisecond + time.Duration(rand.Int63n(int64(150*time.Millisecond)))
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(d):
		}
	}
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
	if err := os.MkdirAll(Dir(), 0o755); err != nil {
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
