package buildslot

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/filelock"
)

// The queue mutex serializes ticket registration and admission, never a build.
// Each waiter keeps its ticket locked. Death releases that lock, allowing the
// next admission to reap the abandoned ticket without PID or age guesses.
func queueLock(ctx context.Context, q string) (*os.File, error) {
	dir := filepath.Join(Dir(), q)
	if e := CheckDir(); e != nil {
		return nil, fmt.Errorf("commandem: slot: %w", e)
	}
	if e := os.MkdirAll(dir, 0700); e != nil {
		return nil, e
	}
	f, e := os.OpenFile(filepath.Join(dir, "mutex"), os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		return nil, e
	}
	for {
		if e = ctx.Err(); e != nil {
			f.Close()
			return nil, e
		}
		ok, e := filelock.TryLock(f)
		if e != nil {
			f.Close()
			return nil, e
		}
		if ok {
			return f, nil
		}
		select {
		case <-ctx.Done():
			f.Close()
			return nil, ctx.Err()
		case <-time.After(20 * time.Millisecond):
		}
	}
}
func closeQueue(f *os.File) { _ = filelock.Unlock(f); _ = f.Close() }

func queueNames(q, own string) ([]string, error) {
	dir := filepath.Join(Dir(), q)
	rows, e := os.ReadDir(dir)
	if e != nil {
		return nil, e
	}
	var names []string
	for _, row := range rows {
		name := row.Name()
		if !strings.HasPrefix(name, "wait-") {
			continue
		}
		if len(name) != 25 {
			return nil, fmt.Errorf("invalid build queue ticket %q", name)
		}
		if _, e := strconv.ParseUint(name[5:], 10, 64); e != nil {
			return nil, e
		}
		path := filepath.Join(dir, name)
		info, e := os.Lstat(path)
		if e != nil {
			return nil, e
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("unsafe build queue ticket %s", name)
		}
		if name != own {
			f, e := os.OpenFile(path, os.O_RDWR, 0600)
			if e != nil {
				return nil, e
			}
			free, e := filelock.TryLock(f)
			if e != nil {
				f.Close()
				return nil, e
			}
			if free {
				e = os.Remove(path)
				closeQueue(f)
				if e != nil {
					return nil, e
				}
				continue
			}
			f.Close()
		}
		names = append(names, name)
	}
	sort.Strings(names)
	return names, nil
}

func registerWaiter(ctx context.Context, q, session string) (*os.File, string, error) {
	lock, e := queueLock(ctx, q)
	if e != nil {
		return nil, "", e
	}
	defer closeQueue(lock)
	names, e := queueNames(q, "")
	if e != nil {
		return nil, "", e
	}
	var seq uint64 = 1
	if len(names) > 0 {
		last, _ := strconv.ParseUint(names[len(names)-1][5:], 10, 64)
		seq = last + 1
		if seq == 0 {
			return nil, "", fmt.Errorf("build queue exhausted")
		}
	}
	name := fmt.Sprintf("wait-%020d", seq)
	path := filepath.Join(Dir(), q, name)
	f, e := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if e != nil {
		return nil, "", e
	}
	if e = filelock.Lock(f); e != nil {
		f.Close()
		_ = os.Remove(path)
		return nil, "", e
	}
	if session != "" {
		_, _ = f.WriteAt([]byte(session), 0)
	}
	return f, name, nil
}

// AcquireQueued admits only the oldest live ticket to the next free slot.
// Arrival is registration under the short queue mutex, independent of which
// polling process happens to wake first. Older binaries do not participate in
// FIFO until upgraded, but the same slot locks still enforce capacity.
func AcquireQueued(ctx context.Context, n int, label, command string, onWait func([]SlotState, int)) (*Held, error) {
	return AcquireWith(ctx, Request{N: func() int { return n }, Label: label, Command: command, OnWait: onWait})
}

