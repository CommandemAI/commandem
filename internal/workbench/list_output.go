package workbench

import (
	"encoding/json"
	"fmt"
	"io"
	"time"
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

// WriteList renders a project's workbenches and their live reservations and
// port blocks using the existing text or JSON command format.
func WriteList(w io.Writer, project, repo string, reservations Reservations, env EnvStore, jsonOut bool) error {
	benches, err := List(repo)
	if err != nil {
		return err
	}
	reserved := liveReservations(reservations, benches)
	if jsonOut {
		items := make([]listItem, 0, len(benches))
		for _, b := range benches {
			items = append(items, listItem{
				Agent: b.Agent, Branch: b.Branch, Dir: b.Dir, Trunk: b.Trunk,
				Dirty: b.Dirty, Ahead: b.Ahead, Behind: b.Behind, Summary: b.Summary(),
				Missing: b.Missing, Reserved: reserved[b.Agent],
				Ports: env.portBlock(project, b.Agent),
			})
		}
		encoder := json.NewEncoder(w)
		encoder.SetIndent("", "  ")
		return encoder.Encode(map[string]any{"project": project, "workbenches": items})
	}
	if len(benches) == 0 {
		fmt.Fprintln(w, "No agent workbenches. Create one with `commandem workbench new <agent>`.")
		return nil
	}
	for _, b := range benches {
		line := b.Summary()
		if why := reserved[b.Agent]; why != "" {
			line += "; " + why
		}
		fmt.Fprintf(w, "%-14s %-16s %s\n", b.Agent, b.Branch, line)
		fmt.Fprintf(w, "%-14s %s\n", "", b.Dir)
		if p := env.portBlock(project, b.Agent); p != nil {
			fmt.Fprintf(w, "%-14s ports %d-%d\n", "", p.Start, p.Start+p.Count-1)
		}
	}
	return nil
}
