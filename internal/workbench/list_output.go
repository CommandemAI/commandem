package workbench

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/log"
	"github.com/CommandemAI/commandem/internal/wblease"
)

type listItem struct {
	Agent   string `json:"agent"`
	Branch  string `json:"branch"`
	Dir     string `json:"dir"`
	Trunk   string `json:"trunk"`
	Dirty   bool   `json:"dirty"`
	Ahead   int    `json:"ahead"`
	Behind  int    `json:"behind"`
	Summary string `json:"summary"`
	// LandedBy is the short trunk commit holding this branch's content when
	// its own commits are not ancestors of trunk. Additive.
	LandedBy string `json:"landed_by_content,omitempty"`
	// InBatches names the batch/* branches holding this lane's work, derived
	// from git at read time. Additive.
	InBatches []string `json:"in_batches,omitempty"`
	// Missing is true when the workbench's working directory was removed
	// out from under git (its admin record survives as "prunable"); Dir is
	// still populated so a caller can suggest `git worktree prune` without
	// a second lookup. Additive field -- an older consumer that ignores it
	// still sees every other field unchanged.
	Missing bool `json:"missing,omitempty"`
	// Reserved is the live take reservation ("reserved by pid N since T"),
	// empty when the slot is not reserved. Additive.
	Reserved string `json:"reserved,omitempty"`
	// Ports is the slot's recorded port block (additive; set when the
	// project's [workbench] section asks for ports).
	Ports *PortBlock `json:"ports,omitempty"`

	// Slot is the pool slot named by the worktree's folder, whatever its
	// branch. Additive.
	Slot string `json:"slot,omitempty"`
	// InUse is true when the slot holds uncommitted changes, unlanded
	// commits or a running process; OwnerKnown is false when no lease names
	// a session or process that holds it. Both additive.
	InUse      bool  `json:"in_use,omitempty"`
	OwnerKnown *bool `json:"owner_known,omitempty"`

	Lease *wblease.Lease `json:"lease,omitempty"`
	Owner *listOwner     `json:"owner"`
	Task  string         `json:"task"`
	State wblease.State  `json:"state"`
	// Reason says why a lease-less slot is not free. Additive.
	Reason     string `json:"reason,omitempty"`
	AgeSeconds *int64 `json:"age_seconds"`
}

type listOwner struct {
	Agent   string `json:"agent,omitempty"`
	Account string `json:"account,omitempty"`
	// Session is the chat session that took the slot. Additive.
	Session string `json:"session,omitempty"`
}

func (o *listOwner) label() string {
	if o == nil {
		return "unknown"
	}
	label := o.Agent
	switch {
	case o.Agent == "":
		label = o.Account
	case o.Account != "":
		label = fmt.Sprintf("%s (%s)", o.Agent, o.Account)
	}
	if o.Session != "" {
		label += " session " + o.Session
	}
	return label
}

// liveReservations reads (never writes) the project's reservations and maps
// slot -> reason for those still live against the slot's present state.
func liveReservations(reservations Reservations, benches []State) map[string]string {
	held, _, err := reservations.Load()
	if err != nil || len(held) == 0 {
		return nil
	}
	byAgent := map[string]State{}
	for _, b := range benches {
		byAgent[b.Agent] = b
	}
	out := map[string]string{}
	now := time.Now()
	for _, r := range held {
		st, ok := byAgent[r.Slot]
		if !ok || st.Missing {
			continue
		}
		if v, why := DecideReservation(r, !st.Dirty, st.Ahead == 0, OwnerAlive(r), now, ReservationTTL, ReservationGrace); v == ReservationLive {
			out[r.Slot] = why
		}
	}
	return out
}