// Request is one admission request. N is read on every poll so a load-scaled
// limit applies to this waiter's next attempt; a slot already held is never
// revoked. Fast requests use the reserved fast slot and their own queue, so
// they wait only behind other fast jobs.
type Request struct {
	// Resume re-enters admission for a suspended slot, retaining its inherited
	// descriptor. It waits for that same slot, even if another slot is free.
	Resume  *Held
	N       func() int
	Label   string
	Command string
	Fast    bool
	// Release queues in the release queue, ahead of every general waiter, and
	// uses the same resource gate when ResourcePolicy is configured.
	Release bool
	Session string // chat session stamped on the ticket and the holder record
	OnWait  func([]SlotState, int)

	// Load hold. Policy.Threshold 0 (or Fast) disables it. Load and Now are
	// injectable; nil means the real 1-minute load and clock. OnHold is called
	// when the hold starts and then about every HoldNotify.
	Policy     LoadPolicy
	Load       func() float64
	Now        func() time.Time
	HoldNotify time.Duration
	OnHold     func(load float64, p LoadPolicy, waited time.Duration)

	// ResourcePolicy replaces the legacy load-only hold for CLI jobs.
	ResourcePolicy *ResourcePolicy
	SampleMachine  func(context.Context) MachineSample
	OnResourceHold func(sample MachineSample, reason string)
}

// errTicketGone is the queue record of a waiting job vanishing under it.
var errTicketGone = fmt.Errorf("build queue ticket disappeared")

// waitState is what a waiter last knew, so a failure can say where the job
// stood when it ended.
type waitState struct {
	began        time.Time
	now          func() time.Time
	position     int
	load         float64
	threshold    float64
	held         bool
	resourceHold string
}

// WaitFailure is why a queued job did not get a slot. It is self-describing:
// which gate, the load, how long it waited, and what to do.
type WaitFailure struct {
	Reason       string // ticket_removed, queue_error, interrupted, wait_expired
	Gate         string // queue, load hold, or resource hold
	ResourceHold string
	Waited       time.Duration
	Position     int
	Load         float64
	Threshold    float64
	Cause        error
}

func (w *WaitFailure) Unwrap() error { return w.Cause }

func (w *WaitFailure) Error() string {
	var why string
	switch w.Reason {
	case "ticket_removed":
		why = "its queue record was removed while it waited (reaped by another process or deleted), so it will not run"
	case "interrupted":
		why = "the wait was interrupted before a slot was free (" + w.Cause.Error() + ")"
	case "wait_expired":
		why = "the wait expired before a slot was free (" + w.Cause.Error() + ")"
	default:
		why = "the queue could not be read (" + w.Cause.Error() + ")"
	}
	parts := []string{fmt.Sprintf("the job did NOT run: %s", why)}
	parts = append(parts, fmt.Sprintf("it waited %s at queue position %d (gate: %s", w.Waited.Round(time.Second), w.Position, w.Gate))
	if w.ResourceHold != "" {
		parts[len(parts)-1] += ": " + w.ResourceHold
	} else if w.Threshold > 0 {
		parts[len(parts)-1] += fmt.Sprintf("; load %.0f, limit %.0f", w.Load, w.Threshold)
	}
	parts[len(parts)-1] += ")"
	parts = append(parts, "run it again; to keep a queued job alive when the session or turn that started it ends, start it detached (COMMANDEM_SLOT_DETACH=1) and read the result with `commandem slot status <job id>`")
	return strings.Join(parts, "; ")
}

func (st *waitState) failure(err error) error {
	if err == nil {
		return nil
	}
	w := &WaitFailure{Gate: "queue", Position: st.position, Load: st.load, Threshold: st.threshold, Cause: err}
	if st.resourceHold != "" {
		w.Gate, w.ResourceHold = "resource hold", st.resourceHold
	} else if st.held {
		w.Gate = "load hold"
	}
	if st.now != nil && !st.began.IsZero() {
		w.Waited = st.now().Sub(st.began)
	}
	switch {
	case err == errTicketGone:
		w.Reason = "ticket_removed"
	case err == context.Canceled:
		w.Reason = "interrupted"
	case err == context.DeadlineExceeded:
		w.Reason = "wait_expired"
	default:
		w.Reason = "queue_error"
	}
	return w
}

