// Package applife reads the app's lifecycle record so background sweeps can
// tell "the lanes went quiet" apart from "the app was quitting or relaunching".
package applife

import (
	"encoding/json"
	"os"
	"time"
)

// Disruption returns the latest moment the app is known to have started or
// quit, read from the lifecycle record the app writes (app_lifecycle_state.json).
// A start is the record's started_at. A graceful quit rewrites the record, so
// its modification time is the quit time. The zero time means no disruption is
// known: a missing or unreadable record, or a crash that never wrote one.
func Disruption(path string) time.Time {
	b, err := os.ReadFile(path)
	if err != nil {
		return time.Time{}
	}
	var rec struct {
		StartedAt string `json:"started_at"`
		Graceful  bool   `json:"graceful_termination"`
	}
	if json.Unmarshal(b, &rec) != nil {
		return time.Time{}
	}
	var at time.Time
	if t, err := time.Parse(time.RFC3339Nano, rec.StartedAt); err == nil {
		at = t
	}
	if rec.Graceful {
		if info, err := os.Stat(path); err == nil && info.ModTime().After(at) {
			at = info.ModTime()
		}
	}
	return at
}
