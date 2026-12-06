package admiral

import (
	"errors"
	"testing"
	"time"
)

// At the defaults the 10-minute minimum gap caps a rolling hour at 6 wakes,
// so the default limit must sit below 6 for the alert to be reachable (2026-12-06
// audit finding 5). Control: wakes equal to the limit stay quiet.
func TestWakeFrequencyHourlyLimitIsReachableAtDefaults(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	wakes := func(n int) StateFile {
		var st StateFile
		for i := 0; i < n; i++ {
			st.Wakes = append(st.Wakes, WakeStamp{At: now.Add(-time.Duration(i) * DefaultMinGap)})
		}
		return st
	}
	if row := WakeFrequencyObservation(wakes(DefaultWakesPerHour+1), now); row == nil {
		t.Fatalf("%d wakes in an hour (the most a 10-minute gap allows) must raise the alert", DefaultWakesPerHour+1)
	}
	if row := WakeFrequencyObservation(wakes(DefaultWakesPerHour), now); row != nil {
		t.Fatalf("control: wakes at the limit must stay quiet: %+v", row)
	}
	if WakeStateUnreadableObservation(errors.New("bad json")) == nil || WakeStateUnreadableObservation(nil) != nil {
		t.Fatal("an unreadable state must raise its own alert; no error raises none")
	}
}
