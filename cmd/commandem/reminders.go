package main

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

// Reminder is one upcoming commandem-scheduled event -- commandem's OWN time-based
// state made visible + cancellable, not a general reminders/calendar (that
// stays out of scope). Today: snoozes (a project un-mutes at Until) and an
// active focus/Pomodoro session. Auto-nudge timers slot in here when built.
type Reminder struct {
	ID        string    `json:"id"`   // stable id for --disable ("snooze:<proj>", "focus")
	Kind      string    `json:"kind"` // "snooze" | "focus"
	Label     string    `json:"label"`
	Project   string    `json:"project,omitempty"`
	FiresAt   time.Time `json:"fires_at"`
	Remaining string    `json:"remaining"`
}

// collectReminders gathers every upcoming commandem reminder, soonest first.
// The slice is always non-nil so `--json` emits `[]`, never `null` (a null
// would fail a strict array decoder, e.g. the Swift panel).
func collectReminders(now time.Time) []Reminder {
	rs := []Reminder{}
	if st, err := loadState(); err == nil && st != nil {
		for name, snz := range st.Snoozed {
			if now.Before(snz.Until) {
				rs = append(rs, Reminder{
					ID: "snooze:" + name, Kind: "snooze", Label: "Snoozed",
					Project: name, FiresAt: snz.Until,
					Remaining: formatDuration(snz.Until.Sub(now)),
				})
			}
		}
	}
	if f, err := loadFocus(); err == nil && f != nil {
		if rem := f.Remaining(); rem > 0 {
			rs = append(rs, Reminder{
				ID: "focus", Kind: "focus", Label: "Focus session",
				Project:   f.Project,
				FiresAt:   f.Started.Add(time.Duration(f.DurationMinutes) * time.Minute),
				Remaining: formatDuration(rem),
			})
		}
	}
	sort.Slice(rs, func(i, j int) bool { return rs[i].FiresAt.Before(rs[j].FiresAt) })
	return rs
}

func cmdReminders(cmd *cobra.Command, args []string) int {
	if disable, _ := cmd.Flags().GetString("disable"); disable != "" {
		return disableReminder(disable)
	}
	jsonOut, _ := cmd.Flags().GetBool("json")
	rs := collectReminders(time.Now())
	if jsonOut {
		return emitJSON(map[string]any{"reminders": rs, "count": len(rs)})
	}
	if len(rs) == 0 {
		fmt.Println("No upcoming reminders.")
		return 0
	}
	fmt.Printf("Upcoming reminders (%d):\n\n", len(rs))
	for _, r := range rs {
		who := ""
		if r.Project != "" {
			who = " " + r.Project
		}
		fmt.Printf("  %-7s %-22s fires %s (in %s)\n",
			r.Kind, r.Label+who, r.FiresAt.Local().Format("Jan 2 15:04"), r.Remaining)
	}
	fmt.Println("\nDisable one: commandem reminders --disable <id>")
	return 0
}

// disableReminder cancels the reminder with the given id.
func disableReminder(id string) int {
	switch {
	case id == "focus":
		removeFocus()
		fmt.Println("commandem: stopped the focus session.")
		return 0
	case strings.HasPrefix(id, "snooze:"):
		name := strings.TrimPrefix(id, "snooze:")
		err := mutateState(func(s *State) error {
			if _, ok := s.Snoozed[name]; !ok {
				return fmt.Errorf("no snooze for %q", name)
			}
			delete(s.Snoozed, name)
			return nil
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		fmt.Printf("commandem: cleared the snooze for %s (it re-enters attention now).\n", name)
		return 0
	default:
		fmt.Fprintf(os.Stderr, "commandem: unknown reminder id %q (see `commandem reminders --json`).\n", id)
		return 2
	}
}
