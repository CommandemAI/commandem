package agents

import (
	"testing"
	"time"
)

func TestBackgroundTaskOlderThanCapIsIgnored(t *testing.T) {
	now := time.Now()
	tr := newCompactTracker(testPolicy())
	tr.now = func() time.Time { return now }
	bashCall(tr, "1", "git commit -m a", false)
	tr.ObserveRaw(bgLaunchLine("tu1", 300000))
	if d := turnEnd(tr, 300000); d.Send {
		t.Fatalf("fresh task defers: %+v", d)
	}
	now = now.Add(bgMaxAge + time.Minute) // the completion was lost
	if d := turnEnd(tr, 300000); !d.Send {
		t.Fatalf("a lost completion must not block forever: %+v", d)
	}
}

func TestMeasureInstrumentReportsBothValues(t *testing.T) {
	tr := newCompactTracker(testPolicy())
	var got [2]int
	tr.measured = func(o, n int) { got = [2]int{o, n} }
	tr.ObserveRaw([]byte(`{"type":"assistant","message":{"content":[],"usage":{"input_tokens":5,"cache_read_input_tokens":100,"cache_creation_input_tokens":5}}}`))
	turnEnd(tr, 900)
	if got != [2]int{900, 110} {
		t.Fatalf("measured = %v", got)
	}
}
