package buildslot

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/CommandemAI/commandem/internal/filelock"
)

// Trigger: 2026-12-07 `slot status` showed free slots and queued jobs that
// never moved. Evidence: a VM-gated job (swift-vm-fixtures-after-soak) had
// suspended its slot, another job took that slot, and the VM job re-entered the
// queue at position 1 waiting for its own, taken slot (Held.tryResume), so every
// job behind it waited. It also read "running" in the job list while holding no
// slot, which `slot status` never said. Mechanism: head-of-line blocking by a
// waiter that can only take one specific slot, and no listing for jobs that
// hold no slot. Change: such a waiter marks its ticket as blocked on its slot
// (others skip it and leave that slot alone), and status lists running jobs
// that hold no slot, with their gate, and the queue head.

// resumeMarker follows the session on a resume waiter's ticket once it failed
// to take its own slot: "<session>\nresume-slot=<n>".
const resumeMarker = "\nresume-slot="

// OffSlot is a running job that holds no slot right now (suspended at a VM
// gate, or resuming and waiting for its own slot).
type OffSlot struct {
	Job  Job    `json:"job"`
	Why  string `json:"why"`
	Head bool   `json:"head,omitempty"`
}

// OffSlotJobs lists running jobs whose pid holds no slot or the fast lane in
// states/fast, with why. Head is true for a job at queue position 1.
func OffSlotJobs(states []SlotState, fast SlotState, jobs []Job) []OffSlot {
	holding := map[int]bool{}
	for _, s := range append(append([]SlotState{}, states...), fast) {
		if s.Busy && s.Holder != nil {
			holding[s.Holder.PID] = true
		}
	}
	var out []OffSlot
	for _, j := range jobs {
		if j.State != JobRunning || j.PID <= 0 || holding[j.PID] {
			continue
		}
		o := OffSlot{Job: j, Head: j.Position == 1}
		switch {
		case j.Position > 0:
			o.Why = fmt.Sprintf("holds no slot: resuming after a VM gate, waiting for its own slot at queue position %d", j.Position)
			if j.ResourceHold != "" {
				o.Why += ", held: " + j.ResourceHold
			}
		case j.Gate != "":
			o.Why = "holds no slot: suspended at its " + j.Gate
		default:
			o.Why = "running but holds no slot (a VM-gated job, or its holder record is unreadable)"
		}
		out = append(out, o)
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Job.QueuedAt.Before(out[b].Job.QueuedAt) })
	return out
}

// QueueHead is the first live ticket of the general queue.
type QueueHead struct {
	Ticket  string `json:"ticket"`
	Session string `json:"session,omitempty"`
	Live    bool   `json:"live"`
	Waiters int    `json:"waiters"`
	// ResumeSlot is set when the head is a resume waiter blocked on that slot.
	ResumeSlot *int `json:"resume_slot,omitempty"`
}

// HeadTicket reads the general queue's first ticket without changing anything
// (an unlocked ticket is reported as not live, never reaped here).
func HeadTicket() (QueueHead, bool) {
	dir := filepath.Join(Dir(), queueGeneral)
	rows, err := os.ReadDir(dir)
	if err != nil {
		return QueueHead{}, false
	}
	var names []string
	for _, r := range rows {
		if strings.HasPrefix(r.Name(), "wait-") && len(r.Name()) == 25 {
			names = append(names, r.Name())
		}
	}
	if len(names) == 0 {
		return QueueHead{}, false
	}
	sort.Strings(names)
	head := QueueHead{Ticket: names[0], Waiters: len(names)}
	path := filepath.Join(dir, names[0])
	if f, err := os.OpenFile(path, os.O_RDONLY, 0); err == nil {
		if ok, err := filelock.TryLock(f); err == nil && ok {
			_ = filelock.Unlock(f) // free: its waiter is gone
		} else if err == nil {
			head.Live = true
		}
		f.Close()
	}
	b, _ := os.ReadFile(path)
	head.Session, head.ResumeSlot = parseTicket(string(b))
	return head, true
}

// parseTicket splits a ticket's content into the session and the slot a blocked
// resume waiter is waiting for (nil when it is an ordinary ticket).
func parseTicket(s string) (session string, slot *int) {
	session, rest, found := strings.Cut(s, resumeMarker)
	session = strings.TrimSpace(session)
	if found {
		if n, err := strconv.Atoi(strings.TrimSpace(rest)); err == nil && n >= 0 {
			slot = &n
		}
	}
	return session, slot
}

// markResumeBlocked records on the waiter's own ticket that it can only take
// slot, so other waiters skip it and leave the slot alone.
func markResumeBlocked(ticket *os.File, session string, slot int) {
	if ticket == nil {
		return
	}
	b := []byte(session + resumeMarker + strconv.Itoa(slot))
	_ = ticket.Truncate(0)
	_, _ = ticket.WriteAt(b, 0)
}

// skipBlockedResumes drops the tickets of resume waiters blocked on their own
// slot (other than own) and returns the slots they reserve.
func skipBlockedResumes(q string, names []string, own string) ([]string, map[int]bool) {
	reserved := map[int]bool{}
	out := make([]string, 0, len(names))
	for _, n := range names {
		if n != own {
			if b, err := os.ReadFile(filepath.Join(Dir(), q, n)); err == nil {
				if _, slot := parseTicket(string(b)); slot != nil {
					reserved[*slot] = true
					continue
				}
			}
		}
		out = append(out, n)
	}
	return out, reserved
}
