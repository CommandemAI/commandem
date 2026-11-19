package main

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/agentreminders"
	"github.com/spf13/cobra"
)

// Reminder is the existing list envelope. Default callers still see only
// snoozes/focus. Project-agent-owned rows require --include-owned because the
// older native reminder panel treats every non-focus row as a snooze.
type Reminder struct {
	ID        string    `json:"id"`   // stable id for --disable ("snooze:<proj>", "focus")
	Kind      string    `json:"kind"` // default: snooze | focus; explicit owned opt-in: agent
	Label     string    `json:"label"`
	Project   string    `json:"project,omitempty"`
	FiresAt   time.Time `json:"fires_at"`
	Remaining string    `json:"remaining"`
	Owner     string    `json:"owner,omitempty"`
	Mission   string    `json:"mission,omitempty"`
	State     string    `json:"state,omitempty"`
	Reason    string    `json:"reason,omitempty"`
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
	if handled, code := cmdOwnedReminders(cmd, args); handled {
		return code
	}
	if disable, _ := cmd.Flags().GetString("disable"); disable != "" {
		return disableReminder(disable)
	}
	jsonOut, _ := cmd.Flags().GetBool("json")
	rs := collectReminders(time.Now())
	includeOwned, _ := cmd.Flags().GetBool("include-owned")
	if includeOwned {
		owned, err := ownedReminderRows(agentreminders.Default(), time.Now())
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		rs = append(rs, owned...)
		sort.SliceStable(rs, func(i, j int) bool { return rs[i].FiresAt.Before(rs[j].FiresAt) })
	}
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
		if r.Owner != "" {
			fmt.Printf("  %-7s %s%s [%s; owner=%s; id=%s]", r.Kind, r.Label, who, r.State, r.Owner, r.ID)
			if r.Reason != "" {
				fmt.Printf(" (%s)", r.Reason)
			}
			fmt.Println()
			continue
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
	case strings.HasPrefix(id, "owned:"):
		if err := agentreminders.Default().Cancel(id, time.Now()); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		fmt.Println("commandem: cancelled the owned reminder; an already-admitted notification cannot be retracted.")
		return 0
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
