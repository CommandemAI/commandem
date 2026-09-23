package triggers

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Schedule is a bounded standard five-field cron expression. Commandem keeps
// this parser local so schedule semantics remain part of its reviewed contract.
type Schedule struct {
	minute, hour, day, month, weekday cronField
	dayAny, weekdayAny                bool
}

type cronField map[int]bool

var scheduleAliases = map[string]string{
	"@hourly": "0 * * * *", "@daily": "0 0 * * *", "@weekly": "0 0 * * 0",
	"@monthly": "0 0 1 * *", "@yearly": "0 0 1 1 *", "@annually": "0 0 1 1 *",
}

func ParseSchedule(raw string) (Schedule, error) {
	raw = strings.ToLower(strings.TrimSpace(raw))
	if expanded, ok := scheduleAliases[raw]; ok {
		raw = expanded
	}
	parts := strings.Fields(raw)
	if len(parts) != 5 {
		return Schedule{}, fmt.Errorf("schedule %q must be @hourly/@daily/@weekly/@monthly/@yearly or five-field cron", raw)
	}
	mins, ma, err := parseCronField(parts[0], 0, 59, false)
	if err != nil {
		return Schedule{}, fmt.Errorf("schedule minute: %w", err)
	}
	hours, ha, err := parseCronField(parts[1], 0, 23, false)
	if err != nil {
		return Schedule{}, fmt.Errorf("schedule hour: %w", err)
	}
	days, da, err := parseCronField(parts[2], 1, 31, false)
	if err != nil {
		return Schedule{}, fmt.Errorf("schedule day: %w", err)
	}
	months, moa, err := parseCronField(parts[3], 1, 12, false)
	if err != nil {
		return Schedule{}, fmt.Errorf("schedule month: %w", err)
	}
	weekdays, wa, err := parseCronField(parts[4], 0, 7, true)
	if err != nil {
		return Schedule{}, fmt.Errorf("schedule weekday: %w", err)
	}
	_ = ma
	_ = ha
	_ = moa
	return Schedule{minute: mins, hour: hours, day: days, month: months, weekday: weekdays, dayAny: da, weekdayAny: wa}, nil
}

func parseCronField(raw string, min, max int, sundaySeven bool) (cronField, bool, error) {
	field := cronField{}
	any := raw == "*"
	for _, item := range strings.Split(raw, ",") {
		base, stepRaw, hasStep := strings.Cut(item, "/")
		step := 1
		if hasStep {
			var err error
			step, err = strconv.Atoi(stepRaw)
			if err != nil || step < 1 {
				return nil, false, fmt.Errorf("invalid step %q", stepRaw)
			}
		}
		start, end := min, max
		if base != "*" {
			if lo, hi, ok := strings.Cut(base, "-"); ok {
				var err error
				start, err = strconv.Atoi(lo)
				if err != nil {
					return nil, false, fmt.Errorf("invalid value %q", lo)
				}
				end, err = strconv.Atoi(hi)
				if err != nil {
					return nil, false, fmt.Errorf("invalid value %q", hi)
				}
			} else {
				var err error
				start, err = strconv.Atoi(base)
				if err != nil {
					return nil, false, fmt.Errorf("invalid value %q", base)
				}
				end = start
			}
		}
		if start < min || start > max || end < min || end > max || end < start {
			return nil, false, fmt.Errorf("value %q outside %d-%d", item, min, max)
		}
		for value := start; value <= end; value += step {
			stored := value
			if sundaySeven && value == 7 {
				stored = 0
			}
			field[stored] = true
		}
	}
	return field, any, nil
}

func (s Schedule) Matches(t time.Time) bool {
	if !s.minute[t.Minute()] || !s.hour[t.Hour()] || !s.month[int(t.Month())] {
		return false
	}
	dayMatch := s.day[t.Day()]
	weekdayMatch := s.weekday[int(t.Weekday())]
	if !s.dayAny && !s.weekdayAny {
		return dayMatch || weekdayMatch
	}
	return dayMatch && weekdayMatch
}

// Next returns the first scheduled minute strictly after after. The five-year
// bound makes malformed/impossible calendars fail closed instead of spinning.
func (s Schedule) Next(after time.Time) (time.Time, bool) {
	candidate := after.Truncate(time.Minute).Add(time.Minute)
	limit := candidate.AddDate(5, 0, 0)
	for candidate.Before(limit) {
		if s.Matches(candidate) {
			return candidate, true
		}
		candidate = candidate.Add(time.Minute)
	}
	return time.Time{}, false
}

func NextScheduled(raw string, after time.Time) (time.Time, error) {
	s, err := ParseSchedule(raw)
	if err != nil {
		return time.Time{}, err
	}
	next, ok := s.Next(after)
	if !ok {
		return time.Time{}, fmt.Errorf("schedule %q has no occurrence in five years", raw)
	}
	return next, nil
}