// AcquireWith is AcquireQueued with the fast lane and a dynamic limit. A job
// that cannot get a slot returns a *WaitFailure that names why.
func AcquireWith(ctx context.Context, req Request) (*Held, error) {
	st := &waitState{}
	held, err := acquireWith(ctx, req, st)
	if err != nil {
		return nil, st.failure(err)
	}
	return held, nil
}

func acquireWith(ctx context.Context, req Request, st *waitState) (*Held, error) {
	q := queueGeneral
	if req.Fast {
		q = queueFast
	}
	if req.Release && !req.Fast {
		q = queueRelease
	}
	ticket, name, e := registerWaiter(ctx, q, req.Session)
	if e != nil {
		return nil, e
	}
	defer func() {
		if ticket != nil {
			closeQueue(ticket)
		}
	}()
	cwd, _ := os.Getwd()
	rec := Holder{PID: os.Getpid(), Label: req.Label, Command: req.Command, Session: req.Session, CWD: cwd, Since: time.Now()}
	position := 0
	now := req.Now
	if now == nil {
		now = time.Now
	}
	loadFn := req.Load
	if loadFn == nil {
		loadFn = LoadAvg
	}
	notify := req.HoldNotify
	if notify <= 0 {
		notify = 30 * time.Second
	}
	began := now()
	st.began, st.now = began, now
	var lastNote time.Time
	var hold HoldInfo
	sampleMachine := req.SampleMachine
	if sampleMachine == nil {
		sampleMachine = SampleMachine
	}
	var sample MachineSample
	var sampledAt time.Time
	var previousResourceHold string
	pollEvery := 100 * time.Millisecond
	for {
		n := clampSlots(req.N())
		lock, e := queueLock(ctx, q)
		if e != nil {
			return nil, e
		}
		names, e := queueNames(q, name)
		if e != nil {
			closeQueue(lock)
			return nil, e
		}
		// A resume waiter blocked on its own, taken slot must not hold up the
		// queue; its slot stays reserved for it.
		var reserved map[int]bool
		if q == queueGeneral {
			names, reserved = skipBlockedResumes(q, names, name)
		}
		pos := sort.SearchStrings(names, name) + 1
		if pos > len(names) || names[pos-1] != name {
			closeQueue(lock)
			return nil, errTicketGone
		}
		st.position = pos
		var held *Held
		holding := false
		// A general waiter yields to any waiting release job (never to a running one).
		releaseAhead := false
		if q == queueGeneral {
			if rn, rerr := queueNames(queueRelease, ""); rerr == nil && len(rn) > 0 {
				releaseAhead = true
			}
		}
		if pos == 1 && !req.Fast && !releaseAhead && req.ResourcePolicy != nil {
			// Never hold the queue lock while sampling the machine.
			if sampledAt.IsZero() || time.Since(sampledAt) >= 2*time.Second {
				closeQueue(lock)
				sample = sampleMachine(ctx)
				sampledAt = time.Now()
				continue
			}
			reason := req.ResourcePolicy.HoldReason(sample)
			st.load, st.resourceHold = sample.Load, reason
			holding = reason != ""
			if holding {
				hold = HoldInfo{Reason: reason, Load: sample.Load}
				pollEvery = 2 * time.Second
			} else if previousResourceHold != "" {
				hold.Outcome = "resource headroom recovered"
				pollEvery = 100 * time.Millisecond
			}
			if req.OnResourceHold != nil && (reason != previousResourceHold || holding && (lastNote.IsZero() || now().Sub(lastNote) >= notify)) {
				req.OnResourceHold(sample, reason)
				lastNote = now()
			}
			previousResourceHold = reason
		} else if pos == 1 && !req.Fast && req.ResourcePolicy == nil && req.Policy.Threshold > 0 {
			load := loadFn()
			st.load, st.threshold, st.held = load, req.Policy.Threshold, false
			if load > req.Policy.Threshold {
				running := 0
				if st, serr := Status(n); serr == nil {
					for _, s := range st {
						if s.Busy {
							running++
						}
					}
				}
				if fs := FastStatus(); fs.Busy {
					running++
				}
				waited := now().Sub(began)
				admit, outcome := holdDecision(req.Policy, load, running, waited)
				if req.Release {
					admit, outcome = releaseDecision(req.Policy, load)
				}
				hold = HoldInfo{Reason: "load", Outcome: outcome, Load: load, Threshold: req.Policy.Threshold, Running: running}
				if !admit {
					holding = true
					st.held = true
					if lastNote.IsZero() || now().Sub(lastNote) >= notify {
						lastNote = now()
						if req.OnHold != nil {
							req.OnHold(load, req.Policy, waited)
						}
					}
					// Back off while held: the load moves over minutes.
					pollEvery = pollEvery * 2
					if pollEvery > 2*time.Second {
						pollEvery = 2 * time.Second
					}
				}
			} else if hold.Reason != "" {
				hold.Outcome, hold.Load = "load dropped", load
			}
		}
		if pos == 1 && !holding && !releaseAhead {
			if req.Resume != nil {
				held, e = req.Resume.tryResume(n, rec)
			} else if req.Fast {
				held, e = tryAcquireFast(rec)
			} else {
				held, e = tryAcquireSkipping(n, rec, reserved)
			}
			if held == nil && e == nil && req.Resume != nil {
				markResumeBlocked(ticket, req.Session, req.Resume.Slot)
			}
		}
		if held != nil {
			e = os.Remove(filepath.Join(Dir(), q, name))
			if e != nil {
				held.Release()
				closeQueue(lock)
				return nil, e
			}
			closeQueue(ticket)
			ticket = nil
			closeQueue(lock)
			if hold.Reason != "" {
				h := hold
				held.Hold = &h
				held.HoldWaited = now().Sub(began)
			}
			return held, nil
		}
		closeQueue(lock)
		if e != nil {
			return nil, e
		}
		if pos != position {
			position = pos
			if req.OnWait != nil {
				st, e := Status(n)
				if e != nil {
					return nil, e
				}
				if req.Fast {
					st = []SlotState{FastStatus()}
				}
				req.OnWait(st, pos)
			}
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(pollEvery):
		}
	}
}

