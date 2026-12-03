package admiral

import (
	"sort"
	"time"

	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/roadmap"
	"github.com/CommandemAI/commandem/internal/writewindow"
)

// WriteWindow is a content-free observation of an active hold.
type WriteWindow struct {
	Project      string    `json:"project"`
	MissionRef   string    `json:"mission_ref,omitempty"`
	HeldAt       time.Time `json:"held_at,omitzero"`
	ExpiresAt    time.Time `json:"expires_at,omitzero"`
	HolderStatus string    `json:"holder_status"`
}

func observeCoordination(holds []writewindow.Lease, lanes []chatlanes.Entry, matches func(int, string) bool) ([]WriteWindow, int) {
	bySession := make(map[string][]chatlanes.Entry)
	for _, lane := range lanes {
		if lane.SessionID != nil && *lane.SessionID != "" {
			bySession[*lane.SessionID] = append(bySession[*lane.SessionID], lane)
		}
	}
	out := make([]WriteWindow, 0, len(holds))
	for _, hold := range holds {
		status := "unknown"
		entries := bySession[hold.HolderSession]
		if len(entries) == 1 && matches != nil {
			lane := entries[0]
			if lane.PID != nil && *lane.PID > 0 && lane.Lstart != nil && *lane.Lstart != "" &&
				matches(int(*lane.PID), *lane.Lstart) {
				status = "live"
			}
		}
		missionRef := ""
		if ref, ok := roadmap.ParseRef(hold.MissionRef); ok && ref.ID != "" && ref.Project == hold.Project {
			missionRef = hold.MissionRef
		}
		out = append(out, WriteWindow{
			Project: hold.Project, MissionRef: missionRef, HeldAt: hold.HeldAt,
			ExpiresAt: hold.ExpiresAt, HolderStatus: status,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Project < out[j].Project })
	return out, len(bySession)
}
