package approvalexplain

import (
	"sort"
	"time"
)

// HistoryRow is one approval joined across its lifecycle stages. Every field
// is a categorical or content-free token already present in the journal.
type HistoryRow struct {
	ApprovalID  string    `json:"approval_id"`
	Time        time.Time `json:"time"`
	Project     string    `json:"project,omitempty"`
	Session     string    `json:"session,omitempty"` // first 8 characters
	Provider    string    `json:"provider,omitempty"`
	Surface     string    `json:"surface,omitempty"`
	Source      string    `json:"source,omitempty"`
	ActionClass string    `json:"action_class,omitempty"`
	CommandHead string    `json:"command_head,omitempty"`
	Reason      string    `json:"reason,omitempty"` // why a card was presented
	Outcome     string    `json:"outcome"`          // allow, deny, ..., expired or pending
	Presented   bool      `json:"presented"`
}

// History joins approval-family events by approval_id (the event ID when the
// field is absent), drops rows older than since, optionally keeps only rows
// that reached the owner as a card, and returns newest first.
func History(inputs []ReadResult, since time.Time, presentedOnly bool) []HistoryRow {
	byID := map[string]*HistoryRow{}
	var order []string
	for _, input := range inputs {
		for _, e := range input.events {
			if e.Family != "approval" {
				continue
			}
			id := e.ApprovalID
			if id == "" {
				id = e.ID
			}
			row := byID[id]
			if row == nil {
				row = &HistoryRow{ApprovalID: id, Time: e.ObservedAt, Outcome: "pending"}
				byID[id] = row
				order = append(order, id)
			}
			if e.ObservedAt.Before(row.Time) {
				row.Time = e.ObservedAt
			}
			fill := func(dst *string, v string) {
				if *dst == "" {
					*dst = v
				}
			}
			fill(&row.Project, e.ProjectID)
			fill(&row.Provider, e.Provider)
			fill(&row.ActionClass, e.ActionClass)
			fill(&row.CommandHead, e.CommandHead)
			if e.SessionID != "" && row.Session == "" {
				row.Session = e.SessionID
				if len(row.Session) > 8 {
					row.Session = row.Session[:8]
				}
			}
			switch e.Stage {
			case "requested":
				fill(&row.Surface, e.Surface)
			case "presented":
				row.Presented = true
				fill(&row.Reason, e.Reason)
				row.Surface = firstNonEmptyString(e.Surface, row.Surface)
			case "resolved", "expired":
				row.Outcome = firstNonEmptyString(e.Outcome, e.Stage)
				row.Source = e.Source
			}
		}
	}
	var rows []HistoryRow
	for _, id := range order {
		row := *byID[id]
		if row.Time.Before(since) || (presentedOnly && !row.Presented) {
			continue
		}
		rows = append(rows, row)
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].Time.After(rows[j].Time) })
	return rows
}

func firstNonEmptyString(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
