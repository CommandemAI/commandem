package attnfeedback

import (
	"bufio"
	"encoding/json"
	"errors"
	"os"
	"time"
)

// WeeklyHealth covers recorded owner verdicts, so its share does not estimate
// the false-flag rate over all pills. Unreviewed pills are not in the corpus.
type WeeklyHealth struct {
	Week                   string   `json:"week"`
	Status                 string   `json:"status"`
	FalseFlags             int      `json:"false_flags"`
	MissedAsks             int      `json:"missed_asks"`
	FalseFlagReportedShare *float64 `json:"false_flag_reported_share"`
}

type weeklyVerdict struct {
	At      time.Time `json:"at"`
	Project string    `json:"project"`
	TurnID  string    `json:"turn_id"`
	Label   string    `json:"label"`
}

// SummarizeWeeklyHealth reads only verdict metadata. Keep the last verdict
// per turn this week, including verdicts for which no text was retained.
func SummarizeWeeklyHealth(path string, now time.Time) WeeklyHealth {
	start := WeekStart(now)
	summary := WeeklyHealth{Week: start.Format("2006-01-02"), Status: "no_feedback"}
	if path == "" {
		summary.Status = "unavailable"
		return summary
	}
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return summary
	}
	if err != nil {
		summary.Status = "unavailable"
		return summary
	}
	defer f.Close()

	type key struct{ project, turn string }
	latest := make(map[key]weeklyVerdict)
	incomplete := false
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 4096), 4*1024*1024)
	for scanner.Scan() {
		var v weeklyVerdict
		if json.Unmarshal(scanner.Bytes(), &v) != nil || v.At.IsZero() || v.TurnID == "" ||
			(v.Label != LabelFalseFlag && v.Label != LabelMissedAsk) {
			incomplete = true
			continue
		}
		if v.At.Before(start) || v.At.After(now) {
			continue
		}
		k := key{v.Project, v.TurnID}
		if old, ok := latest[k]; !ok || !v.At.Before(old.At) {
			latest[k] = v
		}
	}
	for _, v := range latest {
		if v.Label == LabelFalseFlag {
			summary.FalseFlags++
		} else {
			summary.MissedAsks++
		}
	}
	if total := summary.FalseFlags + summary.MissedAsks; total > 0 {
		share := float64(summary.FalseFlags) / float64(total)
		summary.FalseFlagReportedShare = &share
		summary.Status = "available"
	}
	if incomplete || scanner.Err() != nil {
		summary.Status = "partial"
	}
	return summary
}
