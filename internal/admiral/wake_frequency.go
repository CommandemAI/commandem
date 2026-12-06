package admiral

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/rules"
)

func (c AlertConfig) effective() AlertConfig {
	// Older builds saved the complete default tuple even if the owner never
	// configured this field. Preserve any distinguishable customization.
	if !c.OwnerSet && c == (AlertConfig{WakesPerHour: 4, WakesPerDay: 48, TriggerPerHour: 3}) {
		c = AlertConfig{}
	}
	if c.WakesPerHour <= 0 {
		c.WakesPerHour = DefaultWakesPerHour
	}
	if c.WakesPerDay <= 0 {
		c.WakesPerDay = DefaultWakesPerDay
	}
	if c.TriggerPerHour <= 0 {
		c.TriggerPerHour = DefaultTriggerPerHour
	}
	return c
}

// WakeFrequencyObservation reads the rolling windows without writing state.
// Once the rate falls, even if no new wake arrives, the row disappears.
func WakeFrequencyObservation(st StateFile, now time.Time) *AlertObservation {
	limits := st.Alert.effective()
	hour, day := 0, 0
	perTrigger := map[string]int{}
	for _, wake := range st.Wakes {
		age := now.Sub(wake.At)
		if age < 0 || age >= 24*time.Hour {
			continue
		}
		day++
		if age >= time.Hour {
			continue
		}
		hour++
		seen := map[string]bool{}
		for _, trigger := range wake.Triggers {
			if !seen[trigger] {
				seen[trigger] = true
				perTrigger[trigger]++
			}
		}
	}

	active := hour > limits.WakesPerHour || day > limits.WakesPerDay
	var mix []string
	for _, trigger := range slices.Sorted(maps.Keys(perTrigger)) {
		count := perTrigger[trigger]
		active = active || count > limits.TriggerPerHour
		label := trigger
		if trigger == rules.TriggerIdleLaneReadyWork {
			label = "idle-lane wakes"
		}
		mix = append(mix, fmt.Sprintf("%s: %d", label, count))
	}
	if !active {
		return nil
	}

	detail := fmt.Sprintf("Lookout woke the Admiral %d times in the last hour", hour)
	if perTrigger[rules.TriggerIdleLaneReadyWork] > hour/2 {
		detail += ", mostly idle-lane wakes"
	}
	detail += "."
	if len(mix) != 0 {
		detail += " Hourly breakdown: " + strings.Join(mix, ", ") + "."
	}
	if day > limits.WakesPerDay {
		detail += fmt.Sprintf(" %d wakes in the last 24 hours (limit %d).", day, limits.WakesPerDay)
	}
	return &AlertObservation{Kind: "wake-frequency", Subject: "lookout", Title: "Admiral wake frequency elevated", Detail: detail}
}

// WakeStateUnreadableObservation is the alert for an Admiral state file that
// exists but cannot be read: the wake-frequency check cannot run, so say so
// instead of silently showing no alert (2026-12-06 audit finding 5).
func WakeStateUnreadableObservation(err error) *AlertObservation {
	if err == nil {
		return nil
	}
	return &AlertObservation{Kind: "wake-frequency", Subject: "lookout-state", Title: "Admiral wake state unreadable",
		Detail: "The Admiral state could not be read (" + err.Error() + "), so wake frequency is not being checked."}
}