func clampSlots(n int) int {
	if n < 1 {
		return 1
	}
	if n > MaxSlots {
		return MaxSlots
	}
	return n
}

const (
	queueGeneral = "queue"
	queueFast    = "queue-fast"
	queueRelease = "queue-release"
)

// ActiveSessions returns the chat sessions that hold a build slot or wait in
// a queue for one. Rows without a session stamp are ignored.
func ActiveSessions(n int) map[string]bool {
	out := map[string]bool{}
	states, _ := Status(n)
	for _, s := range append(states, FastStatus()) {
		if s.Busy && s.Holder != nil && s.Holder.Session != "" {
			out[s.Holder.Session] = true
		}
	}
	for _, q := range []string{queueGeneral, queueFast, queueRelease} {
		rows, err := os.ReadDir(filepath.Join(Dir(), q))
		if err != nil {
			continue
		}
		for _, row := range rows {
			if !strings.HasPrefix(row.Name(), "wait-") {
				continue
			}
			f, err := os.OpenFile(filepath.Join(Dir(), q, row.Name()), os.O_RDWR, 0600)
			if err != nil {
				continue
			}
			// A ticket whose waiter died is unlocked: not waiting.
			if free, err := filelock.TryLock(f); err != nil || free {
				if free {
					_ = filelock.Unlock(f)
				}
				f.Close()
				continue
			}
			b, _ := os.ReadFile(f.Name())
			f.Close()
			if id, _ := parseTicket(string(b)); id != "" {
				out[id] = true
			}
		}
	}
	return out
}