// WriteList renders Git and lease observations for a project's workbenches.
func WriteList(w io.Writer, project, repo string, reservations Reservations, env EnvStore, leases LeaseViews, states []wblease.State, jsonOut bool) error {
	benches, err := ListFor(repo, project)
	if err != nil {
		return err
	}
	reserved := liveReservations(reservations, benches)
	items := make([]listItem, 0, len(benches))
	// One process inventory for the whole list. When it is unavailable the
	// facts stay unobserved and a lease-less slot reads unknown, not free.
	cwds, cwdErr := RunningCwdsChecked(context.Background())
	for _, b := range benches {
		var facts *wblease.GitFacts
		// A detached primary reports "HEAD". Interpreting that name in
		// the lane would compare the lane against itself, not its trunk.
		if b.Trunk != "HEAD" {
			facts = &wblease.GitFacts{Ahead: b.Ahead, Behind: b.Behind, Dirty: b.Dirty, Missing: b.Missing}
			if cwdErr == nil && !b.Missing {
				facts.BusyKnown, facts.Busy = true, IsBusy(b.Dir, cwds)
			}
		}
		lease, v, err := leases.Read(project, b.Agent, facts)
		if err != nil {
			log.Warnf("workbench: lease for %s unavailable: %v", b.Agent, err)
		}
		if len(states) > 0 && !slices.Contains(states, v.State) {
			continue
		}
		item := listItem{
			Agent: b.Agent, Branch: b.Branch, Dir: b.Dir, Trunk: b.Trunk,
			Dirty: b.Dirty, Ahead: b.Ahead, Behind: b.Behind, Summary: b.Summary(), LandedBy: b.LandedBy, InBatches: b.Batches(),
			Missing: b.Missing, Reserved: reserved[b.Agent], Ports: env.portBlock(project, b.Agent),
			Lease: lease, Task: v.Task, State: v.State, Reason: v.Reason, Slot: b.Slot,
		}
		if !b.Missing && (b.Dirty || b.Ahead > 0 || (facts != nil && facts.Busy)) {
			known := lease != nil && (lease.Owner.SessionID != "" || lease.Owner.PID > 0)
			item.InUse, item.OwnerKnown = true, &known
		}
		if v.Owner.Agent != "" || v.Owner.Account != "" {
			item.Owner = &listOwner{Agent: v.Owner.Agent, Account: v.Owner.Account, Session: v.Owner.SessionID}
		}
		if lease != nil {
			seconds := int64(v.Age / time.Second)
			item.AgeSeconds = &seconds
		}
		items = append(items, item)
	}
	if jsonOut {
		encoder := json.NewEncoder(w)
		encoder.SetIndent("", "  ")
		return encoder.Encode(map[string]any{"project": project, "workbenches": items})
	}
	if len(items) == 0 {
		if len(states) > 0 {
			fmt.Fprintln(w, "No workbenches match the requested states.")
			return nil
		}
		fmt.Fprintln(w, "No agent workbenches. Create one with `commandem workbench new <agent>`.")
		return nil
	}
	for _, item := range items {
		line := item.Summary
		if item.Reserved != "" {
			line += "; " + item.Reserved
		}
		fmt.Fprintf(w, "%-14s %-16s %s\n", item.Agent, item.Branch, line)
		fmt.Fprintf(w, "%-14s %s\n", "", item.Dir)
		if p := item.Ports; p != nil {
			fmt.Fprintf(w, "%-14s ports %d-%d\n", "", p.Start, p.Start+p.Count-1)
		}
		details := []string{"owner: " + item.Owner.label()}
		if item.Task != "" {
			details = append(details, "task: "+item.Task)
		}
		details = append(details, "state: "+string(item.State))
		if item.InUse && item.OwnerKnown != nil && !*item.OwnerKnown {
			details = append(details, "in use, owner unknown")
		}
		if item.Reason != "" {
			details = append(details, "held: "+item.Reason)
		}
		if item.AgeSeconds != nil {
			age := time.Duration(*item.AgeSeconds) * time.Second
			details = append(details, "age: "+age.String())
		}
		fmt.Fprintf(w, "%-14s %s\n", "", strings.Join(details, "  "))
	}
	return nil
}
